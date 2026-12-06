#ifndef YIJIAN_MEDIA_INPUT_H
#define YIJIAN_MEDIA_INPUT_H

#include <libavformat/avformat.h>

#ifdef _WIN32
int media_input_open(AVFormatContext **format, AVIOContext **io, const char *path);
void media_input_close(AVFormatContext **format, AVIOContext **io);
#else
static inline int media_input_open(AVFormatContext **format, AVIOContext **io, const char *path) {
    return avformat_open_input(format, path, NULL, NULL);
}

static inline void media_input_close(AVFormatContext **format, AVIOContext **io) {
    avformat_close_input(format);
}
#endif

#endif
