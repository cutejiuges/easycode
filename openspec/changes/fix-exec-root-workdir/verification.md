# 验收记录

在 macOS 的 `~/Documents/test` 用本次构建和本地 Responses SSE 服务复现。显式传入根目录 `.` 的 `pwd` 现进入正式审批，拒绝或取消不会启动。非法目录 `./src` 仍在工具就绪前失败，提示具体参数，未在输出和会话中发现测试命令标记。原截图没有保存服务端参数，无法唯一确定当时的失败分支。

复用了双 Provider 原生请求、恢复、审批及重放用例。原始参数仍由各自协议保存，工作目录只在解码命令时规范化，未改 Session 格式或权限规则。用本地服务核对了非交互失败输出，该阶段只用本地接口。

本阶段 `make verify` 通过，耗时 87.096 秒。macOS `make smoke` 通过 61 个场景，耗时 35.436 秒。`tool/command-execution` 已同步。

## 真实接口复验

在 `~/Documents/test` 用本次构建连接 DeepSeek 的 `deepseek-flash`，分别走 Responses HTTP SSE 和 Messages 兼容接口。两条路径的 `--print` 均正常。交互路径逐次核对原生参数与审批内容。两边都收到显式 `workdir="."` 的 `pwd`，批准后各启动一次，返回预期目录，拒绝后均无启动。另用 `./src` 验证，均显示具体 workdir 提示并保留 `stream_protocol_error`，无 ready、无执行，同会话下一轮恢复正常。

使用独立临时主目录，检查对应测试进程的输出与会话文件未发现本次使用的密钥。未改动用户工作区文件。覆盖的是 DeepSeek 的两种兼容接口，不能据此断定原截图的调用参数。
