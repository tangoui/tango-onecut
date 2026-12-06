# OneCut · 桌面开发版

新建 `.onecut` 草稿，或打开已有的 `.onecut` 和 `.yijian` 草稿。旧草稿原地保存时沿用原扩展名，另存为和创建副本默认使用 `.onecut`。可多选导入带声 SDR MP4/MOV。时间线支持主轨磁吸、留空、吸附、跨轨拖动、两端裁剪、绑定副轨和三秒定格。滚轮以指针为锚缩放，横向滚动平移。方向键逐帧定位，⌘B 分割，Q/W 按播放头裁掉片段的一侧。

主轨和副轨按轨道顺序合成。可把副轨视频缩小为画中画，再在画布上拖动图层或拖动角点缩放。片段属性支持透明度、亮度、饱和度、原色/黑白/暖色、文字和星形/心形贴纸。相邻主轨片段可添加叠化，时长取决于上一段的源素材余量。独立配乐支持 WAV、MP3、M4A、AAC，视频原声和配乐可调音量、静音和淡入淡出。主轨空隙显示仍在该时刻的副轨，整帧无图层时为黑。

可选 16:9、9:16、1:1、4:3，720p 或 1080p。导出为 30 fps SDR H.264/AAC MP4。v1 至 v3 草稿加载后可保存为 v4。全画质预览使用 1080p 原片，流畅预览用 360p，16:9 可用原有逐帧代理。

## 本地 AI

选中普通视频片段后打开「本地 AI」。可识别片段字幕、编辑帧区间和文字、导出 UTF-8 SRT。检测到的停顿默认未勾选，试听并确认后才对时间线做一次可撤销剪切。人像抠像使用 macOS Vision，设置遮罩强度和柔化后由预览和导出共用同一源 PTS 遮罩。遮罩是本机缓存，复制草稿到另一台机器后可重新生成。每个遮罩文件上限为 128 MiB。

语音识别支持已安装的 Apple Speech 语言资产或导入 Whisper 清单。清单需有 Version、EngineLicense、WeightsLicense，以及 Engine、Weights 的 Path、Bytes、SHA256。相对路径按清单目录解析。Whisper CLI 使用本机文件并在禁网沙盒运行。Apple Speech 资产由系统管理，本程序只探测已安装状态。macOS 26 可运行下列命令，以构建可选的系统语音助手。

```sh
xcrun swiftc -O tools/local-speech/main.swift -o build/yijian-local-speech
```

缓存根路径可由 `YIJIAN_AI_CACHE` 覆盖，系统语音助手路径可由 `YIJIAN_LOCAL_SPEECH` 覆盖。

## 构建

需要 macOS、Go 1.27、Xcode 命令行工具、pkg-config 和 FFmpeg 9.1 动态库。开发依赖 Tango 固定在 `653f10e6e7fd5ab38390c8617025541326bf0b33`。用本地只读 checkout 加入 Go workspace，每台机器各自创建，工作区文件被 Git 忽略。

```sh
go work init . /path/to/pinned-tango
CGO_ENABLED=1 go vet ./...
CGO_ENABLED=1 go test ./...
CGO_ENABLED=1 go build -o build/onecut .
```

使用 Homebrew FFmpeg 的构建仅供本机开发。应用标识为 `com.onecut.desktop`。项目倾向 MIT，版权主体及分发许可证等发布决策待确认。

Windows x64 和 Ubuntu 24.04 ARM64 的本地候选包使用 `scripts/rc/build-ffmpeg-desktop.sh`、`build-desktop.sh` 和 `package-desktop.sh`。Windows 交叉构建需 MinGW-w64 和 NASM。Linux 构建需 libva 与 OpenH264 开发包。新增编辑功能须在 macOS、Windows 和 Linux 共用实现并通过离屏回归。平台差异留在媒体、显示、音频和推理后端。 [安装与恢复说明](docs/rc/desktop.md)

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

测试日志给出本次生成的 `edit-NNN` 目录。最后一条命令测第 0 批的独立双轨合成夹具。

### 第 3 批复验

```sh
phase3_report=/path/to/reports/phase3
sh scripts/phase3-fixtures.sh "$phase2_report" "$phase3_report"
YIJIAN_PHASE3_REPORT="$phase3_report" YIJIAN_PHASE2_REPORT="$phase3_report/regression" \
  YIJIAN_PHASE1_REPORT="$phase3_report/regression" CGO_ENABLED=1 go test -count=1 -v ./...
YIJIAN_PHASE3_REPORT="$phase3_report" YIJIAN_PHASE3_LONG=1 CGO_ENABLED=1 \
  go test -count=1 -v ./internal/editor -run '^TestPhase3CanvasSizesAndLongSync$'
YIJIAN_PHASE3_REPORT="$phase3_report" YIJIAN_PHASE3_PERF=1 \
  sh scripts/phase1-metal.sh "$tango_fixture" "$phase0_report" "$phase3_report/regression" '^TestPhase3EditorPerformance$'
python3 scripts/phase3-verify.py "$phase3_report" "$phase3_report/wide-NNN" "$phase3_report/tall-NNN"
```

用测试日志中的实际横、竖屏目录替换示例名称。性能测试走编辑器播放和 Tango Metal 离屏呈现，替换真实音频设备时钟。音画偏差用三分钟导出文件独立解码测量。

### 第 4 批复验

先准备经授权的 NASA 肖像文件 `astronaut.png` 与经过校验的本地 Whisper 清单。测试日志给出实际的样例目录。

```sh
phase4_report=/path/to/reports/phase4
sh scripts/phase4-fixtures.sh "$phase4_report"
CGO_ENABLED=1 go test -c -o "$phase4_report/editor.test" ./internal/editor
YIJIAN_PHASE4_REPORT="$phase4_report" YIJIAN_PHASE4_MODEL="$phase4_report/whisper/manifest.json" \
  /usr/bin/time -l "$phase4_report/editor.test" -test.v -test.run '^TestPhase4RealWhisper$'
YIJIAN_PHASE4_REPORT="$phase4_report" /usr/bin/time -l /usr/bin/sandbox-exec \
  -p '(version 1) (allow default) (deny network*)' "$phase4_report/editor.test" \
  -test.v -test.run 'TestPhase4Silence|TestPhase4Matte|TestPhase4Job|TestPhase4Cancel|TestLocalManifest'
python3 scripts/phase4-verify.py "$phase4_report" "$phase4_report/asr-english-NNN" \
  "$phase4_report/asr-chinese-NNN" "$phase4_report/matte-NNN"
```
