# 一剪 · macOS 开发版

新建或打开 `.yijian` 草稿，可多选导入带声 SDR MP4/MOV。时间线支持主轨磁吸、留空、吸附、跨轨拖动、两端裁剪、绑定副轨和三秒定格。滚轮以指针为锚缩放，横向滚动平移。方向键逐帧定位，⌘B 分割，Q/W 按播放头裁掉片段的一侧。v1 草稿可重开，下次保存写入 v2。

当前预览播放主轨。副轨有片段时界面会显示提示并停用导出。主轨空隙为黑帧与静音，定格为固定源帧与静音。导出为 1080p30 H.264/AAC MP4。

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

后台准备缩略图、波形、48 kHz 双声道 PCM 和 640×360 逐帧代理。代理保留原始 PTS，草稿代理上限为 192 MiB，超限素材继续用原片定位。预览保留最多两个活动解码器，每个最多缓存八帧。预览和导出各自的原声暂存上限为 640 MiB。重定位或检测到源文件变化时重建会话缓存。导出始终从原片解码。输入 HDR 标识匹配 PQ 或 HLG 时会被拒绝。

### 第 2 批复验

```sh
phase2_report=/path/to/reports/phase2
sh scripts/phase2-fixtures.sh "$phase0_report" "$phase1_report" "$phase2_report"
YIJIAN_PHASE2_REPORT="$phase2_report" YIJIAN_PHASE1_REPORT="$phase2_report/regression" \
  CGO_ENABLED=1 go test -count=1 -v ./...
YIJIAN_PHASE2_REPORT="$phase2_report" YIJIAN_PHASE2_PERF=1 \
  sh scripts/phase1-metal.sh "$tango_fixture" "$phase0_report" "$phase2_report/regression" '^TestPhase2TimelineMeasurements$'
sh scripts/phase1-metal.sh "$tango_fixture" "$phase0_report" "$phase2_report/regression"
python3 scripts/phase2-verify.py "$phase2_report" "$phase2_report/edit-NNN"

mkdir -p "$phase2_report/dual"
ln "$phase0_report/source-h264.mp4" "$phase2_report/dual/source-h264.mp4"
ln "$phase0_report/source-hevc.mp4" "$phase2_report/dual/source-hevc.mp4"
sh spike/tango-offscreen.sh "$phase2_report/dual" "$tango_fixture"
```

测试日志给出本次生成的 `edit-NNN` 目录。最后一条命令测独立双轨合成夹具，编辑器中的副轨合成留到第 3 批。
