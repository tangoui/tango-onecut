# OneCut Windows 与 Linux 本地候选包

Windows 11 x64 上将 `OneCut-Windows-x64.zip` 解压到独立目录，运行 `onecut.exe`。Windows N 版需要 Media Feature Pack。ONNX Runtime 使用 Microsoft Visual C++ v14 x64 运行库。卸载时删除解压目录即可。

Ubuntu 24.04 可按架构安装 `onecut_0.1.0_arm64.deb` 或 `onecut_0.1.0_amd64.deb`，例如运行 `sudo apt install ./onecut_0.1.0_amd64.deb`，再从应用菜单打开 OneCut。APT 需要能找到同版系统依赖。启动器默认使用 CPU 渲染，支持 OpenGL 的桌面可用 `TANGO_RENDERER=gpu onecut` 启动。卸载命令为 `sudo apt remove onecut`。

草稿及素材存放在用户选择的目录。新草稿使用 `.onecut`，已有 `.yijian` 草稿可直接打开并原地保存。把同目录或子目录中的原始素材和草稿一起移动到另一台机器，即可通过相对路径找到素材。工作目录之外的素材保持绝对路径，可以在编辑器中重定位。草稿当前版本损坏时，打开原文件会尝试加载同目录的 `.bak` 前一版本。

最近草稿记录在 Windows 的 `%LOCALAPPDATA%\com.onecut.desktop`，在 Linux 默认位于 `~/.local/share/com.onecut.desktop`。首次启动时会复制已有的旧版记录，保留源文件。

FFmpeg 是动态链接的 8.1.4 LGPL 2.1 或更新版本构建。Windows 的五个 DLL 在应用目录，Linux 的五个共享库在 `/usr/lib/onecut/lib`。停用应用后可用对应 ABI 的自建共享库替换，恢复时从原包还原。包的相邻位置提供 FFmpeg 对应源码与构建脚本。Linux 通过系统提供的 `libopenh264-7` 回退，许可证以系统包为准。

Whisper.cpp 及 tiny 多语权重使用 MIT 许可。PP-HumanSeg 使用 Apache-2.0 许可。CPU ONNX Runtime 及 Go 包使用 MIT 许可，附带上游第三方声明。malgo 依其 LICENSE 提供。FFmpeg、OpenH264 和系统组件的代码许可与 H.264、HEVC、AAC 专利许可分别适用。本候选包需要独立确认具体分发地和使用场景的专利许可。

Windows 先尝试 Media Foundation 硬件编码，再尝试同一编码格式的系统软件编码。HEVC 取决于系统已注册的硬件或软件编码器，软件编码可能需要安装系统 HEVC 扩展。Linux 先尝试 VA-API，H.264 可回退到系统 OpenH264。HEVC 编码器打开失败时，导出面板显示系统或驱动状态并禁用 HEVC。
