# 下载与安装

OneCut 支持 macOS、Windows 和 Ubuntu。安装后可以直接打开编辑器，新建草稿无需账号。

**[前往 GitHub Releases 下载](https://github.com/tangoui/tango-onecut/releases)**

每个版本在 Releases 附带六个安装包，文件名中的 `<版本>` 是发布标签，例如 `v0.1.1`。安装包未做代码签名或 macOS 公证。如果 Releases 还没有附件，可以按[源码构建指南](/developer/build)构建。

| 系统 | 安装包 |
| --- | --- |
| macOS 15 及以上，Apple Silicon | `OneCut-<版本>-darwin-arm64.dmg` |
| macOS 15 及以上，Intel | `OneCut-<版本>-darwin-amd64.dmg` |
| Windows 11 x64 | `OneCut-<版本>-windows-amd64.exe` |
| Windows 11 ARM64 | `OneCut-<版本>-windows-arm64.exe` |
| Ubuntu 24.04 x64 | `OneCut-<版本>-linux-amd64.deb` |
| Ubuntu 24.04 ARM64 | `OneCut-<版本>-linux-arm64.deb` |

## macOS

1. 打开 DMG，把 `OneCut.app` 拖到「应用程序」。
2. 尝试打开 OneCut。如果 macOS 提示无法验证开发者，在「系统设置 → 隐私与安全性」找到本次拦截记录，选择「仍要打开」，按提示授权。仅对来源已核对的安装包执行此操作。

## Windows

1. 运行与处理器对应的安装程序。OneCut 按当前用户安装，不需要管理员权限，并在开始菜单创建快捷方式。
2. 如果 Microsoft Defender SmartScreen 显示「Windows 已保护你的电脑」，核对下载来源后，可用「更多信息 → 仍要运行」。该选项取决于设备策略。

Windows 11 N 需要 Media Feature Pack。ONNX Runtime 需要 对应架构的 Microsoft Visual C++ v14 运行库。

## Ubuntu

选择与系统架构相同的 DEB，在下载目录用 APT 安装。下面以 v0.1.1 x64 为例，其他版本和 ARM64 使用表中的对应文件名。

```sh
sudo apt install ./OneCut-v0.1.1-linux-amd64.deb
```

APT 需要能找到 Ubuntu 24.04 的依赖。安装完成后，从应用菜单打开 OneCut，或在终端运行 `onecut`。

## 检查更新 {#updates}

在首页左侧点击「检查更新」即可查看 GitHub 上最新的正式版。找到新版本后，点击「下载更新」，OneCut 会按当前系统和处理器下载对应安装包，并核对文件大小及 SHA-256。保存草稿后点击「打开安装包」。macOS 在磁盘映像中替换应用，Windows 运行安装程序覆盖旧版（会提示先关闭正在运行的 OneCut），Ubuntu 使用软件安装器或 APT 安装 DEB。首次从早期候选版升级时，请从 GitHub Releases 手动安装带有此入口的版本。

## 卸载 {#uninstall}

macOS 可以移除 `OneCut.app`，Windows 在「设置 → 应用 → 已安装的应用」中卸载，Ubuntu 使用 `sudo apt remove onecut`。草稿和素材保存在你选的工作目录，搬迁方法见[常见问题](/faq)。
