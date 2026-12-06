# 一剪 Windows 与 Linux 本地候选包

Windows 11 x64 上将 ZIP 解压到独立目录，运行 `yijian.exe`。Windows N 版需要 Media Feature Pack。ONNX Runtime 使用 Microsoft Visual C++ v14 x64 运行库。卸载时删除解压目录即可。

Ubuntu 24.04 可按架构安装 `yijian_0.1.0_arm64.deb` 或 `yijian_0.1.0_amd64.deb`，例如运行 `sudo apt install ./yijian_0.1.0_amd64.deb`，再从应用菜单打开一剪。APT 需要能找到同版系统依赖。启动器默认使用 CPU 渲染，支持 OpenGL 的桌面可用 `TANGO_RENDERER=gpu yijian` 启动。卸载命令为 `sudo apt remove yijian`。

草稿及素材存放在用户选择的目录。把同目录或子目录中的原始素材和草稿一起移动到另一台机器，即可通过相对路径找到素材。工作目录之外的素材保持绝对路径，可以在编辑器中重定位。草稿当前版本损坏时，打开原文件会尝试加载同目录的 `.bak` 前一版本。人像遮罩是本地缓存，迁移后可重新生成。Windows 的配置使用用户配置目录中的 `local.yijian.dev`，Linux 默认使用 `~/.config/local.yijian.dev`。

FFmpeg 是动态链接的 8.1.4 LGPL 2.1 或更新版本构建。Windows 的五个 DLL 在应用目录，Linux 的五个共享库在 `/usr/lib/yijian/lib`。停用应用后可用对应 ABI 的自建共享库替换，恢复时从原包还原。包的相邻位置提供 FFmpeg 对应源码与构建脚本。Linux 通过系统提供的 `libopenh264-7` 回退，许可证以系统包为准。

Whisper.cpp 及 tiny 多语权重使用 MIT 许可。PP-HumanSeg 使用 Apache-2.0 许可。CPU ONNX Runtime 及 Go 包使用 MIT 许可，附带上游第三方声明。malgo 依其 LICENSE 提供。FFmpeg、OpenH264 和系统组件的代码许可与 H.264/AAC 专利许可分别适用。Windows 优先用系统 Media Foundation 硬件编码，其后尝试系统软件编码。Linux 优先用 VA-API，其后用系统 OpenH264。本候选包需要独立确认具体分发地和使用场景的专利许可。
