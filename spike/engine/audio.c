//go:build cgo && (darwin || windows || (linux && !android))

#include "native.h"
#include "input.h"
#include <libavcodec/avcodec.h>
#include <libswresample/swresample.h>

struct AudioReader {
    AVFormatContext *format;
    AVIOContext *io;
    AVCodecContext *codec;
    AVStream *stream;
    AVPacket *packet;
    AVFrame *frame;
    SwrContext *swr;
    int64_t cursor;
    int started, flushing;
};

void audio_close(AudioReader *r) {
    if (!r) return;
    swr_free(&r->swr);
    av_frame_free(&r->frame);
    av_packet_free(&r->packet);
    avcodec_free_context(&r->codec);
    media_input_close(&r->format, &r->io);
    av_free(r);
}

AudioReader *audio_open(const char *path, int *err) {
    AudioReader *r = av_mallocz(sizeof(*r));
    const AVCodec *codec = NULL;
    *err = AVERROR(ENOMEM);
    if (!r) return NULL;
    if ((*err = media_input_open(&r->format, &r->io, path)) < 0 ||
        (*err = avformat_find_stream_info(r->format, NULL)) < 0) goto fail;
    int index = av_find_best_stream(r->format, AVMEDIA_TYPE_AUDIO, -1, -1, &codec, 0);
    if ((*err = index) < 0) goto fail;
    r->stream = r->format->streams[index];
    r->codec = avcodec_alloc_context3(codec);
    r->packet = av_packet_alloc();
    r->frame = av_frame_alloc();
    if (!r->codec || !r->packet || !r->frame) {
        *err = AVERROR(ENOMEM);
        goto fail;
    }
    if ((*err = avcodec_parameters_to_context(r->codec, r->stream->codecpar)) < 0 ||
        (*err = avcodec_open2(r->codec, codec, NULL)) < 0) goto fail;
    return r;
fail:
    audio_close(r);
    return NULL;
}

static int receive_audio(AudioReader *r) {
    for (;;) {
        int rc = avcodec_receive_frame(r->codec, r->frame);
        if (rc != AVERROR(EAGAIN)) return rc;
        if (r->flushing) return AVERROR_EOF;
        do {
            av_packet_unref(r->packet);
            rc = av_read_frame(r->format, r->packet);
        } while (rc >= 0 && r->packet->stream_index != r->stream->index);
        if (rc < 0 && rc != AVERROR_EOF) return rc;
        r->flushing = rc == AVERROR_EOF;
        rc = avcodec_send_packet(r->codec, r->flushing ? NULL : r->packet);
        av_packet_unref(r->packet);
        if (rc < 0) return rc;
    }
}

int audio_info(AudioReader *r, int64_t *start_us, int64_t *duration_us) {
    AVRational us = {1, 1000000};
    *start_us = r->stream->start_time == AV_NOPTS_VALUE ? 0 : av_rescale_q(r->stream->start_time, r->stream->time_base, us);
    *duration_us = r->stream->duration == AV_NOPTS_VALUE ? r->format->duration : av_rescale_q(r->stream->duration, r->stream->time_base, us);
    return *duration_us > 0 ? 0 : AVERROR_INVALIDDATA;
}

int audio_next(AudioReader *r, int64_t origin_us, int64_t *offset, int16_t *pcm, int capacity) {
    const AVRational out_base = {1, RATE}, us = {1, 1000000};
    uint8_t *out[] = {(uint8_t *)pcm};
    for (;;) {
        int rc = receive_audio(r);
        if (rc == AVERROR_EOF && r->swr) {
            *offset = r->cursor;
            rc = swr_convert(r->swr, out, capacity, NULL, 0);
            if (rc > 0) r->cursor += rc;
            return rc ? rc : AVERROR_EOF;
        }
        if (rc < 0) return rc;
        AVFrame *f = r->frame;
        if (!r->swr) {
            AVChannelLayout stereo = AV_CHANNEL_LAYOUT_STEREO;
            if ((rc = swr_alloc_set_opts2(&r->swr, &stereo, AV_SAMPLE_FMT_S16, RATE,
                    &f->ch_layout, f->format, f->sample_rate, 0, NULL)) < 0 ||
                (rc = swr_init(r->swr)) < 0) return rc;
        }
        int64_t candidate = r->cursor;
        if (f->best_effort_timestamp != AV_NOPTS_VALUE) {
            candidate = av_rescale_q(f->best_effort_timestamp, r->stream->time_base, out_base)
                - av_rescale_q(origin_us, us, out_base) - swr_get_delay(r->swr, RATE);
        }
        // Rounded timestamps from millisecond timebases may differ slightly
        // between adjacent packets. Preserve the continuous sample clock.
        if (!r->started || llabs(candidate - r->cursor) > RATE / 500) r->cursor = candidate;
        r->started = 1;
        *offset = r->cursor;
        if (swr_get_out_samples(r->swr, f->nb_samples) > capacity) return AVERROR(ENOBUFS);
        rc = swr_convert(r->swr, out, capacity, (const uint8_t *const *)f->extended_data, f->nb_samples);
        av_frame_unref(f);
        if (rc > 0) r->cursor += rc;
        if (rc != 0) return rc;
    }
}
