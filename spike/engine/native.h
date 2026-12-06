#ifndef PHASE0_NATIVE_H
#define PHASE0_NATIVE_H

#include <stdint.h>
#include <stddef.h>

enum { WIDTH = 1920, HEIGHT = 1080, FPS = 30, RATE = 48000 };

typedef struct Reader Reader;
Reader *reader_open(const char *path, int *err);
Reader *reader_open_size(const char *path, int width, int height, int *err);
int reader_info(Reader *r, int64_t *duration_us, int64_t *start_us, int *width, int *height, int *has_audio);
void reader_close(Reader *r);
int reader_next(Reader *r, uint8_t *bgra, int64_t *pts);
void reader_content_size(Reader *r, int *width, int *height);
int reader_at(Reader *r, int64_t us, int seek, int rgba, int content, uint8_t *out, int64_t *pts);
int reader_at_nv12(Reader *r, int64_t us, int seek, uint8_t *out, int64_t *pts);
int reader_nv12_unsupported(int code);
int nv12_rgba(const uint8_t *src, uint8_t *dst, int w, int h, int full);
int media_eof(void);
void media_error(int code, char *out, size_t size);

typedef struct Mixer Mixer;
Mixer *mixer_open(const uint8_t *mask, int mask_w, int mask_h);
void mixer_close(Mixer *m);
int mixer_render(Mixer *m, const uint8_t *a, const uint8_t *b, float blend, int flash);
int mixer_read(Mixer *m, uint8_t *bgra);
uintptr_t mixer_surface(Mixer *m);
void surface_retain(uintptr_t surface);
void surface_release(uintptr_t surface);
typedef struct PersonMatte PersonMatte;
PersonMatte *person_matte_open(void);
void person_matte_close(PersonMatte *p);
int person_matte_frame(PersonMatte *p,const uint8_t *rgba,int w,int h,uint8_t *mask,int mw,int mh);
uintptr_t surface_from_rgba(const uint8_t *pixels,int width,int height);

typedef struct Exporter Exporter;
Exporter *export_open(const char *path, int *err);
Exporter *export_open_size(const char *path, int width, int height, int rgba, int *err);
typedef struct {
    int width, height, fps, rgba;
    int64_t bitrate;
    int hevc;
    const char *muxer;
} ExportOptions;
Exporter *export_open_options(const char *path, const ExportOptions *opts, int *err);
Exporter *export_open_cover(const char *path, const ExportOptions *opts, const uint8_t *jpeg, int size, int width, int height, int *err);
const char *export_probe_video(const ExportOptions *opts, int *err);
void export_close(Exporter *e);
const char *export_encoder(Exporter *e);
int export_video(Exporter *e, const uint8_t *bgra);
int export_audio_size(Exporter *e);
int export_audio(Exporter *e, const int16_t *pcm, int count);
int export_audio_stereo(Exporter *e, const int16_t *pcm, int count);
int export_finish(Exporter *e);

typedef struct Composition Composition;
Composition *composition_open(int width, int height, const char *shader);
void composition_close(Composition *p);
int composition_layer(Composition *p, int index, const uint8_t *pixels, int width, int height, const float *params);
int composition_grade(Composition *p, int index, const uint8_t *pixels, int width, int height);
int composition_render(Composition *p, int layers, uint8_t *rgba);
int composition_render_pass(Composition *p, const float *viewport, int previous,
                            const float *params, size_t param_bytes, uint8_t *rgba, double *gpu_seconds);

typedef struct AudioReader AudioReader;
AudioReader *audio_open(const char *path, int *err);
int audio_info(AudioReader *r, int64_t *start_us, int64_t *duration_us);
// The buffer holds interleaved stereo samples at 48 kHz. The returned
// offset is on the asset timeline relative to the first video PTS.
int audio_next(AudioReader *r, int64_t origin_us, int64_t *offset, int16_t *pcm, int capacity);
void audio_close(AudioReader *r);

typedef struct Playback Playback;
Playback *playback_open(const char **paths, int files, const int64_t *ranges, int count, int *err);
int64_t playback_position(Playback *p);
void playback_close(Playback *p);

#endif
