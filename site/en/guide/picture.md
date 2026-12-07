# Picture and compositing

Select a video clip on the timeline, then use the inspector on the right. The player shows the result at the current frame.

## Transforms and keyframes {#transforms-and-keyframes}

Adjust position, scale, rotation, mirroring, crop, opacity, blend mode, or corner radius. For a control with a diamond button, add a keyframe at the start, move the playhead, and change the value at the next keyframe. Position, scale, rotation, opacity, audio volume, adjustments, effect intensity, and some mask settings support keyframing. Choose linear or ease-in/ease-out interpolation.

## Masks and cutouts {#masks-and-cutouts}

- **Masks** include linear, mirror, circle, rectangle, heart, and star shapes. Feather the edge or invert the mask to keep its opposite area.
- **Person cutout** separates a person from the background locally. Review the edges and adjust mask strength and softness. Occlusion and fast movement can affect the result.
- **Chroma key** removes a selected color, such as a green-screen background. Adjust the key strength and edges after choosing a color.

## Canvas background {#canvas-background}

Fill the canvas with a solid color, a blurred copy of the source, or a local image. To fit landscape footage in a vertical project, change the aspect ratio to 9:16, apply a blurred background, and position the foreground clip.

![A rounded test clip over a blurred background in the OneCut player, with background and corner controls in the inspector](/images/onecut-effects.webp)

*Actual editor preview with source blur behind a clip with rounded corners.*

## Speed and reverse {#speed-and-reverse}

Set a constant speed from 0.1× to 10× and optionally preserve pitch. Use a speed curve to vary speed within a clip, or reverse playback. Preview edit points and audio after making changes.
