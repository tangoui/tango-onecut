//go:build cgo && windows

#include "input.h"
#include <libavutil/mem.h>
#include <stdio.h>
#include <windows.h>

static int media_read(void *file, uint8_t *buffer, int size) {
    DWORD read;
    if (!ReadFile(file, buffer, size, &read, NULL)) return AVERROR(EIO);
    return read ? (int)read : AVERROR_EOF;
}

static int64_t media_seek(void *file, int64_t offset, int whence) {
    LARGE_INTEGER pos = {.QuadPart = offset};
    whence &= ~AVSEEK_FORCE;
    if (whence == AVSEEK_SIZE) {
        return GetFileSizeEx(file, &pos) ? pos.QuadPart : AVERROR(EIO);
    }
    DWORD method;
    switch (whence) {
    case SEEK_SET: method = FILE_BEGIN; break;
    case SEEK_CUR: method = FILE_CURRENT; break;
    case SEEK_END: method = FILE_END; break;
    default: return AVERROR(EINVAL);
    }
    return SetFilePointerEx(file, pos, &pos, method) ? pos.QuadPart : AVERROR(EIO);
}

void media_input_close(AVFormatContext **format, AVIOContext **io) {
    avformat_close_input(format);
    if (*io) {
        CloseHandle((*io)->opaque);
        av_freep(&(*io)->buffer);
        avio_context_free(io);
    }
}

int media_input_open(AVFormatContext **format, AVIOContext **io, const char *path) {
    int length = MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, path, -1, NULL, 0);
    if (!length) return AVERROR(EINVAL);
    wchar_t *wide = av_malloc_array(length, sizeof(*wide));
    if (!wide) return AVERROR(ENOMEM);
    MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, path, -1, wide, length);
    // Keep existing decoder handles valid if the editor detects a path replacement.
    HANDLE file = CreateFileW(wide, GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE,
        NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL);
    av_free(wide);
    if (file == INVALID_HANDLE_VALUE) {
        // Preserve libavformat's error mapping and extended-path handling.
        return avformat_open_input(format, path, NULL, NULL);
    }

    const int size = 64 * 1024;
    uint8_t *buffer = av_malloc(size);
    if (buffer) *io = avio_alloc_context(buffer, size, 0, file, media_read, NULL, media_seek);
    if (!*io) {
        av_free(buffer);
        CloseHandle(file);
        return AVERROR(ENOMEM);
    }
    *format = avformat_alloc_context();
    if (!*format) {
        media_input_close(format, io);
        return AVERROR(ENOMEM);
    }
    (*format)->pb = *io;
    (*format)->flags |= AVFMT_FLAG_CUSTOM_IO;
    return avformat_open_input(format, path, NULL, NULL);
}
