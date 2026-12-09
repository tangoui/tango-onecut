//go:build darwin && cgo

#include "native.h"
#import <Foundation/Foundation.h>
#import <IOSurface/IOSurface.h>
#import <Metal/Metal.h>

struct Mixer {
    id<MTLDevice> device;
    id<MTLCommandQueue> queue;
    id<MTLComputePipelineState> pipeline;
    id<MTLTexture> a, b, text, output;
    IOSurfaceRef surface;
};

// Metal texture reads and writes use RGBA values even when storage is BGRA.
static NSString *kernelSource =
    @"#include <metal_stdlib>\n"
    "using namespace metal;\n"
    "kernel void composite(texture2d<float, access::read> a [[texture(0)]],\n"
    "  texture2d<float, access::read> b [[texture(1)]],\n"
    "  texture2d<float, access::read> text [[texture(2)]],\n"
    "  texture2d<float, access::write> out [[texture(3)]],\n"
    "  constant float2 &params [[buffer(0)]], uint2 p [[thread_position_in_grid]]) {\n"
    "  if (p.x >= out.get_width() || p.y >= out.get_height()) return;\n"
    "  float3 rgb = a.read(p).rgb;\n"
    "  if (params.x > 0) rgb = mix(rgb, b.read(p).rgb, params.x);\n"
    "  if (p.x >= 72 && p.x < 780 && p.y >= 884 && p.y < 1000) rgb *= 0.36;\n"
    "  if (p.x >= 96 && p.y >= 900 && p.x < 96 + text.get_width() && p.y < 900 + text.get_height())\n"
    "    rgb = mix(rgb, float3(1), text.read(p - uint2(96, 900)).r);\n"
    "  if (p.x >= 1730 && p.x < 1870 && p.y >= 40 && p.y < 140) rgb = float3(params.y);\n"
    "  out.write(float4(rgb, 1), p);\n"
    "}\n";

void mixer_close(Mixer *m) {
    if (!m) return;
    [m->output release];
    if (m->surface) CFRelease(m->surface);
    [m->text release];
    [m->a release];
    [m->b release];
    [m->pipeline release];
    [m->queue release];
    [m->device release];
    free(m);
}

Mixer *mixer_open(const uint8_t *mask, int mask_w, int mask_h) {
    @autoreleasepool {
        Mixer *m = calloc(1, sizeof(*m));
        if (!m) return NULL;
        m->device = MTLCreateSystemDefaultDevice();
        m->queue = [m->device newCommandQueue];
        NSError *err = nil;
        id<MTLLibrary> lib = [m->device newLibraryWithSource:kernelSource options:nil error:&err];
        id<MTLFunction> fn = [lib newFunctionWithName:@"composite"];
        if (fn) m->pipeline = [m->device newComputePipelineStateWithFunction:fn error:&err];
        [fn release];
        [lib release];
        if (!m->pipeline || !m->queue) {
            NSLog(@"Metal initialization failed: %@", err);
            mixer_close(m);
            return NULL;
        }

        MTLTextureDescriptor *d = [MTLTextureDescriptor texture2DDescriptorWithPixelFormat:MTLPixelFormatBGRA8Unorm
                width:WIDTH height:HEIGHT mipmapped:NO];
        d.storageMode = MTLStorageModeShared;
        d.usage = MTLTextureUsageShaderRead;
        m->a = [m->device newTextureWithDescriptor:d];
        m->b = [m->device newTextureWithDescriptor:d];
        m->surface = IOSurfaceCreate((CFDictionaryRef)@{
            (NSString *)kIOSurfaceWidth: @(WIDTH), (NSString *)kIOSurfaceHeight: @(HEIGHT),
            (NSString *)kIOSurfaceBytesPerElement: @4, (NSString *)kIOSurfacePixelFormat: @(0x42475241),
        });
        d.usage = MTLTextureUsageShaderWrite | MTLTextureUsageShaderRead;
        if (m->surface) m->output = [m->device newTextureWithDescriptor:d iosurface:m->surface plane:0];
        d = [MTLTextureDescriptor texture2DDescriptorWithPixelFormat:MTLPixelFormatR8Unorm
                width:mask_w height:mask_h mipmapped:NO];
        d.storageMode = MTLStorageModeShared;
        d.usage = MTLTextureUsageShaderRead;
        m->text = [m->device newTextureWithDescriptor:d];
        if (!m->output || !m->a || !m->b || !m->text) {
            mixer_close(m);
            return NULL;
        }
        [m->text replaceRegion:MTLRegionMake2D(0, 0, mask_w, mask_h) mipmapLevel:0
                      withBytes:mask bytesPerRow:mask_w];
        return m;
    }
}

int mixer_render(Mixer *m, const uint8_t *a, const uint8_t *b, float blend, int flash) {
    @autoreleasepool {
        MTLRegion all = MTLRegionMake2D(0, 0, WIDTH, HEIGHT);
        [m->a replaceRegion:all mipmapLevel:0 withBytes:a bytesPerRow:WIDTH * 4];
        if (b) [m->b replaceRegion:all mipmapLevel:0 withBytes:b bytesPerRow:WIDTH * 4];
        id<MTLCommandBuffer> job = [m->queue commandBuffer];
        id<MTLComputeCommandEncoder> pass = [job computeCommandEncoder];
        if (!pass) return -1;
        [pass setComputePipelineState:m->pipeline];
        [pass setTexture:m->a atIndex:0];
        [pass setTexture:m->b atIndex:1];
        [pass setTexture:m->text atIndex:2];
        [pass setTexture:m->output atIndex:3];
        float params[2] = { blend, flash ? 1.f : 0.f };
        [pass setBytes:params length:sizeof(params) atIndex:0];
        [pass dispatchThreads:MTLSizeMake(WIDTH, HEIGHT, 1) threadsPerThreadgroup:MTLSizeMake(16, 16, 1)];
        [pass endEncoding];
        [job commit];
        [job waitUntilCompleted];
        if (job.status == MTLCommandBufferStatusCompleted) return 0;
        NSLog(@"Metal compositor failed: %@", job.error);
        return -1;
    }
}

int mixer_read(Mixer *m, uint8_t *bgra) {
    if (IOSurfaceLock(m->surface, kIOSurfaceLockReadOnly, NULL)) return -1;
    uint8_t *src = IOSurfaceGetBaseAddress(m->surface);
    size_t stride = IOSurfaceGetBytesPerRow(m->surface);
    for (int y = 0; y < HEIGHT; ++y)
        memcpy(bgra + (size_t)y * WIDTH * 4, src + y * stride, WIDTH * 4);
    return IOSurfaceUnlock(m->surface, kIOSurfaceLockReadOnly, NULL) ? -1 : 0;
}

uintptr_t mixer_surface(Mixer *m) { return (uintptr_t)m->surface; }
void surface_retain(uintptr_t surface) { CFRetain((IOSurfaceRef)surface); }
void surface_release(uintptr_t surface) { CFRelease((IOSurfaceRef)surface); }
