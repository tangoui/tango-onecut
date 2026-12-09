# 离屏验收命令（开发用）

这些命令来自第 1–4 批，用来复验时间线、合成和本地 AI 的离屏测试。从仓库根目录运行，把路径换成本地 Tango checkout 和各批报告目录的绝对路径。测试使用 Tango 原生页面和离屏 Driver，替换了系统文件选择器与音频设备时钟。真实窗口和音频设备的验收需要另外约定时间。

## 第 1 批

以下命令从此仓库根目录运行。将三个路径替换为本地 Tango、已有第 0 批原始素材与报告、和本批报告目录的绝对路径。

```sh
tango_fixture=/path/to/pinned-tango
phase0_report=/path/to/reports/phase0
phase1_report=/path/to/reports/phase1
sh scripts/phase1-fixtures.sh "$phase0_report" "$phase1_report"
YIJIAN_PHASE1_REPORT="$phase1_report" CGO_ENABLED=1 go test -count=1 -v ./... -skip TestPhase1SeekMeasurements
YIJIAN_PHASE0_REPORT="$phase0_report" YIJIAN_PHASE1_REPORT="$phase1_report" CGO_ENABLED=1 \
  go test -count=1 -v ./internal/ui/editor -run '^TestPhase1SeekMeasurements$'
sh scripts/phase1-metal.sh "$tango_fixture" "$phase0_report" "$phase1_report"
python3 scripts/phase1-verify.py "$phase1_report" "$phase1_report/workflow-NNN"
```

UI 测试日志输出最新的 `workflow-NNN` 路径。测试使用 Tango 原生页面和离屏 Driver，替换系统文件选择器与 AudioQueue 设备时钟。Metal 测试使用 Go overlay 加载离屏 GPU 设备并等待提交完成，Tango checkout 保持只读。真实窗口和音频设备验收需约定时段。

后台准备缩略图、波形、48 kHz 双声道 PCM 和 640×360 逐帧代理。代理保留原始 PTS，草稿代理上限为 192 MiB，超限素材继续用原片定位。预览保留最多两个活动解码器，每个最多缓存八帧。预览和导出各自的原声暂存上限为 640 MiB。重定位或检测到源文件变化时重建会话缓存。导出始终从原片解码。输入 HDR 标识匹配 PQ 或 HLG 时会被拒绝。

## 第 2 批复验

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

## 第 3 批复验

```sh
phase3_report=/path/to/reports/phase3
sh scripts/phase3-fixtures.sh "$phase2_report" "$phase3_report"
YIJIAN_PHASE3_REPORT="$phase3_report" YIJIAN_PHASE2_REPORT="$phase3_report/regression" \
  YIJIAN_PHASE1_REPORT="$phase3_report/regression" CGO_ENABLED=1 go test -count=1 -v ./...
YIJIAN_PHASE3_REPORT="$phase3_report" YIJIAN_PHASE3_LONG=1 CGO_ENABLED=1 \
  go test -count=1 -v ./internal/ui/editor -run '^TestPhase3CanvasSizesAndLongSync$'
YIJIAN_PHASE3_REPORT="$phase3_report" YIJIAN_PHASE3_PERF=1 \
  sh scripts/phase1-metal.sh "$tango_fixture" "$phase0_report" "$phase3_report/regression" '^TestPhase3EditorPerformance$'
python3 scripts/phase3-verify.py "$phase3_report" "$phase3_report/wide-NNN" "$phase3_report/tall-NNN"
```

用测试日志中的实际横、竖屏目录替换示例名称。性能测试走编辑器播放和 Tango Metal 离屏呈现，替换真实音频设备时钟。音画偏差用三分钟导出文件独立解码测量。

## 第 4 批复验

先准备经授权的 NASA 肖像文件 `astronaut.png` 与经过校验的本地 Whisper 清单。测试日志给出实际的样例目录。

```sh
phase4_report=/path/to/reports/phase4
sh scripts/phase4-fixtures.sh "$phase4_report"
CGO_ENABLED=1 go test -c -o "$phase4_report/editor.test" ./internal/ui/editor
YIJIAN_PHASE4_REPORT="$phase4_report" YIJIAN_PHASE4_MODEL="$phase4_report/whisper/manifest.json" \
  /usr/bin/time -l "$phase4_report/editor.test" -test.v -test.run '^TestPhase4RealWhisper$'
YIJIAN_PHASE4_REPORT="$phase4_report" /usr/bin/time -l /usr/bin/sandbox-exec \
  -p '(version 1) (allow default) (deny network*)' "$phase4_report/editor.test" \
  -test.v -test.run 'TestPhase4Silence|TestPhase4Matte|TestPhase4Job|TestPhase4Cancel|TestLocalManifest'
python3 scripts/phase4-verify.py "$phase4_report" "$phase4_report/asr-english-NNN" \
  "$phase4_report/asr-chinese-NNN" "$phase4_report/matte-NNN"
```
