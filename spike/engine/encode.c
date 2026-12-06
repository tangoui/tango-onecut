//go:build cgo && (darwin || windows || (linux && !android))

#include "native.h"
#include <libavcodec/avcodec.h>
#include <libavformat/avformat.h>
#include <libavutil/opt.h>
#include <libavutil/hwcontext.h>
#include <libswscale/swscale.h>

typedef struct {
    AVCodecContext *codec;
    AVStream *stream;
    AVFrame *frame;
    int64_t next_pts;
} Track;

struct Exporter {
    AVFormatContext *format;
    AVPacket *packet;
    Track video, audio;
    SwsContext *scale;
    int width, height;
    AVFrame *surface;
};

void export_close(Exporter *e) {
    if (!e) return;
    av_frame_free(&e->video.frame);
    av_frame_free(&e->audio.frame);
    av_frame_free(&e->surface);
    avcodec_free_context(&e->video.codec);
    avcodec_free_context(&e->audio.codec);
    av_packet_free(&e->packet);
    sws_freeContext(e->scale);
    if (e->format) {
        avio_closep(&e->format->pb);
        avformat_free_context(e->format);
    }
    av_free(e);
}

static int open_track(AVFormatContext *format, Track *t, const char *name, int width, int height,
                      enum AVPixelFormat pixels, int prefer_hardware) {
    const AVCodec *type = avcodec_find_encoder_by_name(name);
    if (!type) return AVERROR_ENCODER_NOT_FOUND;
    t->codec = avcodec_alloc_context3(type);
    t->frame = av_frame_alloc();
    if (!t->codec || !t->frame) return AVERROR(ENOMEM);
    AVCodecContext *c = t->codec;
    AVFrame *f = t->frame;
    if (format->oformat->flags & AVFMT_GLOBALHEADER) c->flags |= AV_CODEC_FLAG_GLOBAL_HEADER;
    if (type->type == AVMEDIA_TYPE_VIDEO) {
        c->width = f->width = width;
        c->height = f->height = height;
        c->pix_fmt = pixels;
        f->format = pixels == AV_PIX_FMT_VAAPI ? AV_PIX_FMT_NV12 : pixels;
        c->color_range = f->color_range = AVCOL_RANGE_MPEG;
        c->colorspace = f->colorspace = AVCOL_SPC_BT709;
        c->color_primaries = f->color_primaries = AVCOL_PRI_BT709;
        c->color_trc = f->color_trc = AVCOL_TRC_BT709;
        c->framerate = (AVRational){FPS, 1};
        c->time_base = (AVRational){1, FPS};
        c->bit_rate = 24000000LL * width * height / (WIDTH * HEIGHT);
        c->gop_size = FPS * 2;
        c->max_b_frames = 0;
        if (pixels == AV_PIX_FMT_VAAPI) {
            AVBufferRef *device = NULL;
            int rc = av_hwdevice_ctx_create(&device, AV_HWDEVICE_TYPE_VAAPI, NULL, NULL, 0);
            if (rc < 0) return rc;
            c->hw_frames_ctx = av_hwframe_ctx_alloc(device);
            av_buffer_unref(&device);
            if (!c->hw_frames_ctx) return AVERROR(ENOMEM);
            AVHWFramesContext *frames = (AVHWFramesContext *)c->hw_frames_ctx->data;
            frames->format = pixels;
            frames->sw_format = f->format;
            frames->width = width;
            frames->height = height;
            frames->initial_pool_size = 12;
            if ((rc = av_hwframe_ctx_init(c->hw_frames_ctx)) < 0) return rc;
        }
        if (prefer_hardware) {
            int rc = av_opt_set_int(c->priv_data, "hw_encoding", 1, 0);
            if (rc < 0) return rc;
        }
    } else {
        c->ch_layout = (AVChannelLayout)AV_CHANNEL_LAYOUT_STEREO;
        c->sample_fmt = f->format = AV_SAMPLE_FMT_FLTP;
        c->sample_rate = f->sample_rate = RATE;
        c->time_base = (AVRational){1, RATE};
        c->bit_rate = 192000;
        int rc = av_channel_layout_copy(&f->ch_layout, &c->ch_layout);
        if (rc < 0) return rc;
    }
    int rc = avcodec_open2(c, type, NULL);
    if (rc < 0) return rc;
    t->stream = avformat_new_stream(format, NULL);
    if (!t->stream) return AVERROR(ENOMEM);
    t->stream->time_base = c->time_base;
    if (type->type == AVMEDIA_TYPE_VIDEO) {
        t->stream->avg_frame_rate = c->framerate;
    } else {
        f->nb_samples = c->frame_size;
    }
    rc = avcodec_parameters_from_context(t->stream->codecpar, c);
    if (rc < 0) return rc;
    return av_frame_get_buffer(f, 32);
}

static int open_video(Exporter *e, const char *name, enum AVPixelFormat pixels, int hardware) {
    int rc = open_track(e->format, &e->video, name, e->width, e->height, pixels, hardware);
    if (rc < 0 && !e->video.stream) {
        av_frame_free(&e->video.frame);
        avcodec_free_context(&e->video.codec);
    }
    return rc;
}

Exporter *export_open(const char *path, int *err) {
    return export_open_size(path, WIDTH, HEIGHT, 0, err);
}

Exporter *export_open_size(const char *path, int width, int height, int rgba, int *err) {
    Exporter *e = av_mallocz(sizeof(*e));
    *err = AVERROR(ENOMEM);
    if (!e) return NULL;
    e->width = width;
    e->height = height;
    e->packet = av_packet_alloc();
    if (!e->packet) goto fail;
    if ((*err = avformat_alloc_output_context2(&e->format, NULL, "mp4", path)) < 0) goto fail;
#if defined(_WIN32)
    *err = open_video(e, "h264_mf", AV_PIX_FMT_NV12, 1);
    if (*err < 0 && !e->video.stream) *err = open_video(e, "h264_mf", AV_PIX_FMT_NV12, 0);
#elif defined(__linux__)
    *err = open_video(e, "h264_vaapi", AV_PIX_FMT_VAAPI, 0);
    if (*err < 0 && !e->video.stream) *err = open_video(e, "libopenh264", AV_PIX_FMT_YUV420P, 0);
#else
    *err = open_video(e, "h264_videotoolbox", AV_PIX_FMT_YUV420P, 0);
#endif
    if (*err < 0) goto fail;
    if (e->video.codec->hw_frames_ctx && !(e->surface = av_frame_alloc())) {
        *err = AVERROR(ENOMEM);
        goto fail;
    }
    e->scale = sws_getContext(width, height, rgba ? AV_PIX_FMT_RGBA : AV_PIX_FMT_BGRA, width, height,
        e->video.frame->format, SWS_BILINEAR, NULL, NULL, NULL);
    if (!e->scale) {
        *err = AVERROR(ENOMEM);
        goto fail;
    }
    const int *matrix = sws_getCoefficients(SWS_CS_ITU709);
    if ((*err = sws_setColorspaceDetails(e->scale, matrix, 1, matrix, 0, 0, 1 << 16, 1 << 16)) < 0 ||
        (*err = open_track(e->format, &e->audio, "aac", width, height, AV_PIX_FMT_NONE, 0)) < 0 ||
        (*err = avio_open(&e->format->pb, path, AVIO_FLAG_WRITE)) < 0 ||
        (*err = avformat_write_header(e->format, NULL)) < 0) goto fail;
    return e;
fail:
    export_close(e);
    return NULL;
}

const char *export_encoder(Exporter *e) { return e->video.codec->codec->name; }

static int write_packets(Exporter *e, Track *t, AVFrame *f) {
    int rc = avcodec_send_frame(t->codec, f);
    if (rc < 0) return rc;
    while ((rc = avcodec_receive_packet(t->codec, e->packet)) >= 0) {
        av_packet_rescale_ts(e->packet, t->codec->time_base, t->stream->time_base);
        e->packet->stream_index = t->stream->index;
        rc = av_interleaved_write_frame(e->format, e->packet);
        if (rc < 0) return rc;
    }
    return rc == AVERROR(EAGAIN) || rc == AVERROR_EOF ? 0 : rc;
}

int export_video(Exporter *e, const uint8_t *bgra) {
    Track *t = &e->video;
    AVFrame *f = t->frame;
    int rc = av_frame_make_writable(f);
    if (rc < 0) return rc;
    const uint8_t *src[] = {bgra, NULL, NULL, NULL};
    int stride[] = {e->width * 4, 0, 0, 0};
    rc = sws_scale(e->scale, src, stride, 0, e->height, f->data, f->linesize);
    if (rc != e->height) return rc < 0 ? rc : AVERROR_INVALIDDATA;
    f->pts = t->next_pts++;
    f->duration = 1;
    if (e->surface) {
        av_frame_unref(e->surface);
        if ((rc = av_hwframe_get_buffer(t->codec->hw_frames_ctx, e->surface, 0)) < 0 ||
            (rc = av_hwframe_transfer_data(e->surface, f, 0)) < 0 ||
            (rc = av_frame_copy_props(e->surface, f)) < 0) return rc;
        f = e->surface;
    }
    return write_packets(e, t, f);
}

int export_audio_size(Exporter *e) { return e->audio.codec->frame_size; }

static int audio(Exporter *e, const int16_t *pcm, int count, int channels) {
    Track *t = &e->audio;
    AVFrame *f = t->frame;
    if (count <= 0 || count > t->codec->frame_size) return AVERROR(EINVAL);
    int rc = av_frame_make_writable(f);
    if (rc < 0) return rc;
    f->nb_samples = count;
    f->pts = t->next_pts;
    f->duration = count;
    t->next_pts += count;
    for (int i = 0; i < count; i++) {
        ((float *)f->data[0])[i] = pcm[i * channels] / 32768.0f;
        ((float *)f->data[1])[i] = pcm[i * channels + channels - 1] / 32768.0f;
    }
    return write_packets(e, t, f);
}

int export_audio(Exporter *e, const int16_t *pcm, int count) { return audio(e, pcm, count, 1); }
int export_audio_stereo(Exporter *e, const int16_t *pcm, int count) { return audio(e, pcm, count, 2); }

int export_finish(Exporter *e) {
    int rc = write_packets(e, &e->video, NULL);
    if (rc < 0) return rc;
    rc = write_packets(e, &e->audio, NULL);
    if (rc < 0) return rc;
    rc = av_write_trailer(e->format);
    if (rc < 0) return rc;
    return avio_closep(&e->format->pb);
}
