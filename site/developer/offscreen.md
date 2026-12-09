# 离屏验收

离屏工作流使用真实的 Tango 页面和 `ui.Driver`，以测试替身提供文件选择和音频时钟。测试可验证从新建草稿到导出的操作链，也可把截图、样片和测量结果写到报告目录。

## 草稿工作流测试 {#draft-workflow}

在仓库根目录执行。`phase0` 应是已有的第 0 批素材和报告目录，`phase1` 是这次报告的输出目录。

```sh
phase0=/absolute/path/to/reports/phase0
phase1=/absolute/path/to/reports/phase1
sh scripts/phase1-fixtures.sh "$phase0" "$phase1"
YIJIAN_PHASE1_REPORT="$phase1" CGO_ENABLED=1 \
  go test -count=1 -v ./internal/ui/editor -run '^TestNativeDraftWorkflow$'
```

查看日志中的 `evidence:` 路径。它指向包含本次工作流证据的 `workflow-*` 目录。

## 扩展覆盖 {#additional-checks}

时间线、合成、Metal 和本地 AI 的分阶段命令见[仓库离屏验收说明](https://github.com/tangoui/tango-onecut/blob/main/docs/dev/offscreen-verification.md)。离屏测试替换了原生设备交互，真实窗口呈现与麦克风仍需在目标设备上实测。
