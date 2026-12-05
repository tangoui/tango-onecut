//go:build darwin && cgo

#include "native.h"
#include <libavcodec/avcodec.h>
#include <libavformat/avformat.h>
#include <libswscale/swscale.h>

struct Reader {
    AVFormatContext *format;
    AVCodecContext *codec;
    AVStream *stream;
    AVPacket *packet;
    AVFrame *current, *ahead;
    SwsContext *scale;
};

static const AVRational microseconds = {1, 1000000};

void reader_close(Reader *r) {
    if (!r) return;
    av_frame_free(&r->current);
    av_frame_free(&r->ahead);
    av_packet_free(&r->packet);
    avcodec_free_context(&r->codec);
    avformat_close_input(&r->format);
    sws_freeContext(r->scale);
    av_free(r);
}

Reader *reader_open(const char *path, int *err) {
    Reader *r = av_mallocz(sizeof(*r));
    const AVCodec *type = NULL;
    *err = AVERROR(ENOMEM);
    if (!r) return NULL;
    if ((*err = avformat_open_input(&r->format, path, NULL, NULL)) < 0 ||
        (*err = avformat_find_stream_info(r->format, NULL)) < 0) goto fail;
    int index = av_find_best_stream(r->format, AVMEDIA_TYPE_VIDEO, -1, -1, &type, 0);
    if ((*err = index) < 0) goto fail;
    r->stream = r->format->streams[index];
    r->codec = avcodec_alloc_context3(type);
    r->packet = av_packet_alloc();
    r->current = av_frame_alloc();
    r->ahead = av_frame_alloc();
    if (!r->codec || !r->packet || !r->current || !r->ahead) {
        *err = AVERROR(ENOMEM);
        goto fail;
    }
    if ((*err = avcodec_parameters_to_context(r->codec, r->stream->codecpar)) < 0) goto fail;
    r->codec->thread_count = 2;
    r->codec->thread_type = FF_THREAD_SLICE;
    if ((*err = avcodec_open2(r->codec, type, NULL)) < 0) goto fail;
    return r;
fail:
    reader_close(r);
    return NULL;
}

static int receive(Reader *r, AVFrame *frame) {
    for (;;) {
        int rc = avcodec_receive_frame(r->codec, frame);
        if (rc != AVERROR(EAGAIN)) return rc;
        do {
            av_packet_unref(r->packet);
            rc = av_read_frame(r->format, r->packet);
        } while (rc >= 0 && r->packet->stream_index != r->stream->index);
        if (rc < 0 && rc != AVERROR_EOF) return rc;
        rc = avcodec_send_packet(r->codec, rc == AVERROR_EOF ? NULL : r->packet);
        av_packet_unref(r->packet);
        if (rc < 0) return rc;
    }
}

static int64_t origin(Reader *r) {
    return r->stream->start_time == AV_NOPTS_VALUE ? 0 : r->stream->start_time;
}

static int pixels(Reader *r, AVFrame *f, uint8_t *out, int64_t *pts) {
    if (f->best_effort_timestamp == AV_NOPTS_VALUE) return AVERROR_INVALIDDATA;
    *pts = av_rescale_q(f->best_effort_timestamp - origin(r), r->stream->time_base, microseconds);
    r->scale = sws_getCachedContext(r->scale, f->width, f->height, f->format,
        WIDTH, HEIGHT, AV_PIX_FMT_BGRA, SWS_BILINEAR, NULL, NULL, NULL);
    if (!r->scale) return AVERROR(ENOMEM);
    const int *matrix = sws_getCoefficients(SWS_CS_ITU709);
    int rc = sws_setColorspaceDetails(r->scale, matrix, f->color_range == AVCOL_RANGE_JPEG,
        matrix, 1, 0, 1 << 16, 1 << 16);
    if (rc < 0) return rc;
    uint8_t *data[] = {out, NULL, NULL, NULL};
    int stride[] = {WIDTH * 4, 0, 0, 0};
    rc = sws_scale(r->scale, (const uint8_t *const *)f->data, f->linesize, 0, f->height, data, stride);
    return rc == HEIGHT ? 0 : (rc < 0 ? rc : AVERROR_INVALIDDATA);
}

int reader_next(Reader *r, uint8_t *bgra, int64_t *pts) {
    int rc = receive(r, r->current);
    if (rc < 0) return rc;
    rc = pixels(r, r->current, bgra, pts);
    av_frame_unref(r->current);
    return rc;
}

static int reset_at(Reader *r, int64_t timestamp) {
    int rc = av_seek_frame(r->format, r->stream->index, timestamp, AVSEEK_FLAG_BACKWARD);
    if (rc < 0) return rc;
    avcodec_flush_buffers(r->codec);
    av_frame_unref(r->current);
    av_frame_unref(r->ahead);
    return 0;
}

static int decode_through(Reader *r, int64_t target) {
    for (;;) {
        if (!r->ahead->buf[0]) {
            int rc = receive(r, r->ahead);
            if (rc == AVERROR_EOF) break;
            if (rc < 0) return rc;
        }
        if (r->ahead->best_effort_timestamp == AV_NOPTS_VALUE) return AVERROR_INVALIDDATA;
        if (r->ahead->best_effort_timestamp > target) break;
        av_frame_unref(r->current);
        av_frame_move_ref(r->current, r->ahead);
    }
    return 0;
}

int reader_at(Reader *r, int64_t us, int seek, uint8_t *bgra, int64_t *pts) {
    int64_t target = origin(r) + av_rescale_q_rnd(us, microseconds, r->stream->time_base, AV_ROUND_DOWN);
    int64_t seek_time = target;
    if (seek || (r->current->buf[0] && r->current->best_effort_timestamp > target)) {
        int rc = reset_at(r, seek_time);
        if (rc < 0) return rc;
    }
    for (;;) {
        int rc = decode_through(r, target);
        if (rc < 0) return rc;
        if (r->current->buf[0]) break;
        // Open-GOP leading B pictures may precede a keyframe in PTS but
        // follow it in DTS. Starting at that keyframe discards them.
        int key = av_index_search_timestamp(r->stream, seek_time, AVSEEK_FLAG_BACKWARD);
        const AVIndexEntry *entry = avformat_index_get_entry(r->stream, key);
        if (key <= 0 || !entry || entry->timestamp == INT64_MIN) return AVERROR_INVALIDDATA;
        seek_time = entry->timestamp - 1;
        rc = reset_at(r, seek_time);
        if (rc < 0) return rc;
    }
    return pixels(r, r->current, bgra, pts);
}

int media_eof(void) { return AVERROR_EOF; }
void media_error(int code, char *out, size_t size) { av_strerror(code, out, size); }
