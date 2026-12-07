# 从源码构建

## 工具链 {#toolchain}

- Go 1.27、cgo 工具链、`pkg-config` 和 FFmpeg 8.1.4 共享库。Tango 的版本固定在 `go.mod`。
- macOS 需要 Xcode 命令行工具。Windows 交叉构建使用 MinGW-w64 和 NASM。Linux 需要 libva 和 OpenH264 开发包。

## 构建与调试 {#build-and-debug}

在仓库根目录执行：

```sh
CGO_ENABLED=1 go vet ./...
CGO_ENABLED=1 go test ./...
CGO_ENABLED=1 go build -o build/onecut .
```

本地开发可用 `tan dev` 热重载。要和本地 Tango checkout 联调，可用 `go work init . /path/to/tango` 创建本地工作区。

## 候选包 {#packages}

macOS 使用 `scripts/rc/build-ffmpeg.sh` 和 `scripts/rc/package.sh`。Windows 与 Linux 使用 `scripts/rc/build-ffmpeg-desktop.sh`、`scripts/rc/build-desktop.sh` 和 `scripts/rc/package-desktop.sh`。需要语音引擎与模型的构建应按候选包流程放置对应资源。详见[复建与库替换](https://github.com/tangoui/tango-onecut/blob/main/docs/rc/rebuild.md)和[桌面包说明](https://github.com/tangoui/tango-onecut/blob/main/docs/rc/desktop.md)。

## 环境变量 {#environment}

| 变量 | 用途 |
| --- | --- |
| `TANGO_RENDERER` | 渲染后端。Ubuntu 启动器默认 `cpu`，支持 OpenGL 的桌面可设为 `gpu`。 |
| `YIJIAN_AI_CACHE` | 覆盖本地 AI 缓存根目录，例如抠像遮罩缓存。变量名沿用旧版。 |
| `ONECUT_PLAYBACK_TRACE` | 设为绝对文件路径后，把每次播放的逐帧准备、提交和截止时间以 JSONL 写入文件。默认关闭。 |
