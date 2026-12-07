//go:build cgo && (darwin || windows || (linux && !android))

#include "native.h"
#include <string.h>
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
    int block;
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

static int open_track(AVFormatContext *format, Track *t, const char *name, const ExportOptions *opts,
                      enum AVPixelFormat pixels, const char *preference, int preferred) {
    const AVCodec *type = avcodec_find_encoder_by_name(name);
    if (!type) return AVERROR_ENCODER_NOT_FOUND;
    t->codec = avcodec_alloc_context3(type);
    t->frame = av_frame_alloc();
    if (!t->codec || !t->frame) return AVERROR(ENOMEM);
    AVCodecContext *c = t->codec;
    AVFrame *f = t->frame;
    if (format->oformat->flags & AVFMT_GLOBALHEADER) c->flags |= AV_CODEC_FLAG_GLOBAL_HEADER;
    if (type->type == AVMEDIA_TYPE_VIDEO) {
        c->width = f->width = opts->width;
        c->height = f->height = opts->height;
        c->pix_fmt = pixels;
        f->format = pixels == AV_PIX_FMT_VAAPI ? AV_PIX_FMT_NV12 : pixels;
        c->color_range = f->color_range = AVCOL_RANGE_MPEG;
        c->colorspace = f->colorspace = AVCOL_SPC_BT709;
        c->color_primaries = f->color_primaries = AVCOL_PRI_BT709;
        c->color_trc = f->color_trc = AVCOL_TRC_BT709;
        c->framerate = (AVRational){opts->fps, 1};
        c->time_base = (AVRational){1, opts->fps};
        c->bit_rate = opts->bitrate;
        c->gop_size = opts->fps * 2;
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
            frames->width = c->width;
            frames->height = c->height;
            frames->initial_pool_size = 12;
            if ((rc = av_hwframe_ctx_init(c->hw_frames_ctx)) < 0) return rc;
        }
        if (preference) {
            int rc = av_opt_set_int(c->priv_data, preference, preferred, 0);
            if (rc < 0) return rc;
        }
    } else {
        c->ch_layout = (AVChannelLayout)AV_CHANNEL_LAYOUT_STEREO;
        int pcm = type->id == AV_CODEC_ID_PCM_S16LE;
        c->sample_fmt = f->format = pcm ? AV_SAMPLE_FMT_S16 : AV_SAMPLE_FMT_FLTP;
        c->sample_rate = f->sample_rate = RATE;
        c->time_base = (AVRational){1, RATE};
        c->bit_rate = pcm ? RATE * 32 : 192000;
        int rc = av_channel_layout_copy(&f->ch_layout, &c->ch_layout);
        if (rc < 0) return rc;
    }
    int rc = avcodec_open2(c, type, NULL);
    if (rc < 0) return rc;
    if (type->type == AVMEDIA_TYPE_AUDIO) f->nb_samples = t->block = c->frame_size ? c->frame_size : 1024;
    rc = av_frame_get_buffer(f, 32);
    if (rc < 0) return rc;
    t->stream = avformat_new_stream(format, NULL);
    if (!t->stream) return AVERROR(ENOMEM);
    t->stream->time_base = c->time_base;
    if (type->type == AVMEDIA_TYPE_VIDEO) {
        t->stream->avg_frame_rate = c->framerate;
    }
    rc = avcodec_parameters_from_context(t->stream->codecpar, c);
    if (rc >= 0 && c->codec_id == AV_CODEC_ID_HEVC) t->stream->codecpar->codec_tag = MKTAG('h', 'v', 'c', '1');
    return rc;
}

static int try_video(Exporter *e, const ExportOptions *opts, const char *name, enum AVPixelFormat pixels,
                     const char *preference, int preferred) {
    int rc = open_track(e->format, &e->video, name, opts, pixels, preference, preferred);
    if (rc < 0 && !e->video.stream) {
        av_frame_free(&e->video.frame);
        avcodec_free_context(&e->video.codec);
    }
    return rc;
}

static int open_video(Exporter *e, const ExportOptions *opts) {
#if defined(_WIN32)
    const char *name = opts->hevc ? "hevc_mf" : "h264_mf";
    int rc = try_video(e, opts, name, AV_PIX_FMT_NV12, "hw_encoding", 1);
    if (rc < 0 && !e->video.stream) rc = try_video(e, opts, name, AV_PIX_FMT_NV12, "hw_encoding", 0);
#elif defined(__linux__)
    const char *name = opts->hevc ? "hevc_vaapi" : "h264_vaapi";
    int rc = try_video(e, opts, name, AV_PIX_FMT_VAAPI, NULL, 0);
    if (rc < 0 && !opts->hevc && !e->video.stream)
        rc = try_video(e, opts, "libopenh264", AV_PIX_FMT_YUV420P, NULL, 0);
#else
    const char *name = opts->hevc ? "hevc_videotoolbox" : "h264_videotoolbox";
    int rc = try_video(e, opts, name, AV_PIX_FMT_NV12, "allow_sw", 0);
    if (rc < 0 && !e->video.stream) rc = try_video(e, opts, name, AV_PIX_FMT_NV12, "allow_sw", 1);
#endif
    return rc;
}

const char *export_probe_video(const ExportOptions *opts, int *err) {
    Exporter *e = av_mallocz(sizeof(*e));
    if (!e) { *err = AVERROR(ENOMEM); return NULL; }
    *err = avformat_alloc_output_context2(&e->format, NULL, opts->muxer, NULL);
    if (*err >= 0) *err = open_video(e, opts);
    const char *name = *err < 0 ? NULL : export_encoder(e);
    export_close(e);
    return name;
}

Exporter *export_open(const char *path, int *err) {
    return export_open_size(path, WIDTH, HEIGHT, 0, err);
}

Exporter *export_open_size(const char *path, int width, int height, int rgba, int *err) {
    ExportOptions opts = {width, height, FPS, rgba, 24000000LL * width * height / (WIDTH * HEIGHT), 0, "mp4"};
    return export_open_options(path, &opts, err);
}

Exporter *export_open_options(const char *path, const ExportOptions *opts, int *err) {
    return export_open_cover(path, opts, NULL, 0, 0, 0, err);
}

Exporter *export_open_cover(const char *path, const ExportOptions *opts, const uint8_t *jpeg, int size, int width, int height, int *err) {
    Exporter *e = av_mallocz(sizeof(*e));
    *err = AVERROR(ENOMEM);
    if (!e) return NULL;
    e->width = opts->width;
    e->height = opts->height;
    e->packet = av_packet_alloc();
    if (!e->packet) goto fail;
    if ((*err = avformat_alloc_output_context2(&e->format, NULL, opts->muxer, path)) < 0) goto fail;
    if (e->width) {
        if ((*err = open_video(e, opts)) < 0) goto fail;
        if (e->video.codec->hw_frames_ctx && !(e->surface = av_frame_alloc())) {
            *err = AVERROR(ENOMEM);
            goto fail;
        }
        e->scale = sws_getContext(e->width, e->height, opts->rgba ? AV_PIX_FMT_RGBA : AV_PIX_FMT_BGRA,
            e->width, e->height, e->video.frame->format, SWS_BILINEAR, NULL, NULL, NULL);
        if (!e->scale) {
            *err = AVERROR(ENOMEM);
            goto fail;
        }
        const int *matrix = sws_getCoefficients(SWS_CS_ITU709);
        if ((*err = sws_setColorspaceDetails(e->scale, matrix, 1, matrix, 0, 0, 1 << 16, 1 << 16)) < 0) goto fail;
    }
    int wav = !strcmp(opts->muxer, "wav");
    if (wav && (*err = av_opt_set(e->format->priv_data, "rf64", "auto", 0)) < 0) goto fail;
    if ((*err = open_track(e->format, &e->audio, wav ? "pcm_s16le" : "aac", opts, AV_PIX_FMT_NONE, NULL, 0)) < 0) goto fail;
    AVStream *cover = NULL;
    if (jpeg) {
        if (strcmp(opts->muxer, "mp4") || size <= 0 || width <= 0 || height <= 0) {
            *err = AVERROR(EINVAL);
            goto fail;
        }
        cover = avformat_new_stream(e->format, NULL);
        if (!cover) {
            *err = AVERROR(ENOMEM);
            goto fail;
        }
        cover->disposition = AV_DISPOSITION_ATTACHED_PIC;
        cover->time_base = (AVRational){1, 1};
        cover->codecpar->codec_type = AVMEDIA_TYPE_VIDEO;
        cover->codecpar->codec_id = AV_CODEC_ID_MJPEG;
        cover->codecpar->width = width;
        cover->codecpar->height = height;
    }
    if ((*err = avio_open(&e->format->pb, path, AVIO_FLAG_WRITE)) < 0 ||
        (*err = avformat_write_header(e->format, NULL)) < 0) goto fail;
    if (cover) {
        if ((*err = av_new_packet(e->packet, size)) < 0) goto fail;
        memcpy(e->packet->data, jpeg, size);
        e->packet->stream_index = cover->index;
        e->packet->pts = e->packet->dts = 0;
        e->packet->flags = AV_PKT_FLAG_KEY;
        if ((*err = av_interleaved_write_frame(e->format, e->packet)) < 0) goto fail;
    }
    return e;
fail:
    export_close(e);
    return NULL;
}

const char *export_encoder(Exporter *e) { return e->video.codec ? e->video.codec->codec->name : e->audio.codec->codec->name; }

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
    if (!t->codec) return AVERROR(EINVAL);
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

int export_audio_size(Exporter *e) { return e->audio.block; }

static int audio(Exporter *e, const int16_t *pcm, int count, int channels) {
    Track *t = &e->audio;
    AVFrame *f = t->frame;
    if (count <= 0 || count > t->block) return AVERROR(EINVAL);
    f->nb_samples = t->block;
    int rc = av_frame_make_writable(f);
    if (rc < 0) return rc;
    f->nb_samples = count;
    f->pts = t->next_pts;
    f->duration = count;
    t->next_pts += count;
    for (int i = 0; i < count; i++) {
        int16_t left = pcm[i * channels], right = pcm[i * channels + channels - 1];
        if (f->format == AV_SAMPLE_FMT_S16) {
            ((int16_t *)f->data[0])[2*i] = left;
            ((int16_t *)f->data[0])[2*i+1] = right;
        } else {
            ((float *)f->data[0])[i] = left / 32768.0f;
            ((float *)f->data[1])[i] = right / 32768.0f;
        }
    }
    return write_packets(e, t, f);
}

int export_audio(Exporter *e, const int16_t *pcm, int count) { return audio(e, pcm, count, 1); }
int export_audio_stereo(Exporter *e, const int16_t *pcm, int count) { return audio(e, pcm, count, 2); }

int export_finish(Exporter *e) {
    int rc = e->video.codec ? write_packets(e, &e->video, NULL) : 0;
    if (rc < 0) return rc;
    rc = write_packets(e, &e->audio, NULL);
    if (rc < 0) return rc;
    rc = av_write_trailer(e->format);
    if (rc < 0) return rc;
    return avio_closep(&e->format->pb);
}
