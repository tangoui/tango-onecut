# 一剪 · macOS 开发版

单主轨剪辑。新建或打开 `.yijian` 草稿，导入一个带声 SDR MP4/MOV。拖动播放头或用方向键逐帧定位，按 ⌘B 分割，选中片段后删除并压紧主轨。保存后可重开草稿。导出预设为 1080p30 H.264/AAC MP4。

## 构建

需要 macOS、Go 1.27、Xcode 命令行工具、pkg-config 和 FFmpeg 9.1 动态库。开发依赖 Tango 固定在 `653f10e6e7fd5ab38390c8617025541326bf0b33`。用本地只读 checkout 加入 Go workspace，每台机器各自创建，工作区文件被 Git 忽略。

```sh
go work init . /path/to/pinned-tango
CGO_ENABLED=1 go vet ./...
CGO_ENABLED=1 go test ./...
CGO_ENABLED=1 go build -o build/yijian .
```

使用 Homebrew FFmpeg 的构建仅供本机开发。应用标识 `local.yijian.dev` 仅用于开发构建。项目倾向 MIT，版权主体及分发许可证等发布决策待确认。

## 离屏验收

以下命令从此仓库根目录运行。将三个路径替换为本地 Tango、已有第 0 批原始素材与报告、和本批报告目录的绝对路径。

```sh
tango_fixture=/path/to/pinned-tango
phase0_report=/path/to/reports/phase0
phase1_report=/path/to/reports/phase1
sh scripts/phase1-fixtures.sh "$phase0_report" "$phase1_report"
YIJIAN_PHASE1_REPORT="$phase1_report" CGO_ENABLED=1 go test -count=1 -v ./... -skip TestPhase1SeekMeasurements
YIJIAN_PHASE0_REPORT="$phase0_report" YIJIAN_PHASE1_REPORT="$phase1_report" CGO_ENABLED=1 \
  go test -count=1 -v ./internal/editor -run '^TestPhase1SeekMeasurements$'
sh scripts/phase1-metal.sh "$tango_fixture" "$phase0_report" "$phase1_report"
python3 scripts/phase1-verify.py "$phase1_report" "$phase1_report/workflow-NNN"
```

UI 测试日志输出最新的 `workflow-NNN` 路径。测试使用 Tango 原生页面和离屏 Driver，替换系统文件选择器与 AudioQueue 设备时钟。Metal 测试使用 Go overlay 加载离屏 GPU 设备并等待提交完成，Tango checkout 保持只读。真实窗口和音频设备验收需约定时段。

素材第一次打开后后台准备双声道 48 kHz PCM 和 640×360 逐帧代理。每个代理帧独立压缩，保留原始显示 PTS。代理上限 192 MiB，超限时继续用原片定位。邻帧内存缓存最多 8 帧，原声暂存上限 640 MiB（约 58 分钟）。导出始终从原片解码。输入 HDR 标识匹配 PQ 或 HLG 时会被拒绝。
