# Download and install

OneCut runs on macOS, Windows, and Ubuntu. You can create your first draft as soon as you open the editor. No account is required.

**[Download from GitHub Releases](https://github.com/tangoui/tango-onecut/releases)**

Each release ships six installers on Releases. `<version>` in a filename is the release tag, such as `v0.1.1`. The installers have no code signing or macOS notarization. If Releases has no attachments yet, see [Build from source](/en/developer/build).

| System | Installer |
| --- | --- |
| macOS 15 or later, Apple Silicon | `OneCut-<version>-darwin-arm64.dmg` |
| macOS 15 or later, Intel | `OneCut-<version>-darwin-amd64.dmg` |
| Windows 11 x64 | `OneCut-<version>-windows-amd64.exe` |
| Windows 11 ARM64 | `OneCut-<version>-windows-arm64.exe` |
| Ubuntu 24.04 x64 | `OneCut-<version>-linux-amd64.deb` |
| Ubuntu 24.04 ARM64 | `OneCut-<version>-linux-arm64.deb` |

## macOS

1. Open the DMG and drag `OneCut.app` into Applications.
2. Try launching OneCut. If macOS blocks it because it cannot verify the developer, check your download source, then select **Open Anyway** under **System Settings → Privacy & Security** and follow the prompt.

## Windows

1. Run the installer for your processor. OneCut installs for the current user without administrator rights and adds a Start menu shortcut.
2. If Microsoft Defender SmartScreen displays **Windows protected your PC**, verify your download source, then choose **More info → Run anyway** if your device policy offers it.

Windows 11 N requires the Media Feature Pack. ONNX Runtime requires the Microsoft Visual C++ v14 runtime for your architecture.

## Ubuntu

Install the DEB for your architecture from the download directory. This example uses v0.1.1 on x64. For other versions or ARM64, use the matching filename from the table.

```sh
sudo apt install ./OneCut-v0.1.1-linux-amd64.deb
```

APT needs access to the Ubuntu 24.04 dependencies. Launch OneCut from the application menu or run `onecut` from a terminal.

## Check for updates {#updates}

Choose **Check for updates** on the home sidebar to look for the latest stable GitHub release. Select **Download update** to fetch the installer for your operating system and processor. OneCut verifies its size and SHA-256 digest. Save your draft, then select **Open installer**. On macOS, replace the app from the disk image. On Windows, run the installer over the old version; it asks you to close OneCut first. On Ubuntu, install the DEB with the package installer or APT. For the first upgrade from an older candidate, install a build containing this feature from GitHub Releases.

## Uninstall {#uninstall}

Remove `OneCut.app` on macOS, uninstall it from **Settings → Apps → Installed apps** on Windows, or run `sudo apt remove onecut` on Ubuntu. Drafts and media live in the working folder you chose. See the [FAQ](/en/faq#move-media) for moving them.
