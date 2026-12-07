#include <stdint.h>

typedef struct WindowVideo WindowVideo;
WindowVideo *window_video_open(uintptr_t device, uintptr_t context, const char *vertex,
                              const char *pixel, char *error, int error_size);
void window_video_close(WindowVideo *v);
long window_video_upload(WindowVideo *v, unsigned index, unsigned w, unsigned h,
                         const void *pixels, unsigned pitch, unsigned channels);
long window_video_scratch(WindowVideo *v, unsigned slot, unsigned w, unsigned h);
uintptr_t window_video_prepared_target(WindowVideo *v, unsigned slot, unsigned w, unsigned h);
double window_video_draw(WindowVideo *v, uintptr_t rtv, unsigned w, unsigned h, const float *uniforms,
                         int input, int output, int prep_slot, unsigned prepared,
                         const unsigned *sources, int profile);
