#ifndef PHASE0_NATIVE_H
#define PHASE0_NATIVE_H

#include <stdint.h>
#include <stddef.h>

enum { WIDTH = 1920, HEIGHT = 1080, FPS = 30, RATE = 48000 };

typedef struct Reader Reader;
Reader *reader_open(const char *path, int *err);
void reader_close(Reader *r);
int reader_next(Reader *r, uint8_t *bgra, int64_t *pts);
int reader_at(Reader *r, int64_t us, int seek, uint8_t *bgra, int64_t *pts);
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

typedef struct Exporter Exporter;
Exporter *export_open(const char *path, int *err);
void export_close(Exporter *e);
int export_video(Exporter *e, const uint8_t *bgra);
int export_audio_size(Exporter *e);
int export_audio(Exporter *e, const int16_t *pcm, int count);
int export_finish(Exporter *e);

#endif
