## 1. 工作区根输入与执行边界

- [x] 1.1 在已有 Exec 样例复现 `pwd` 的省略、空串、点号和转义点号对照，确认修复前只有点号语义被误拒，保留合法子目录作为对照。
- [x] 1.2 在 `internal/tool/exec_input.go` 严格解码后统一根值并更新注释。用代表样例验证 `./src`、空段、穿越、绝对路径、反斜杠、NUL、非法字段和显式超时 0 仍失败，`.cache` 保持原值。
- [x] 1.3 核对 `NewExecInput`、Hook 改写、共享搜索路径校验及工具声明未放宽。对照同策略下三种根输入的候选指纹、显示目标和独立调用身份，确认现有 catalog golden 不变。

## 2. 安全错误与双 Provider 归并

- [x] 2.1 在 `DecodeReadyCall` 统一接收真实 wire 并在目录匹配后、解码前检查，更新两家 reducer 与 `post_output_helpers_test.go`。用错误类型和非法参数同时出现的调用验证优先报告类型错误，并核对未知工具、自定义 Patch 与恢复校验不变。
- [x] 2.2 区分完整参数总尺寸、结构、命令、目录和超时五类固定英文摘要。用 81920/81921 字节对象与 65536/65537 字节命令分别验证边界、目录示例与字段顺序，合成敏感键和值不进入公开消息或底层透传。
- [x] 2.3 将摘要接入 OpenAI `completeToolCall` 与 Anthropic `reduceBlockStop`。扩展两家的 `TestExecSSEChunkingAndRejectedSamples`，验证点号完成后才 ready、非法字段保留 `stream_protocol_error`、混合无效 sample 无调用执行，不完整流与其他工具沿用原错误。
- [x] 2.4 复用现有失败链检查 TUI、headless 错误摘要、失败记录与诊断。以合成标记验证不泄露参数、不自动重发、`--print` 正常答复通道无错误文本。

## 3. 原生证据、权限与交付

- [x] 3.1 在现有 `TestExecNativeResultsRestoreExactly` 及共享样例中增加带点号的固定期望。逐家核对原生参数、规范 ready、调用与结果顺序和恢复后的请求 canonical bytes、fingerprint。保留子目录 golden，篡改目录证据必须拒绝。
- [x] 3.2 复用 `TestReadPatchExecApprovedLoopForBothProviders`、拒绝路径及现有 macOS 句柄与沙箱回归，确认展示 `Workdir: .`、拒绝无启动、批准仅启动一次、恢复不重放。
- [x] 3.3 用本地可控 SSE 对照复核原错误路径，校验 `openspec validate fix-exec-root-workdir --strict`、`make verify` 和 `make smoke`。记录实际门禁、失败与平台边界，避免提交原始帧或凭据。
- [x] 3.4 核对命令工作目录说明、架构与踩坑记录，按实际实现更新相关文档。验收后同步 `tool/command-execution`，确认无结构迁移、无失效引用且全量严格校验通过，再按流程归档。
