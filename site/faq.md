# 常见问题

## 系统要求是什么？ {#system-requirements}

当前候选包面向 Apple Silicon 上的 macOS 26 及以上、Windows 11 x64，以及 Ubuntu 24.04 x64 和 ARM64。Windows N 版和运行库要求见[下载与安装](/guide/install)。

## `.onecut` 和 `.yijian` 都能打开吗？ {#draft-formats}

新草稿使用 `.onecut`。旧版「一剪」的 `.yijian` 可直接打开，原地保存时保留原扩展名。草稿损坏时，打开原文件会尝试读取同目录的 `.bak` 前一版本。

## 素材搬家后为什么提示缺失？ {#move-media}

草稿记录素材位置。把草稿与同目录或子目录里的素材一起搬动，维持原来的相对位置。目录之外的素材使用绝对路径，换机器后可能找不到。可以在素材区用「重定位」指向新的文件位置。

## AI 模型需要单独下载吗？ {#ai-models}

候选安装包随附语音识别引擎与已核实的 Whisper tiny 多语权重。可以从「AI 工具 → 资源」查看状态。源码构建版的普通可执行文件需要另备打包所用的本地资源，参见[从源码构建](/developer/build)和[本地 AI](/guide/local-ai)。

## 预览卡顿怎么办？ {#preview-performance}

播放器的预览画质可设为「流畅」。后台会为符合条件的素材准备低分辨率代理。导出仍从原始文件解码。Ubuntu 启动器默认使用 CPU 渲染，支持 OpenGL 的桌面可以试用 `TANGO_RENDERER=gpu onecut`。

## 素材和 AI 结果会上传吗？ {#privacy}

素材、草稿和导出文件都在本机。语音识别、人像抠像与降噪在本机运行。安装包和模型准备好后，可断网剪辑和导出。
