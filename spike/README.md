# 第 0 批离屏验证

此目录验证 1080p30 CFR 和 SDR BT.709。Go 驱动 FFmpeg 动态库的软件解码、BGRA 转换，以及 Metal 合成和 H.264 VideoToolbox/AAC 编码。窗口入口仍是 `tan init` 生成的界面。验证命令不启动桌面应用。

## 复现

从仓库根目录运行。需要当前 Tango checkout、macOS Metal、Go/cgo、pkg-config、FFmpeg 9.1 开发库和 Python 3 标准库。合成素材用 Homebrew 的 x264/x265，导出编码使用 VideoToolbox。此开发环境的 FFmpeg 包含 GPL 组件。

```sh
yijian_report=/Users/admin/min/outputs/video-editor-design/reports/phase0
sh spike/fixtures.sh "$yijian_report"
CGO_ENABLED=1 GOWORK=off go build -o "$yijian_report/phase0" ./spike/cmd/phase0
otool -L "$yijian_report/phase0"
"$yijian_report/phase0" -dir "$yijian_report"
sh spike/tango-offscreen.sh "$yijian_report" /Users/admin/min/tango
python3 spike/verify.py "$yijian_report"
```

单独执行两个实时基准，避免互相占用 CPU 和 GPU。Tango 测试用 Go overlay 和临时 modfile 调用 Tango 现有的离屏 Metal 测试夹具，不向 Tango checkout 写入文件。

## 样例与测量

- 两个素材各有 360 帧，GOP 间隔 60 帧，带 B 帧。顺序解码记录每帧 PTS、耗时和 BGRA SHA-256。每种素材进行 120 次定位，含首尾和关键帧边界。耗时含 seek、解码、逐帧判定和 BGRA 转换。校验使用顺序帧哈希及独立 ffprobe PTS，哈希计算不计入解码速度。文件系统缓存保持正常，适用范围是本机热文件。
- 稳态预览测 3 轮，每轮 6 秒的全程双轨叠化，画面带字幕。按单调时钟设 33.33 ms 帧槽，到下一帧槽时仍未完成即记一次丢帧。CPU 是进程用户态与内核态 CPU 时间除以墙钟，100% 表示一个核。Tango 测试额外等待独立 CAMetalLayer 的 GPU 提交完成，并回读三个检查帧。
- 导出三段源区间分别从素材帧 14、70、207 起取 108、120、72 帧。前两段重叠 30 帧，第三段硬切。9 秒全程有文字、低音量双正弦配乐及三个音画同步探针。编码和封装用 libav，无 FFmpeg CLI 子进程。计时含打开媒体、合成、读回、编码、写文件及 flush。
- 在边界、叠化中点、音画探针和尾部抽 13 帧。交互随机定位所得的 BGRA 与顺序导出编码输入比较全过程哈希，MP4 回读用 RGB 通道的绝对误差直方图、MAE 和 PSNR。ffprobe 核对轨道参数和 PTS，独立解码检测闪标与点击的相对时间。

验证使用固定时间线和串行复用的一块 IOSurface。正式应用仍需要有界帧池、交互取消、设备音频时钟、草稿模型和异常处理。窗口焦点、Retina 缩放、拖动同步、真实长片漂移与 Windows/Linux 还需各自验收。
