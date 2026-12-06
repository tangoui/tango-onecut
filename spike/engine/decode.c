//go:build cgo && (darwin || windows || (linux && !android))

#include "native.h"
#include "input.h"
#include <libavcodec/avcodec.h>
#include <libavutil/cpu.h>
#include <libavutil/display.h>
#include <libswscale/swscale.h>
#include <math.h>
#include <string.h>

struct Reader {
    AVFormatContext *format;
    AVIOContext *io;
    AVCodecContext *codec;
    AVStream *stream;
    AVPacket *packet;
    AVFrame *current, *ahead;
    SwsContext *scale;
    int width, height, dw, dh, rotation;
    uint8_t *rotated;
};

static const AVRational microseconds = {1, 1000000};

void reader_close(Reader *r) {
    if (!r) return;
    av_frame_free(&r->current);
    av_frame_free(&r->ahead);
    av_packet_free(&r->packet);
    avcodec_free_context(&r->codec);
    media_input_close(&r->format, &r->io);
    sws_freeContext(r->scale);
    av_free(r->rotated);
    av_free(r);
}

Reader *reader_open(const char *path, int *err) {
    return reader_open_size(path, WIDTH, HEIGHT, err);
}

Reader *reader_open_size(const char *path, int width, int height, int *err) {
    Reader *r = av_mallocz(sizeof(*r));
    const AVCodec *type = NULL;
    *err = AVERROR(ENOMEM);
    if (!r) return NULL;
    if ((*err = media_input_open(&r->format, &r->io, path)) < 0 ||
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
    r->width = width;
    r->height = height;
    const AVPacketSideData *display = av_packet_side_data_get(r->stream->codecpar->coded_side_data,
        r->stream->codecpar->nb_coded_side_data, AV_PKT_DATA_DISPLAYMATRIX);
    if (display && display->size >= 9 * sizeof(int32_t)) {
        double angle = av_display_rotation_get((const int32_t *)display->data);
        if (isfinite(angle)) r->rotation = ((int)lround(angle / 90) % 4 + 4) % 4;
    }
    AVRational sar = av_guess_sample_aspect_ratio(r->format, r->stream, NULL);
    double aspect = r->codec->width * (sar.num ? av_q2d(sar) : 1.0) / r->codec->height;
    if (!isfinite(aspect) || aspect <= 0) {
        *err = AVERROR_INVALIDDATA;
        goto fail;
    }
    if (r->rotation % 2) aspect = 1.0 / aspect;
    r->dw = FFMAX(2, FFMIN(width, (int)lround(height * aspect)) & ~1);
    r->dh = FFMAX(2, FFMIN(height, (int)lround(width / aspect)) & ~1);
    if (r->rotation) {
        r->rotated = av_malloc((size_t)r->dw * r->dh * 4 + AV_INPUT_BUFFER_PADDING_SIZE);
        if (!r->rotated) {
            *err = AVERROR(ENOMEM);
            goto fail;
        }
    }
#ifdef __APPLE__
    r->codec->thread_count = 2;
    r->codec->thread_type = FF_THREAD_SLICE;
#else
    // Single-slice H.264 streams still benefit from parallel frame decoding.
    // Bound the reorder queue and CPU use of each active timeline source.
    r->codec->thread_count = av_clip(av_cpu_count() / 2, 2, 6);
    r->codec->thread_type = FF_THREAD_FRAME | FF_THREAD_SLICE;
#endif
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

int reader_info(Reader *r, int64_t *duration_us, int64_t *start_us, int *width, int *height, int *has_audio) {
    if (r->codec->color_trc == AVCOL_TRC_SMPTE2084 || r->codec->color_trc == AVCOL_TRC_ARIB_STD_B67)
        return AVERROR(ENOSYS);
    if (r->stream->duration != AV_NOPTS_VALUE) {
        *duration_us = av_rescale_q(r->stream->duration, r->stream->time_base, microseconds);
    } else {
        *duration_us = r->format->duration;
    }
    if (*duration_us <= 0) return AVERROR_INVALIDDATA;
    *start_us = av_rescale_q(origin(r), r->stream->time_base, microseconds);
    *width = r->codec->width;
    *height = r->codec->height;
    *has_audio = av_find_best_stream(r->format, AVMEDIA_TYPE_AUDIO, -1, -1, NULL, 0) >= 0;
    return 0;
}

static int pixels(Reader *r, AVFrame *f, uint8_t *out, int64_t *pts, enum AVPixelFormat format) {
    if (f->best_effort_timestamp == AV_NOPTS_VALUE) return AVERROR_INVALIDDATA;
    *pts = av_rescale_q(f->best_effort_timestamp - origin(r), r->stream->time_base, microseconds);
    int w = r->rotation % 2 ? r->dh : r->dw;
    int h = r->rotation % 2 ? r->dw : r->dh;
    r->scale = sws_getCachedContext(r->scale, f->width, f->height, f->format,
        w, h, format, SWS_BILINEAR, NULL, NULL, NULL);
    if (!r->scale) return AVERROR(ENOMEM);
    const int *matrix = sws_getCoefficients(f->colorspace == AVCOL_SPC_SMPTE170M ||
        f->colorspace == AVCOL_SPC_BT470BG ? SWS_CS_ITU601 : SWS_CS_ITU709);
    int rc = sws_setColorspaceDetails(r->scale, matrix, f->color_range == AVCOL_RANGE_JPEG,
        matrix, 1, 0, 1 << 16, 1 << 16);
    if (rc < 0) return rc;
    int x0 = (r->width - r->dw) / 2, y0 = (r->height - r->dh) / 2;
    if (x0 || y0 || r->dw != r->width || r->dh != r->height) {
        for (int i = 0; i < r->width * r->height; i++) {
            memset(out + i * 4, 0, 3);
            out[i * 4 + 3] = 0;
        }
    }
    uint8_t *base = out + ((size_t)y0 * r->width + x0) * 4;
    uint8_t *data[] = {r->rotation ? r->rotated : base, NULL, NULL, NULL};
    int stride[] = {4 * (r->rotation ? w : r->width), 0, 0, 0};
    rc = sws_scale(r->scale, (const uint8_t *const *)f->data, f->linesize, 0, f->height, data, stride);
    if (rc != h) return rc < 0 ? rc : AVERROR_INVALIDDATA;
    if (r->rotation) {
        for (int y = 0; y < h; y++) {
            for (int x = 0; x < w; x++) {
                int dx = r->rotation == 1 ? y : r->rotation == 2 ? w - 1 - x : h - 1 - y;
                int dy = r->rotation == 1 ? w - 1 - x : r->rotation == 2 ? h - 1 - y : x;
                memcpy(base + ((size_t)dy * r->width + dx) * 4, r->rotated + ((size_t)y * w + x) * 4, 4);
            }
        }
    }
    return 0;
}

int reader_next(Reader *r, uint8_t *bgra, int64_t *pts) {
    av_frame_unref(r->current);
    int rc = 0;
    if (r->ahead->buf[0]) {
        av_frame_move_ref(r->current, r->ahead);
    } else {
        rc = receive(r, r->current);
    }
    if (rc < 0) return rc;
    rc = pixels(r, r->current, bgra, pts, AV_PIX_FMT_BGRA);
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

int reader_at(Reader *r, int64_t us, int seek, int rgba, uint8_t *out, int64_t *pts) {
    int64_t target = origin(r) + av_rescale_q_rnd(us, microseconds, r->stream->time_base, AV_ROUND_DOWN);
    int64_t seek_time = target;
    int64_t current = r->current->buf[0] ? r->current->best_effort_timestamp : AV_NOPTS_VALUE;
#ifndef __APPLE__
    // Reuse the cursor when a forward jump would seek to a keyframe already
    // decoded. Bound the work for unusually long GOPs or sparse timestamps.
    if (seek && current != AV_NOPTS_VALUE && current <= target &&
        target - current <= av_rescale_q(2, (AVRational){1, 1}, r->stream->time_base)) {
        int key = av_index_search_timestamp(r->stream, target, AVSEEK_FLAG_BACKWARD);
        const AVIndexEntry *entry = key < 0 ? NULL : avformat_index_get_entry(r->stream, key);
        if (entry && entry->timestamp <= current) seek = 0;
    }
#endif
    if (seek || (current != AV_NOPTS_VALUE && current > target)) {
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
    return pixels(r, r->current, out, pts, rgba ? AV_PIX_FMT_RGBA : AV_PIX_FMT_BGRA);
}

int media_eof(void) { return AVERROR_EOF; }
void media_error(int code, char *out, size_t size) { av_strerror(code, out, size); }
