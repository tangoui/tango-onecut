# 本地候选复建与库替换

使用 Apple Silicon、macOS 26 或之后的版本、Xcode、Go 1.27、pkg-config 和本机固定 Tango checkout。先核对 SOURCE-SHA256SUMS。build-ffmpeg.sh 从未修改的 FFmpeg 8.1.4 归档构建五个共享库。build-record 记录该构建的 config.h 和 config.mak。FFmpeg 依赖 Apple 的系统框架。

```sh
sh scripts/rc/build-ffmpeg.sh /path/to/ffmpeg-8.1.4.tar.xz /absolute/new-ffmpeg-build
sh scripts/rc/package.sh /absolute/new-ffmpeg-build /absolute/approved-whisper /absolute/new-package
python3 scripts/rc/audit.py /absolute/new-package/OneCut.app
```

Whisper CLI 使用官方 v1.8.3 源码，arm64 CPU/Accelerate 构建。CMake 选项为 `-DCMAKE_BUILD_TYPE=Release -DGGML_METAL=OFF -DWHISPER_COREML=OFF -DWHISPER_BUILD_TESTS=OFF -DBUILD_SHARED_LIBS=OFF`。内置引擎固定摘要。源码重建得到不同字节时，需要复核构建后更新代码里的受信摘要，模型清单不参与该授权。

库替换可在候选的可写副本操作。保持 arm64、macOS 最低版本和 FFmpeg major ABI 一致，使用相同文件名复制重新编译的库到 Contents/Frameworks，检查其 install ID 为 @rpath 下的文件名，依赖可通过 @loader_path 解析。用 install_name_tool 添加或修正 rpath 后，先对改动的库、再对应用执行 `codesign --force --sign - --timestamp=none` 并严格校验，随后离线重跑。此处使用临时自签名，不需要个人身份。FFmpeg 库没有被应用的模型摘要规则锁定。

来源声明与复建资料随本地候选提供。OneCut 应用代码以 AGPL-3.0-only 发布，许可证见仓库根目录的 LICENSE，安装包内也附带一份。
