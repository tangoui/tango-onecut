# 本地候选第三方组件

- FFmpeg 8.1.4 的共享库以 LGPL-2.1-or-later 配置构建。使用 FFmpeg 官方源码归档，不启用 GPL、version3、nonfree、网络和外部编解码器。源码及脚本单独附带。 [FFmpeg 源码](https://ffmpeg.org/releases/ffmpeg-8.1.4.tar.xz)
- whisper.cpp v1.8.3 为 MIT 许可，应用使用固定摘要的 arm64 CPU/Accelerate 构建。引擎与模型独立校验。 [引擎源码和许可](https://github.com/ggml-org/whisper.cpp/tree/v1.8.3)
- 独立权重是 OpenAI Whisper tiny 多语版的 GGML 转换，77,691,713 字节，SHA-256 为 be07e048e1e599ad46341c8d2a135645097a538221678b7acdd1b1919c6e1b21。OpenAI 将代码和模型权重以 MIT 许可发布。 [权重来源](https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-tiny.bin) · [原项目许可证](https://github.com/openai/whisper#license)
- Tango 依赖固定于 14e40170（见 go.mod），应用编译使用的 Go 模块及版权声明随候选构建提供。Apple VideoToolbox、AudioToolbox、Metal 和 Vision 来自 macOS，未随包分发。

本说明记录第三方权利和来源。OneCut 自身代码以 AGPL-3.0-only 发布，见仓库根目录的 LICENSE。上述第三方组件的许可证均与之兼容：FFmpeg 以 LGPL-2.1-or-later 动态链接，其余为 MIT、BSD、Apache-2.0、OFL 或公有领域。

macOS H.264 与 HEVC 导出使用 VideoToolbox，先尝试硬件编码，再允许系统提供同一编码格式的软件编码。FFmpeg 共享库和系统组件的代码许可与 H.264、HEVC、AAC 的专利许可分别适用。
