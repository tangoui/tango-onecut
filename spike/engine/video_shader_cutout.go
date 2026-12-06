//go:build cgo && (darwin || windows || (linux && !android))

package engine

const cutoutShader = `
V2 maskVertex(int i, int base CUTOUT_ARGUMENT) {
    V4 pair = params[base + 13 + i / 2];
    return i % 2 == 0 ? pair.xy : pair.zw;
}

float maskAlpha(V2 pixel, int base CUTOUT_ARGUMENT) {
    V4 shape = params[base + 9];
    V4 rotation = params[base + 10];
    V4 spill = params[base + 12];
    float kind = abs(spill.x);
    if (kind == 0.0) return 255.0;
    V2 dx = pixel - shape.xy;
    V2 p = V2(dot(dx, rotation.xy), dot(dx, V2(-rotation.y, rotation.x)));
    float distance = -p.y;
    if (kind == 2.0) {
        distance = abs(p.y) - shape.w;
    } else if (kind == 3.0) {
        distance = (length(p / shape.zw) - 1.0) * min(shape.z, shape.w);
    } else if (kind == 4.0) {
        V2 q = abs(p) - shape.zw + rotation.w;
        distance = length(max(q, V2(0, 0))) + min(0.0, max(q.x, q.y)) - rotation.w;
    } else if (kind == 5.0) {
        int count = int(spill.y);
        V2 a = maskVertex(count - 1, base CUTOUT_FORWARD);
        float best = 1e20;
        bool inside = false;
        LOOP for (int i = 0; i < count; i++) {
            V2 b = maskVertex(i, base CUTOUT_FORWARD);
            V2 d = b - a;
            V2 q = p - a;
            V2 e = q - d * clamp(dot(q, d) / dot(d, d), 0.0, 1.0);
            best = min(best, dot(e, e));
            if ((a.y > p.y) != (b.y > p.y) && p.x < a.x + d.x * q.y / d.y) inside = !inside;
            a = b;
        }
        distance = (inside ? -1.0 : 1.0) * sqrt(best);
    }
    float f = clamp(0.5 - distance / rotation.z, 0.0, 1.0);
    float alpha = floor(255.0 * f * f * (3.0 - 2.0 * f) + 0.5);
    return spill.x < 0.0 ? 255.0 - alpha : alpha;
}

V4 sourcePixel(TEX layer NV12_ARGUMENT, V2 p, V2 size, float mode) {
#ifdef VIDEO_NV12
    if (mode > 0.0) {
        float y = SAMPLE(layer, (p + 0.5) / size).r * 255.0;
        V2 uv = SAMPLE(chromaTex, (floor(p / 2.0) * 2.0 + 1.0) / size).rg * 255.0 - 128.0;
        if (mode == 1.0) {
            y = (y - 16.0) * (255.0 / 219.0);
            uv *= 255.0 / 224.0;
        }
        V3 rgb = y + V3(1.5748 * uv.y, -0.187324 * uv.x - 0.468124 * uv.y, 1.8556 * uv.x);
        return V4(clamp(floor(rgb + 0.5), 0.0, 255.0) / 255.0, 1.0);
    }
#endif
    return SAMPLE(layer, (p + 0.5) / size);
}

V4 cutoutPixel(TEX layer NV12_ARGUMENT, V2 index, V2 size, int base CUTOUT_ARGUMENT) {
    V2 p = clamp(index, V2(0, 0), size - 1.0);
    V4 bounds = params[base + 8];
    V4 format = params[base + 29];
    float mode = format.z;
    if (format.w == 0.0) return sourcePixel(layer NV12_FORWARD, p, size, mode);
    if (p.x < bounds.x || p.y < bounds.y || p.x >= bounds.z || p.y >= bounds.w) return V4(0, 0, 0, 0);
    float alpha = maskAlpha(p + 0.5, base CUTOUT_FORWARD);
    if (alpha == 0.0) return V4(0, 0, 0, 0);
    V4 key = params[base + 11];
    V4 rgba = sourcePixel(layer NV12_FORWARD, p, size, mode);
    if (alpha == 255.0 && key.w == 0.0) return rgba;
    rgba = floor(rgba * 255.0 + 0.5);
    if (key.w > 0.0) {
        V3 rgb = rgba.rgb;
        V2 chroma = floor(V2(dot(rgb, V3(-43, -85, 128)), dot(rgb, V3(128, -107, -21))) / 256.0) - key.xy;
        float distance = dot(chroma, chroma);
        if (distance <= key.z) return V4(0, 0, 0, 0);
        if (distance < key.w) {
            float n = floor((distance - key.z) * 255.0 / (key.w - key.z));
            float keyed = floor(n * n * (765.0 - 2.0 * n) / 65025.0);
            alpha = floor((alpha * keyed + 127.0) / 255.0);
        }
        V4 spill = params[base + 12];
        if (spill.z == 0.0) rgba.r -= floor(max(0.0, rgb.r - max(rgb.g, rgb.b)) * spill.w / 100.0);
        if (spill.z == 1.0) rgba.g -= floor(max(0.0, rgb.g - max(rgb.r, rgb.b)) * spill.w / 100.0);
        if (spill.z == 2.0) rgba.b -= floor(max(0.0, rgb.b - max(rgb.r, rgb.g)) * spill.w / 100.0);
    }
    return floor((rgba * alpha + 127.0) / 255.0) / 255.0;
}

V4 layerSample(TEX layer NV12_ARGUMENT, V2 uv, int base CUTOUT_ARGUMENT) {
#ifdef VIDEO_PREPASS
    return SAMPLE(layer, uv);
#else
    V2 size = params[base + 29].xy;
    if (size.x == 0.0) return SAMPLE(layer, uv);
    // Apply byte quantization to each source texel before linear sampling.
    V2 p = clamp(uv * size - 0.5, V2(0, 0), size - 1.0);
    V2 nearest = floor(p + 0.5);
    if (abs(p.x - nearest.x) < 0.0002 && abs(p.y - nearest.y) < 0.0002)
        return cutoutPixel(layer NV12_FORWARD, nearest, size, base CUTOUT_FORWARD);
    V2 start = floor(p);
    V2 f = p - start;
    V4 a = cutoutPixel(layer NV12_FORWARD, start, size, base CUTOUT_FORWARD);
    V4 b = cutoutPixel(layer NV12_FORWARD, start + V2(1, 0), size, base CUTOUT_FORWARD);
    V4 c = cutoutPixel(layer NV12_FORWARD, start + V2(0, 1), size, base CUTOUT_FORWARD);
    V4 d = cutoutPixel(layer NV12_FORWARD, start + V2(1, 1), size, base CUTOUT_FORWARD);
    return MIX(MIX(a, b, f.x), MIX(c, d, f.x), f.y);
#endif
}
`
