# OneCut

简体中文 · [English](README.en.md) · [中文文档](https://tangoui.github.io/tango-onecut/) · [English docs](https://tangoui.github.io/tango-onecut/en/)

[![License AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0--only-blue)](LICENSE)
[![Platforms](https://img.shields.io/badge/platforms-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey)](#安装)

OneCut 是一个开源、免费的本地视频剪辑软件，支持 macOS、Windows 和 Linux。不需要账号，导出不带水印。字幕识别、去停顿、去口误、人像抠像、降噪这些 AI 功能都在本机运行，不上传素材，断网也能用。

界面用 [Tango](https://github.com/tangoui/tango)（Go 编写的跨平台自绘 UI 框架）实现，音视频编解码用 FFmpeg，语音识别用 whisper.cpp。

> 当前状态：本地候选版 0.1.0，安装包没有做代码签名和公证，仅供测试。

## 实机截图

![OneCut 编辑器中的素材区、人像画面和视频、音频、文字、字幕轨](site/public/images/onecut-editor.webp)

*多轨剪辑。素材、播放器和检查器位于时间线上方。*

![播放器中的圆角测试片段铺在模糊背景上，检查器显示效果设置](site/public/images/onecut-effects.webp)

*画面效果。用原片模糊填充画布，并调整前景片段的圆角。*

![OneCut 导出对话框显示彩条封面预览、MP4、30 fps 和 H.264](site/public/images/onecut-export.webp)

*导出面板。检查封面并设置成片格式、帧率和编码。*

## 功能

**草稿与时间线**
- 本地草稿：新建、打开、搜索、排序、重命名、复制、回收站，自动保存，带备份恢复。
- 多选导入视频和音频，也可以从 Finder 或资源管理器拖进来。
- 主轨磁吸、多轨道、吸附、跨轨拖动、两端裁剪；轨道可以锁定、隐藏、静音。
- 分割、删除播放头左侧或右侧、定格、复制、剪切、粘贴，以及复制和粘贴属性；全部可以撤销和重做。
- 画幅 16:9、9:16、1:1、4:3。

**画面**
- 位置、缩放、旋转、镜像、裁剪、透明度、混合模式、圆角。
- 关键帧：位置、缩放、旋转、透明度、调节、音量、特效强度、蒙版参数等都能打关键帧，支持线性和缓入缓出插值。
- 蒙版：线性、镜面、圆形、矩形、爱心、星形，可以羽化和反转。
- 抠像：本地人像抠像，以及色度抠图（绿幕）。
- 画布背景：纯色、模糊原片或本地图片。
- 常规变速（0.1×–10×，可保持音调）、曲线变速、倒放。

**调色与效果**
- 滤镜、亮度、对比度、饱和度、色温等调节。
- HSL（八个色相段）、RGB 曲线，以及导入 .cube 格式的 LUT。
- 转场、画面特效、入场和出场动画。
- 文字、花字、文字模板、贴纸。

**音频**
- 配乐、原声音量、淡入淡出、波形显示。
- 录制旁白、本地降噪、自动踩点和手动打点。

**本地 AI**
- 识别字幕，导出 SRT；导入 SRT 和 LRC 字幕。
- 智能去停顿、去口误（「嗯」「啊」「um」这类语气词和重复的话），先列出候选让你勾选，确认后才剪。
- 识别歌词，生成单独的歌词轨。

**导出**
- MP4 或 MOV（H.264，平台支持时可选 HEVC），720p 到 4K，24、25、30、50、60 fps，可调码率。
- 也可以只导出音频（WAV 或 AAC/M4A）。
- 可以设置封面：选视频里的一帧或导入图片，封面会写进 MP4，同时另存一份 JPG。

## 安装

| 平台 | 安装包 | 说明 |
|---|---|---|
| macOS 15 及以上（Intel / Apple Silicon） | `OneCut-<tag>-darwin-<amd64或arm64>.dmg` | 将 OneCut 拖入「应用程序」 |
| Windows 10/11 x64、Windows 11 ARM64 | `OneCut-<tag>-windows-<amd64或arm64>.exe` | 双击安装，在开始菜单打开 OneCut |
| Ubuntu 24.04（x64 / ARM64） | `OneCut-<tag>-linux-<amd64或arm64>.deb` | 用 `apt install ./包名.deb` 安装 |

安装和 SHA-256 校验步骤见[桌面发版说明](docs/rc/release.md)。

草稿文件的扩展名是 `.onecut`。旧版「一剪」的 `.yijian` 草稿可以直接打开，并按原扩展名原地保存。素材和草稿放在同一个目录（或它的子目录）里，整体搬到另一台机器后可以按相对路径找回素材。

## 从源码构建

需要：
- Go 1.27
- cgo 工具链
- pkg-config
- FFmpeg 8.1.4 共享库
  - macOS：Xcode 命令行工具
  - Windows：交叉构建用 MinGW-w64 和 NASM
  - Linux：libva 和 OpenH264 开发包

Tango 版本固定在 `go.mod` 里。

```sh
CGO_ENABLED=1 go vet ./...
CGO_ENABLED=1 go test ./...
CGO_ENABLED=1 go build -o build/onecut .
```

开发时可以用 `tan dev` 启动，支持热重载。如果要和本地的 Tango checkout 一起调试，可以自己建一个 `go.work`（已加入 `.gitignore`）：

```sh
go work init . /path/to/tango
```

打安装包：
- macOS 用 `scripts/rc/build-ffmpeg.sh` 和 `scripts/rc/package.sh`，见[复建与库替换](docs/rc/rebuild.md)。
- Windows 和 Linux 用 `scripts/rc/build-ffmpeg-desktop.sh`、`build-desktop.sh` 和 `package-desktop.sh`。
- GitHub Actions 六架构构建、产物校验和发版规则见[桌面发版说明](docs/rc/release.md)。

新功能要在三个平台共用同一套实现，并通过离屏回归测试，平台差异只放在媒体、显示、音频和推理后端。各阶段的离屏验收命令见 [docs/dev/offscreen-verification.md](docs/dev/offscreen-verification.md)。

### 环境变量

| 变量 | 作用 |
|---|---|
| `TANGO_RENDERER` | 渲染方式。Linux 启动器默认用 `cpu`，有 OpenGL 的桌面可以设为 `gpu` |
| `YIJIAN_AI_CACHE` | 覆盖本地 AI 缓存（抠像遮罩等）的根目录。变量名沿用旧版 |
| `ONECUT_PLAYBACK_TRACE` | 设为一个文件的绝对路径后，每次播放结束都会写入逐帧的准备、提交和截止时间（JSONL），用于排查预览卡顿。默认关闭 |

## 第三方组件与许可

- FFmpeg 8.1.4：动态链接，按 LGPL-2.1-or-later 配置构建，没有启用 GPL 和 nonfree 组件。源码和构建脚本随安装包一起提供，可以替换成自己编译的库。
- whisper.cpp v1.8.3 和 Whisper tiny 多语权重：MIT 许可。
- PP-HumanSeg 人像分割模型：Apache-2.0。
- ONNX Runtime：MIT。
- macOS 上的人像抠像用系统自带的 Vision，编码用 VideoToolbox。

H.264、HEVC、AAC 的专利许可和代码许可是分开的，分发前要按地区单独确认。完整清单见 [docs/rc/third-party.md](docs/rc/third-party.md) 和 [docs/rc/desktop.md](docs/rc/desktop.md)。

## 许可证

OneCut 以 [GNU Affero 通用公共许可证 v3.0](LICENSE)（AGPL-3.0-only）发布。安装包里附带这份许可证和第三方组件的许可证；对应源码就在本仓库。
