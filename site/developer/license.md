# 许可证与第三方组件

OneCut 按 GNU Affero 通用公共许可证第 3 版（AGPL-3.0-only）发布。安装包附有主程序及第三方组件的许可声明。[仓库 LICENSE](https://github.com/tangoui/tango-onecut/blob/main/LICENSE)

| 组件 | 许可证和用法 |
| --- | --- |
| FFmpeg 8.1.4 | LGPL-2.1-or-later 配置，动态链接，不启用 GPL 或 nonfree 组件。 |
| whisper.cpp v1.8.3 与 Whisper tiny 多语权重 | MIT，语音识别在本机执行。 |
| PP-HumanSeg | Apache-2.0，用于人像分割。 |
| ONNX Runtime | MIT，Windows 和 Linux 的 CPU 推理运行时。 |
| 内置字体 | SIL Open Font License 1.1，许可文本随字体文件提供。 |

## 更换 FFmpeg 库 {#replace-ffmpeg}

退出应用后，可以用 ABI 兼容的自建共享库替换包里的 FFmpeg。候选包随附对应源码与构建脚本。Windows 的 DLL 在应用目录，Ubuntu 的共享库在 `/usr/lib/onecut/lib`。macOS 的路径、复建命令和恢复步骤见[复建与库替换](https://github.com/tangoui/tango-onecut/blob/main/docs/rc/rebuild.md)。

H.264、HEVC 和 AAC 的专利许可按使用场景和分发地区另行适用。完整组件来源见[第三方组件清单](https://github.com/tangoui/tango-onecut/blob/main/docs/rc/third-party.md)和[字体许可](https://github.com/tangoui/tango-onecut/tree/main/internal/ui/editor/fonts)。
