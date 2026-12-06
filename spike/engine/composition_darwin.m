//go:build darwin && cgo

#import <Foundation/Foundation.h>
#import <Metal/Metal.h>
#import <IOSurface/IOSurface.h>
#include "native.h"

enum { LAYERS = 8, PARAMS = 32 };
struct Composition {
    id<MTLDevice> device;
    id<MTLCommandQueue> queue;
    id<MTLComputePipelineState> pipeline;
    id<MTLTexture> input[LAYERS];
    id<MTLTexture> grade[LAYERS];
    id<MTLTexture> blank, output;
    id<MTLTexture> scratch, latest;
    float params[LAYERS][PARAMS];
    int width, height;
};

static NSString *source =
    @"#include <metal_stdlib>\n"
    "using namespace metal;\n"
    "struct Layer { float4 box; float4 color; float4 mode; };\n"
    "void over(thread float4 &out, texture2d<float> image, constant Layer &l, float2 xy) {\n"
    "  constexpr sampler linearSampler(coord::normalized, address::clamp_to_edge, filter::linear);\n"
    "  float2 uv = (xy - l.box.xy) / l.box.zw + 0.5;\n"
    "  if (any(uv < 0) || any(uv >= 1)) return;\n"
    "  float4 rgba = image.sample(linearSampler, uv);\n"
    "  if (l.mode.y > 0.5 && rgba.a > 0) {\n"
    "    float3 rgb = rgba.rgb / rgba.a;\n"
    "    float lum = dot(rgb, float3(0.2126,0.7152,0.0722));\n"
    "    rgb = mix(float3(lum),rgb,l.color.y) + l.color.z;\n"
    "    rgb += l.color.w * float3(0.07,0.02,-0.06);\n"
    "    rgba.rgb = clamp(rgb,0.0,1.0) * rgba.a;\n"
    "  }\n"
    "  rgba *= l.color.x;\n"
    "  if (l.mode.x > 0.5) out += rgba;\n"
    "  else out = rgba + out * (1.0 - rgba.a);\n"
    "}\n"
    "kernel void compose(texture2d<float> a [[texture(0)]], texture2d<float> b [[texture(1)]],\n"
    "  texture2d<float> c [[texture(2)]], texture2d<float> d [[texture(3)]], texture2d<float> e [[texture(4)]],\n"
    "  texture2d<float> f [[texture(5)]], texture2d<float> g [[texture(6)]], texture2d<float, access::write> dest [[texture(7)]], constant Layer *layers [[buffer(0)]],\n"
    "  constant uint &n [[buffer(1)]], uint2 p [[thread_position_in_grid]]) {\n"
    "  uint2 size = uint2(dest.get_width(),dest.get_height());\n"
    "  if (any(p >= size)) return;\n"
    "  float2 uv = (float2(p)+0.5) / float2(size);\n"
    "  float4 out = 0;\n"
    "  if(n>0) over(out,a,layers[0],uv);\n"
    "  if(n>1) over(out,b,layers[1],uv);\n"
    "  if(n>2) over(out,c,layers[2],uv);\n"
    "  if(n>3) over(out,d,layers[3],uv);\n"
    "  if(n>4) over(out,e,layers[4],uv);\n"
    "  if(n>5) over(out,f,layers[5],uv);\n"
    "  if(n>6) over(out,g,layers[6],uv);\n"
    "  dest.write(float4(out.rgb,1),p);\n"
    "}\n";

static id<MTLTexture> texture(Composition *p, int w, int h, MTLTextureUsage flags) {
    MTLTextureDescriptor *d = [MTLTextureDescriptor texture2DDescriptorWithPixelFormat:MTLPixelFormatRGBA8Unorm width:w height:h mipmapped:NO];
    d.usage = flags;
    d.storageMode = MTLStorageModeShared;
    return [p->device newTextureWithDescriptor:d];
}

void composition_close(Composition *p) {
    if (!p) return;
    for (int i=0;i<LAYERS;i++) {
        [p->input[i] release];
        [p->grade[i] release];
    }
    [p->blank release];
    [p->output release];
    [p->scratch release];
    [p->pipeline release];
    [p->queue release];
    [p->device release];
    free(p);
}

int composition_grade(Composition *p, int index, const uint8_t *pixels, int width, int height) {
    @autoreleasepool {
        if (index<0 || index>=LAYERS) return -1;
        if (!p->grade[index] || p->grade[index].width!=width || p->grade[index].height!=height) {
            [p->grade[index] release];
            p->grade[index]=texture(p,width,height,MTLTextureUsageShaderRead);
        }
        if (!p->grade[index]) return -1;
        [p->grade[index] replaceRegion:MTLRegionMake2D(0,0,width,height) mipmapLevel:0 withBytes:pixels bytesPerRow:width*4];
        return 0;
    }
}

Composition *composition_open(int width, int height, const char *shader) {
    @autoreleasepool {
        Composition *p = calloc(1,sizeof(*p));
        if (!p) return NULL;
        p->width=width;
        p->height=height;
        p->device=MTLCreateSystemDefaultDevice();
        p->queue=[p->device newCommandQueue];
        NSError *error=nil;
        id<MTLLibrary> lib=[p->device newLibraryWithSource:[NSString stringWithUTF8String:shader] options:nil error:&error];
        id<MTLFunction> fn=[lib newFunctionWithName:@"compose"];
        if (fn) p->pipeline=[p->device newComputePipelineStateWithFunction:fn error:&error];
        [fn release];
        [lib release];
        p->output=texture(p,width,height,MTLTextureUsageShaderRead|MTLTextureUsageShaderWrite);
        p->blank=texture(p,1,1,MTLTextureUsageShaderRead);
        if (!p->pipeline || !p->queue || !p->output || !p->blank) {
            NSLog(@"Yijian composition: %@",error);
            composition_close(p);
            return NULL;
        }
        return p;
    }
}

int composition_layer(Composition *p, int index, const uint8_t *pixels, int width, int height, const float *params) {
    @autoreleasepool {
        if (index<0 || index>=LAYERS) return -1;
        if (!p->input[index] || p->input[index].width!=width || p->input[index].height!=height) {
            [p->input[index] release];
            p->input[index]=texture(p,width,height,MTLTextureUsageShaderRead);
        }
        if (!p->input[index]) return -1;
        [p->input[index] replaceRegion:MTLRegionMake2D(0,0,width,height) mipmapLevel:0 withBytes:pixels bytesPerRow:width*4];
        memcpy(p->params[index],params,sizeof(p->params[index]));
        return 0;
    }
}

int composition_render_pass(Composition *p, const float *viewport, int previous,
                            const float *params, size_t param_bytes, uint8_t *rgba, double *gpu_seconds) {
    @autoreleasepool {
        int layers=(int)viewport[2];
        if (layers<0 || layers>LAYERS) return -1;
        if (!previous) p->latest=nil;
        id<MTLTexture> out=p->output;
        if (p->latest==p->output) {
            if (!p->scratch) p->scratch=texture(p,p->width,p->height,MTLTextureUsageShaderRead|MTLTextureUsageShaderWrite);
            out=p->scratch;
        }
        if (!out || (previous && !p->latest)) return -1;
        id<MTLCommandBuffer> cmd=[p->queue commandBuffer];
        id<MTLComputeCommandEncoder> enc=[cmd computeCommandEncoder];
        if (!enc) return -1;
        [enc setComputePipelineState:p->pipeline];
        for (int i=0;i<LAYERS;i++) {
            id<MTLTexture> src=(i==0 && previous) ? p->latest : (i<layers ? p->input[i] : p->blank);
            [enc setTexture:src atIndex:i];
            [enc setTexture:p->grade[i] ? p->grade[i] : p->blank atIndex:LAYERS+1+i];
        }
        [enc setTexture:out atIndex:LAYERS];
        [enc setBytes:params length:param_bytes atIndex:0];
        [enc setBytes:viewport length:sizeof(float)*4 atIndex:1];
        [enc dispatchThreads:MTLSizeMake(p->width,p->height,1) threadsPerThreadgroup:MTLSizeMake(16,16,1)];
        [enc endEncoding];
        [cmd commit];
        [cmd waitUntilCompleted];
        if (cmd.status!=MTLCommandBufferStatusCompleted) return -1;
        if (gpu_seconds) *gpu_seconds = cmd.GPUEndTime - cmd.GPUStartTime;
        p->latest=out;
        if (rgba) [out getBytes:rgba bytesPerRow:p->width*4 fromRegion:MTLRegionMake2D(0,0,p->width,p->height) mipmapLevel:0];
        return 0;
    }
}

int composition_render(Composition *p, int layers, uint8_t *rgba) {
    float viewport[]={p->width,p->height,layers,0};
    return composition_render_pass(p,viewport,0,&p->params[0][0],sizeof(p->params),rgba,NULL);
}

uintptr_t surface_from_rgba(const uint8_t *pixels, int width, int height) {
    @autoreleasepool {
        IOSurfaceRef surface = IOSurfaceCreate((CFDictionaryRef)@{
            (NSString *)kIOSurfaceWidth: @(width),
            (NSString *)kIOSurfaceHeight: @(height),
            (NSString *)kIOSurfaceBytesPerElement: @4,
            (NSString *)kIOSurfacePixelFormat: @(0x42475241),
        });
        if (!surface) return 0;
        if (IOSurfaceLock(surface, 0, NULL)) { CFRelease(surface); return 0; }
        uint8_t *base=IOSurfaceGetBaseAddress(surface);
        size_t stride=IOSurfaceGetBytesPerRow(surface);
        for (int y=0;y<height;y++) {
            const uint32_t *src=(const uint32_t *)(pixels+(size_t)y*width*4);
            uint32_t *dst=(uint32_t *)(base+(size_t)y*stride);
            for (int x=0;x<width;x++) {
                uint32_t v=src[x];
                dst[x]=(v&0xff00ff00u)|((v&0xffu)<<16)|((v>>16)&0xffu);
            }
        }
        if (IOSurfaceUnlock(surface,0,NULL)) { CFRelease(surface); return 0; }
        return (uintptr_t)surface;
    }
}
