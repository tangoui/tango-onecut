# 架构概览

## 编辑和原生界面 {#editing-ui}

OneCut 使用 Go 和 Tango。`internal/core/edit` 管理草稿数据、片段、轨道与历史记录，`internal/core/engine` 负责媒体解码、合成和编码。`internal/ui/editor` 负责编辑器控制器、Tango 自绘界面以及预览、导出与本地工具的流程，`internal/ui/desktop` 提供原生文件对话框。`main.go` 装配应用窗口、对话框和快捷键。同一套编辑逻辑供三个桌面系统使用。

## 媒体和平台后端 {#media-backends}

FFmpeg 8.1.4 以共享库提供解码等媒体能力。编码能力由平台和当前驱动决定。macOS 使用 VideoToolbox，Windows 使用 Media Foundation，Linux 使用 VA-API，H.264 在 Linux 可回退到系统 OpenH264。预览可使用代理，导出从原片解码。

显示、音频设备和推理通过各自的平台后端接入。应用使用本地 whisper.cpp 引擎进行语音识别，macOS 的人像抠像使用 Vision，桌面候选包在 Windows 和 Linux 使用 PP-HumanSeg 与 CPU ONNX Runtime。

## 验收入口 {#verification}

使用[离屏验收](/developer/offscreen)覆盖 UI 事件和输出回归，并在平台适用时检查实际窗口呈现与音频设备。
