# Download and install

OneCut runs on macOS, Windows, and Ubuntu. You can create your first draft as soon as you open the editor. No account is required.

**[Download from GitHub Releases](https://github.com/tangoui/tango-onecut/releases)**

These are the filenames for the `0.1.0` local release candidate. The packages are for testing and have no code signing or macOS notarization. If Releases has no attachments yet, see [Build from source](/en/developer/build).

| System | Installer |
| --- | --- |
| macOS 26.0 or later, Apple Silicon | `OneCut-macOS-arm64-local-RC.dmg` |
| Windows 11 x64 | `OneCut-Windows-x64.zip` |
| Ubuntu 24.04 x64 | `onecut_0.1.0_amd64.deb` |
| Ubuntu 24.04 ARM64 | `onecut_0.1.0_arm64.deb` |

## macOS

1. Open the DMG and drag `OneCut.app` into Applications.
2. Try launching OneCut. If macOS blocks it because it cannot verify the developer, check your download source, then select **Open Anyway** under **System Settings → Privacy & Security** and follow the prompt.

## Windows

1. Extract the entire ZIP to a folder of its own and run `onecut.exe`. Keep the accompanying DLLs and resources with it.
2. If Microsoft Defender SmartScreen displays **Windows protected your PC**, verify your download source, then choose **More info → Run anyway** if your device policy offers it.

Windows 11 N requires the Media Feature Pack. ONNX Runtime requires the Microsoft Visual C++ v14 x64 runtime.

## Ubuntu

Install the DEB for your architecture from the download directory. This example uses x64. For ARM64, use the matching filename from the table.

```sh
sudo apt install ./onecut_0.1.0_amd64.deb
```

APT needs access to the Ubuntu 24.04 dependencies. Launch OneCut from the application menu or run `onecut` from a terminal.

## Check for updates {#updates}

Choose **Check for updates** on the home sidebar to look for the latest stable GitHub release. Select **Download update** to fetch the installer for your operating system and processor. OneCut verifies its size and SHA-256 digest. Save your draft, then select **Open installer**. On macOS, replace the app from the disk image. On Windows, close the old version and extract the ZIP. On Ubuntu, install the DEB with the package installer or APT. For the first upgrade from an older candidate, install a build containing this feature from GitHub Releases.

## Uninstall {#uninstall}

Remove `OneCut.app` on macOS, delete the extracted folder on Windows, or run `sudo apt remove onecut` on Ubuntu. Drafts and media live in the working folder you chose. See the [FAQ](/en/faq#move-media) for moving them.
