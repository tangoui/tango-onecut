//go:build windows && cgo

#define COBJMACROS
#include <windows.h>
#include <d3d11.h>
#include <d3dcompiler.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "video_windows.h"

#define LAYERS 8
#define VIDEO_CONSTANT_BYTES (16 + LAYERS * 30 * 16)

typedef struct {
    ID3D11Texture2D *texture;
    ID3D11ShaderResourceView *view;
    unsigned w, h, channels;
} VideoLayer;

typedef struct {
    ID3D11Texture2D *texture;
    ID3D11ShaderResourceView *view;
    ID3D11RenderTargetView *target;
    unsigned w, h;
} VideoScratch;

struct WindowVideo {
    ID3D11Device *device;
    ID3D11DeviceContext *context;
    ID3D11VertexShader *vertex;
    ID3D11PixelShader *pixel;
    ID3D11Buffer *params;
    ID3D11SamplerState *sampler;
    ID3D11Query *time_disjoint, *time_begin, *time_end;
    VideoLayer layers[3 * LAYERS];
    VideoScratch scratch[2];
    VideoScratch prepared[LAYERS];
    unsigned scratch_w, scratch_h;
};

static void layer_close(VideoLayer *layer) {
    if (layer->view) ID3D11ShaderResourceView_Release(layer->view);
    if (layer->texture) ID3D11Texture2D_Release(layer->texture);
    memset(layer, 0, sizeof(*layer));
}

static void scratch_close(VideoScratch *s) {
    if (s->target) ID3D11RenderTargetView_Release(s->target);
    if (s->view) ID3D11ShaderResourceView_Release(s->view);
    if (s->texture) ID3D11Texture2D_Release(s->texture);
    memset(s, 0, sizeof(*s));
}

void window_video_close(WindowVideo *v) {
    if (!v) return;
    for (int i = 0; i < 2; i++) scratch_close(&v->scratch[i]);
    for (int i = 0; i < LAYERS; i++) scratch_close(&v->prepared[i]);
    for (unsigned i = 0; i < 3 * LAYERS; ++i) layer_close(&v->layers[i]);
    if (v->sampler) ID3D11SamplerState_Release(v->sampler);
    if (v->params) ID3D11Buffer_Release(v->params);
    if (v->time_disjoint) ID3D11Query_Release(v->time_disjoint);
    if (v->time_begin) ID3D11Query_Release(v->time_begin);
    if (v->time_end) ID3D11Query_Release(v->time_end);
    if (v->pixel) ID3D11PixelShader_Release(v->pixel);
    if (v->vertex) ID3D11VertexShader_Release(v->vertex);
    free(v);
}

static HRESULT video_compile(pD3DCompile compile, const char *src, const char *target,
                             ID3DBlob **out, char *error, int size) {
    ID3DBlob *log = NULL;
    HRESULT result = compile(src, strlen(src), "yijian-video", NULL, NULL, "main", target,
                             D3DCOMPILE_OPTIMIZATION_LEVEL3, 0, out, &log);
    if (log) {
        if (FAILED(result)) {
            snprintf(error, size, "%.*s", (int)ID3D10Blob_GetBufferSize(log),
                     (const char *)ID3D10Blob_GetBufferPointer(log));
        }
        ID3D10Blob_Release(log);
    }
    return result;
}

WindowVideo *window_video_open(uintptr_t device, uintptr_t context, const char *vertex,
                              const char *pixel, char *error, int error_size) {
    WindowVideo *v = calloc(1, sizeof(*v));
    if (!v) return NULL;
    v->device = (ID3D11Device *)device;
    v->context = (ID3D11DeviceContext *)context;
    HMODULE compiler = LoadLibraryExW(L"d3dcompiler_47.dll", NULL, LOAD_LIBRARY_SEARCH_SYSTEM32);
    pD3DCompile compile = compiler ? (pD3DCompile)GetProcAddress(compiler, "D3DCompile") : NULL;
    HRESULT hr = E_FAIL;
    ID3DBlob *vs = NULL, *ps = NULL;
    if (!compile) {
        snprintf(error, error_size, "d3dcompiler_47.dll unavailable");
        goto done;
    }
    hr = video_compile(compile, vertex, "vs_4_0", &vs, error, error_size);
    if (FAILED(hr)) goto done;
    hr = video_compile(compile, pixel, "ps_4_0", &ps, error, error_size);
    if (FAILED(hr)) goto done;
    hr = ID3D11Device_CreateVertexShader(v->device, ID3D10Blob_GetBufferPointer(vs),
                                        ID3D10Blob_GetBufferSize(vs), NULL, &v->vertex);
    if (FAILED(hr)) goto done;
    hr = ID3D11Device_CreatePixelShader(v->device, ID3D10Blob_GetBufferPointer(ps),
                                       ID3D10Blob_GetBufferSize(ps), NULL, &v->pixel);
    if (FAILED(hr)) goto done;
    D3D11_BUFFER_DESC constants = {0};
    constants.ByteWidth = VIDEO_CONSTANT_BYTES;
    constants.Usage = D3D11_USAGE_DEFAULT;
    constants.BindFlags = D3D11_BIND_CONSTANT_BUFFER;
    hr = ID3D11Device_CreateBuffer(v->device, &constants, NULL, &v->params);
    if (FAILED(hr)) goto done;
    D3D11_SAMPLER_DESC sampler = {0};
    sampler.Filter = D3D11_FILTER_MIN_MAG_LINEAR_MIP_POINT;
    sampler.AddressU = sampler.AddressV = sampler.AddressW = D3D11_TEXTURE_ADDRESS_CLAMP;
    sampler.ComparisonFunc = D3D11_COMPARISON_NEVER;
    sampler.MaxLOD = D3D11_FLOAT32_MAX;
    hr = ID3D11Device_CreateSamplerState(v->device, &sampler, &v->sampler);
done:
    if (vs) ID3D10Blob_Release(vs);
    if (ps) ID3D10Blob_Release(ps);
    if (compiler) FreeLibrary(compiler);
    if (FAILED(hr)) {
        if (error[0] == 0) snprintf(error, error_size, "HRESULT 0x%08lx", (unsigned long)hr);
        window_video_close(v);
        return NULL;
    }
    return v;
}

long window_video_upload(WindowVideo *v, unsigned index, unsigned w, unsigned h,
                         const void *pixels, unsigned pitch, unsigned channels) {
    VideoLayer *layer = &v->layers[index];
    if (layer->w != w || layer->h != h || layer->channels != channels) {
        layer_close(layer);
        D3D11_TEXTURE2D_DESC desc = {0};
        desc.Width = w;
        desc.Height = h;
        desc.MipLevels = 1;
        desc.ArraySize = 1;
        desc.Format = channels == 1 ? DXGI_FORMAT_R8_UNORM :
            channels == 2 ? DXGI_FORMAT_R8G8_UNORM : DXGI_FORMAT_R8G8B8A8_UNORM;
        desc.SampleDesc.Count = 1;
        desc.Usage = D3D11_USAGE_DEFAULT;
        desc.BindFlags = D3D11_BIND_SHADER_RESOURCE;
        HRESULT hr = ID3D11Device_CreateTexture2D(v->device, &desc, NULL, &layer->texture);
        if (FAILED(hr)) return hr;
        hr = ID3D11Device_CreateShaderResourceView(v->device, (ID3D11Resource *)layer->texture,
                                                  NULL, &layer->view);
        if (FAILED(hr)) {
            layer_close(layer);
            return hr;
        }
        layer->w = w;
        layer->h = h;
        layer->channels = channels;
    }
    ID3D11DeviceContext_UpdateSubresource(v->context, (ID3D11Resource *)layer->texture, 0,
                                          NULL, pixels, pitch, 0);
    return S_OK;
}

static HRESULT scratch_resize(WindowVideo *v, VideoScratch *s, unsigned w, unsigned h) {
    if (s->w == w && s->h == h) return S_OK;
    scratch_close(s);
    D3D11_TEXTURE2D_DESC desc = {0};
    desc.Width=w;
    desc.Height=h;
    desc.MipLevels=desc.ArraySize=desc.SampleDesc.Count=1;
    desc.Format=DXGI_FORMAT_R8G8B8A8_UNORM;
    desc.Usage=D3D11_USAGE_DEFAULT;
    desc.BindFlags=D3D11_BIND_SHADER_RESOURCE|D3D11_BIND_RENDER_TARGET;
    HRESULT hr=ID3D11Device_CreateTexture2D(v->device,&desc,NULL,&s->texture);
    if (SUCCEEDED(hr)) hr=ID3D11Device_CreateShaderResourceView(v->device,(ID3D11Resource *)s->texture,NULL,&s->view);
    if (SUCCEEDED(hr)) hr=ID3D11Device_CreateRenderTargetView(v->device,(ID3D11Resource *)s->texture,NULL,&s->target);
    if (FAILED(hr)) {
        scratch_close(s);
        return hr;
    }
    s->w=w;
    s->h=h;
    return S_OK;
}

long window_video_scratch(WindowVideo *v, unsigned w, unsigned h) {
    HRESULT hr = scratch_resize(v, &v->scratch[0], w, h);
    if (SUCCEEDED(hr)) hr = scratch_resize(v, &v->scratch[1], w, h);
    return hr;
}

uintptr_t window_video_prepared_target(WindowVideo *v, unsigned slot, unsigned w, unsigned h) {
    VideoScratch *s = &v->prepared[slot];
    if (FAILED(scratch_resize(v, s, w, h))) return 0;
    return (uintptr_t)s->target;
}

static int timing_start(WindowVideo *v) {
    D3D11_QUERY_DESC desc = {D3D11_QUERY_TIMESTAMP_DISJOINT, 0};
    if (!v->time_disjoint &&
        FAILED(ID3D11Device_CreateQuery(v->device, &desc, &v->time_disjoint))) return 0;
    desc.Query = D3D11_QUERY_TIMESTAMP;
    if (!v->time_begin &&
        FAILED(ID3D11Device_CreateQuery(v->device, &desc, &v->time_begin))) return 0;
    if (!v->time_end &&
        FAILED(ID3D11Device_CreateQuery(v->device, &desc, &v->time_end))) return 0;
    ID3D11DeviceContext_Begin(v->context, (ID3D11Asynchronous *)v->time_disjoint);
    ID3D11DeviceContext_End(v->context, (ID3D11Asynchronous *)v->time_begin);
    return 1;
}

static double timing_end(WindowVideo *v) {
    ID3D11DeviceContext *ctx = v->context;
    ID3D11DeviceContext_End(ctx, (ID3D11Asynchronous *)v->time_end);
    ID3D11DeviceContext_End(ctx, (ID3D11Asynchronous *)v->time_disjoint);
    D3D11_QUERY_DATA_TIMESTAMP_DISJOINT clock;
    ULONGLONG deadline = GetTickCount64() + 2000;
    HRESULT hr;
    do {
        hr = ID3D11DeviceContext_GetData(ctx, (ID3D11Asynchronous *)v->time_disjoint, &clock, sizeof(clock), 0);
        if (hr == S_FALSE) SwitchToThread();
    } while (hr == S_FALSE && GetTickCount64() < deadline);
    UINT64 first, last;
    if (hr != S_OK || clock.Disjoint || !clock.Frequency ||
        ID3D11DeviceContext_GetData(ctx, (ID3D11Asynchronous *)v->time_begin, &first, sizeof(first), 0) != S_OK ||
        ID3D11DeviceContext_GetData(ctx, (ID3D11Asynchronous *)v->time_end, &last, sizeof(last), 0) != S_OK ||
        last < first) return -1;
    return (double)(last - first) / clock.Frequency;
}

double window_video_draw(WindowVideo *v, uintptr_t rtv, unsigned w, unsigned h, const float *uniforms,
                         int input, int output, int prep_slot, unsigned prepared, int profile) {
    ID3D11DeviceContext *ctx = v->context;
    ID3D11RenderTargetView *target = output<0 ? (ID3D11RenderTargetView *)rtv : v->scratch[output].target;
    ID3D11ShaderResourceView *views[2 * LAYERS] = {0};
    unsigned count = (unsigned)uniforms[2];
    if (prep_slot >= 0) {
        views[0] = v->layers[prep_slot].view;
        if (v->layers[prep_slot].channels == 1) views[LAYERS] = v->layers[prep_slot + LAYERS].view;
    } else {
        for (unsigned i = 0; i < count; ++i) {
            views[i] = (prepared & (1u << i)) ? v->prepared[i].view : v->layers[i].view;
            views[i + LAYERS] = v->layers[i + 2 * LAYERS].view;
        }
    }
    if (input>=0) {
        views[0]=v->scratch[input].view;
        views[LAYERS]=NULL;
    }
    D3D11_VIEWPORT viewport = {0, 0, (float)w, (float)h, 0, 1};
    ID3D11DeviceContext_UpdateSubresource(ctx, (ID3D11Resource *)v->params, 0, NULL, uniforms, 0, 0);
    ID3D11DeviceContext_OMSetRenderTargets(ctx, 1, &target, NULL);
    ID3D11DeviceContext_RSSetViewports(ctx, 1, &viewport);
    ID3D11DeviceContext_IASetPrimitiveTopology(ctx, D3D11_PRIMITIVE_TOPOLOGY_TRIANGLELIST);
    ID3D11DeviceContext_VSSetShader(ctx, v->vertex, NULL, 0);
    ID3D11DeviceContext_PSSetShader(ctx, v->pixel, NULL, 0);
    ID3D11DeviceContext_PSSetShaderResources(ctx, 0, 2 * LAYERS, views);
    ID3D11DeviceContext_PSSetSamplers(ctx, 0, 1, &v->sampler);
    ID3D11DeviceContext_PSSetConstantBuffers(ctx, 0, 1, &v->params);
    int timed = profile && timing_start(v);
    ID3D11DeviceContext_Draw(ctx, 3, 0);
    double gpu = timed ? timing_end(v) : -1;
    memset(views, 0, sizeof(views));
    ID3D11DeviceContext_PSSetShaderResources(ctx, 0, 2 * LAYERS, views);
    return gpu;
}
