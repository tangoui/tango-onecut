//go:build darwin && cgo

#include "native.h"
#include <AudioToolbox/AudioToolbox.h>
#include <fcntl.h>
#include <stdatomic.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

enum { BLOCK = 1024, BYTES = 4, BUFFERS = 3 };
struct Playback {
    AudioQueueRef queue;
    int *fds, files, count, index;
    int64_t *ranges, offset, total;
    atomic_int queued, finished;
};

static int fill(Playback *p, AudioQueueBufferRef b) {
    uint8_t *data = b->mAudioData;
    int count = 0;
    while (count < BLOCK && p->index < p->count) {
        int64_t *span = p->ranges + 3 * p->index;
        int n = BLOCK - count;
        if (n > span[1] - p->offset) n = (int)(span[1] - p->offset);
        if (n > 0) {
            uint8_t *dst = data + count * BYTES;
            memset(dst, 0, n * BYTES);
            if (span[2] >= 0) (void)pread(p->fds[span[2]], dst, n * BYTES, (span[0] + p->offset) * BYTES);
            count += n;
            p->offset += n;
        }
        if (p->offset == span[1]) {
            p->index++;
            p->offset = 0;
        }
    }
    if (count == 0) {
        if (atomic_load(&p->queued) == 0) atomic_store(&p->finished, 1);
        return 0;
    }
    b->mAudioDataByteSize = count * BYTES;
    atomic_fetch_add(&p->queued, 1);
    int rc = AudioQueueEnqueueBuffer(p->queue, b, 0, NULL);
    if (rc) atomic_fetch_sub(&p->queued, 1);
    return rc;
}

static void output(void *user, AudioQueueRef queue, AudioQueueBufferRef buffer) {
    (void)queue;
    Playback *p = user;
    atomic_fetch_sub(&p->queued, 1);
    if (fill(p, buffer)) atomic_store(&p->finished, 1);
}

void playback_close(Playback *p) {
    if (!p) return;
    if (p->queue) {
        AudioQueueStop(p->queue, true);
        AudioQueueDispose(p->queue, true);
    }
    for (int i = 0; i < p->files; i++) if (p->fds[i] >= 0) close(p->fds[i]);
    free(p->fds);
    free(p->ranges);
    free(p);
}

Playback *playback_open(const char **paths, int files, const int64_t *ranges, int count, int *err) {
    *err = -1;
    Playback *p = calloc(1, sizeof(*p));
    if (!p) return NULL;
    if (files > 0) {
        p->fds = malloc(files * sizeof(int));
        if (!p->fds) goto fail;
        p->files = files;
        for (int i = 0; i < files; i++) p->fds[i] = -1;
        for (int i = 0; i < files; i++) if ((p->fds[i] = open(paths[i], O_RDONLY)) < 0) goto fail;
    }
    p->ranges = malloc(count * 3 * sizeof(int64_t));
    if (!p->ranges) goto fail;
    memcpy(p->ranges, ranges, count * 3 * sizeof(int64_t));
    p->count = count;
    for (int i = 0; i < count; i++) p->total += ranges[3*i+1];
    atomic_init(&p->queued, 0);
    atomic_init(&p->finished, 0);
    AudioStreamBasicDescription format = {
        .mSampleRate = RATE, .mFormatID = kAudioFormatLinearPCM,
        .mFormatFlags = kAudioFormatFlagIsSignedInteger | kAudioFormatFlagIsPacked,
        .mBytesPerPacket = BYTES, .mFramesPerPacket = 1, .mBytesPerFrame = BYTES,
        .mChannelsPerFrame = 2, .mBitsPerChannel = 16,
    };
    *err = AudioQueueNewOutput(&format, output, p, NULL, NULL, 0, &p->queue);
    if (*err) goto fail;
    for (int i = 0; i < BUFFERS && p->index < count; i++) {
        AudioQueueBufferRef buffer;
        *err = AudioQueueAllocateBuffer(p->queue, BLOCK * BYTES, &buffer);
        if (*err || (*err = fill(p, buffer))) goto fail;
    }
    *err = AudioQueueStart(p->queue, NULL);
    if (*err) goto fail;
    return p;
fail:
    playback_close(p);
    return NULL;
}

int64_t playback_position(Playback *p) {
    if (atomic_load(&p->finished)) return p->total;
    AudioTimeStamp now = {0};
    if (AudioQueueGetCurrentTime(p->queue, NULL, &now, NULL) || !(now.mFlags & kAudioTimeStampSampleTimeValid)) return -1;
    if (now.mSampleTime < 0) return 0;
    return now.mSampleTime > p->total ? p->total : (int64_t)now.mSampleTime;
}
