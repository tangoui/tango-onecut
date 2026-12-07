# Desktop releases

The [Build and release OneCut workflow](../../.github/workflows/release.yml) produces these packages.

| Target | GitHub runner | Release asset |
| --- | --- | --- |
| macOS Intel | `macos-15-intel` | `OneCut-<tag>-darwin-amd64.dmg` |
| macOS Apple silicon | `macos-15` | `OneCut-<tag>-darwin-arm64.dmg` |
| Windows x64 | `ubuntu-24.04`, LLVM-MinGW and NSIS | `OneCut-<tag>-windows-amd64.exe` |
| Windows ARM64 | `ubuntu-24.04`, LLVM-MinGW and NSIS | `OneCut-<tag>-windows-arm64.exe` |
| Linux x64 | `ubuntu-24.04` | `OneCut-<tag>-linux-amd64.deb` |
| Linux ARM64 | `ubuntu-24.04-arm` | `OneCut-<tag>-linux-arm64.deb` |

Run the workflow manually from a branch to download six Actions artifacts. Manual builds use a version such as `v0.0.0-ci.1234.1`. A pushed tag such as `v0.1.1` or `v0.1.1-rc.1` starts a release build. Tags use the SemVer core and optional prerelease suffix. Once all six packages pass, the release job checks their manifests, uploads the assets to a draft, and compares the filenames and SHA-256 digests returned by the GitHub API. The job then publishes the draft. Stable releases become Latest and prereleases stay separate.

Download the package for your OS and CPU. Verify it against the matching entry in the Release attachment `SHA256SUMS` using `sha256sum`, `shasum -a 256` or PowerShell `Get-FileHash -Algorithm SHA256`. The in-app update client uses the GitHub Release asset digest.

- macOS 15 or later. Open the DMG and move OneCut into Applications. Builds use an ad-hoc code signature. Gatekeeper may require approval in System Settings → Privacy & Security.
- Windows 10/11 x64 or Windows 11 ARM64. Close OneCut and run the installer. It installs for the current user to `%LOCALAPPDATA%\Programs\OneCut`, adds a Start menu entry and offers a desktop shortcut. Uninstall from Windows Settings or run `Uninstall.exe` in that directory. Use `/S` for silent installation or removal. Install the current Microsoft Visual C++ v14 Redistributable for the package architecture. Windows N editions also need the Media Feature Pack. [Microsoft redistributable downloads](https://learn.microsoft.com/en-us/cpp/windows/latest-supported-vc-redist)
- Ubuntu 24.04 or a compatible Debian-family environment with the dependencies in the DEB control file. Install with `sudo apt install ./OneCut-v0.1.1-linux-arm64.deb`, substituting the filename you downloaded. VA-API encoding availability depends on the GPU and driver. H.264 can use the system OpenH264 library.

## Building locally

Use Go 1.27.2, Python 3.11 or later, a C/C++ toolchain, CMake, Make, pkg-config and curl. On macOS use Xcode CLI tools and install NASM for Intel builds. On Ubuntu 24.04 install `libgtk-3-dev libva-dev libopenh264-dev nasm` for Linux targets or `nasm imagemagick nsis` for Windows targets. The Windows cross build also works from macOS with NASM, `makensis` and the macOS LLVM-MinGW archive in the dependency lock. NSIS uses an x86 setup executable for both Windows installers. The app and all of its bundled native libraries match the architecture in the filename.

```sh
bash scripts/release/build.sh darwin-arm64 v0.1.1-rc.1 "$PWD/out/darwin-arm64"
```

The build uses public archives and weights listed in [dependencies.tsv](../../scripts/release/dependencies.tsv). It checks SHA-256 before use, verifies Go modules against `go.sum`, and checks every staged executable and shared library for the target architecture. Set `ONECUT_DOWNLOADS` to reuse verified downloads across builds and `ONECUT_JOBS` to limit parallel compiler jobs.

OneCut packages include its AGPL-3.0-only license, FFmpeg and Whisper licenses, font and linked Go dependency licenses, and applicable model, runtime and toolchain notices. Releases attach the original FFmpeg and whisper.cpp source archives. The FFmpeg build attachment includes the build script and the configuration from each target. The Windows installer also places the FFmpeg source archive, build script and configuration under `Documentation\FFmpeg Source`. FFmpeg uses LGPL shared libraries. macOS obtains person segmentation from the system Vision framework. Windows and Linux use the OpenCV Zoo PP-HumanSeg model and Microsoft CPU ONNX Runtime 1.20.1.
