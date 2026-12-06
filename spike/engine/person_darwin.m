//go:build darwin && cgo

#import <Foundation/Foundation.h>
#import <Vision/Vision.h>
#import <CoreVideo/CoreVideo.h>
#include "native.h"

struct PersonMatte {
    VNGeneratePersonSegmentationRequest *request;
    VNSequenceRequestHandler *sequence;
};

PersonMatte *person_matte_open(void) {
    if (@available(macOS 12.0, *)) {
        @autoreleasepool {
            PersonMatte *p = calloc(1, sizeof(*p));
            if (!p) return NULL;
            p->request = [[VNGeneratePersonSegmentationRequest alloc] init];
            p->request.revision = VNGeneratePersonSegmentationRequestRevision1;
            p->request.qualityLevel = VNGeneratePersonSegmentationRequestQualityLevelBalanced;
            p->request.outputPixelFormat = kCVPixelFormatType_OneComponent8;
            p->sequence = [[VNSequenceRequestHandler alloc] init];
            return p;
        }
    }
    return NULL;
}

void person_matte_close(PersonMatte *p) {
    if (!p) return;
    [p->request release];
    [p->sequence release];
    free(p);
}

int person_matte_frame(PersonMatte *p, const uint8_t *rgba,int w,int h,uint8_t *mask,int mw,int mh) {
    @autoreleasepool {
        CVPixelBufferRef input=NULL;
        if (CVPixelBufferCreate(kCFAllocatorDefault,w,h,kCVPixelFormatType_32BGRA,NULL,&input)) return -1;
        if (CVPixelBufferLockBaseAddress(input,0)) { CVPixelBufferRelease(input); return -1; }
        uint8_t *base=CVPixelBufferGetBaseAddress(input);
        size_t stride=CVPixelBufferGetBytesPerRow(input);
        for (int y=0;y<h;y++) {
            uint8_t *out=base+y*stride;
            const uint8_t *src=rgba+(size_t)y*w*4;
            for (int x=0;x<w;x++) {
                out[x*4]=src[x*4+2]; out[x*4+1]=src[x*4+1]; out[x*4+2]=src[x*4]; out[x*4+3]=255;
            }
        }
        CVPixelBufferUnlockBaseAddress(input,0);
        NSError *error=nil;
        BOOL ok=[p->sequence performRequests:@[p->request] onCVPixelBuffer:input error:&error];
        CVPixelBufferRelease(input);
        if (!ok) { NSLog(@"Vision person segmentation: %@",error.localizedDescription); return -2; }
        VNPixelBufferObservation *result=p->request.results.firstObject;
        CVPixelBufferRef output=result.pixelBuffer;
        if (!output || CVPixelBufferLockBaseAddress(output,kCVPixelBufferLock_ReadOnly)) return -3;
        const uint8_t *pixels=CVPixelBufferGetBaseAddress(output);
        size_t row=CVPixelBufferGetBytesPerRow(output);
        size_t sw=CVPixelBufferGetWidth(output), sh=CVPixelBufferGetHeight(output);
        for (int y=0;y<mh;y++) {
            for (int x=0;x<mw;x++) {
                mask[y*mw+x]=pixels[((y*sh)/mh)*row+(x*sw)/mw];
            }
        }
        CVPixelBufferUnlockBaseAddress(output,kCVPixelBufferLock_ReadOnly);
        return 0;
    }
}
