# OneCut macOS 本地候选

适用于 Apple Silicon 和 macOS 26.0 及以上。本轮只在隔离目录做本地验收。字幕、停顿和抠像在本机处理。内置字幕引擎和已核实的 tiny 多语权重，无需账号。遮挡、快速运动时可能漏抠、闪烁，处理后请检查成片。

支持本批构建配置中的 H.264、HEVC、AV1、MPEG-4 和 ProRes，以及常用 AAC、MP3、ALAC、PCM 音轨。导出使用 H.264/AAC MP4。可先用少量片段验证设备和格式。

从 `OneCut-macOS-arm64-local-RC.dmg` 复制 `OneCut.app`。使用隔离目录时，可以移走应用包卸载，再从磁盘映像复制回来恢复。新草稿使用 `.onecut`，旧 `.yijian` 草稿可直接打开并原地保存。最近草稿记录位于 `~/Library/Application Support/com.onecut.desktop`，首次启动时会复制已有的旧版记录，保留源文件。未经授权的签名和公证未进行。仅用于本地测试。
