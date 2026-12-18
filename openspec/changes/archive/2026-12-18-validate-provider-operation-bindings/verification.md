# G10 验收记录

## 装配基线

`1cd420e` 上 G06 尚未实施。两家正式会话提供设计 D3 各自启用的操作。受控替身 `fakeConversation`、`controlledConversation` 和 `orderedConversation` 只声明流式能力，复用工具输出夹具和正式本地会话，合并重复的输入模拟。基线生产 95860 行，测试 63903 行，`2P - 3T = 11`。

临时只读探针和内存 writer 的基线观测如下。缺输入编码器时前缀检查返回 false，未写入或调用模型。缺输出准备器时普通 Read 无须审批，已经发出一次请求、执行一次 Read、接受五个批次才报告协议错误。缺在线操作的 App 替身可以创建含两条记录的根日志，网络、审批和执行均为零。

| 协议 | Default 十项 | Plan 七项 |
|---|---|---|
| Responses | `b85d49a04cfd42e4b782042b823f6558445edec78548503a6658bd1426a56e57` | `669ff929806d557399498fcdec3810f49aa0015f94dece75d782f6a56bf4ea06` |
| Messages | `33e2ee601a4150c870b695cfd2fccd083119355c6216d12bfe9154765ce65991` | `3616cd7c19cf78cb0010f9f69ec790d6cf7bc51c0f3797ef92c4c5cd14ad1b0f` |

## 变化和实测

- 按设计 D3 在实际实例取十项操作，在线必需项、有效阈值、动态续写、当前 Hook 选择和遗留 Stop 义务分开判断。直接构造只接受绑定。两家两种模式的真实声明、映射及四个指纹与上表一致。离线预览与回退点保持原生验证。
- 拒绝对照覆盖输入、输出、自由格式、压缩和续写。缺展示投影时不创建根、不发布目标。真实 Responses 日志的 continued 前缀附加半行后，缺交付操作返回 `invalid_configuration`，无网络、无修复、可重取租约。临时收窄该恢复会话的操作，保留交付准备器并去掉 Stop 编码器，`TestStopBothProvidersRealRunnerSameTurnAndRestore/openai/twice` 仍通过，重开没有重复写入。纠正输入的写入故障改用具备交付操作的本地 Provider，保证原 Sync 故障仍然到达。
- 新的最小回归覆盖组合缺失、两个安装顺序、异步反馈与重载拒绝、首次发布和待交付窗口。定向 race 覆盖六项绑定、重载、许可和恢复交接用例，Runtime 1.577 秒、App 1.729 秒。全树生产 96036 行，测试 63956 行，分别净增 176、53 行。未改变脚本预算、固定样本或默认 race 清单。

## 首轮全局自检

`git diff --check`、`make branch-check`、OpenSpec 严格校验 84/84 均通过。`make verify` 通过，761 项普通测试、70 项清单 race，64.838 秒，含架构策略边界、双协议请求及缓存 golden、工具补偿、异步和 WebSocket 回退。原生 macOS arm64 `make smoke` 61/61，35.083 秒，56 项 PTY 记录终端恢复，其余五项为插件场景。使用本地服务。G06 随后单独实施及验收。

## 联合回归

G06 完成后复核相同绑定下的相邻回合、Hook 接管与 Stop 交付。首轮两项变更联合定向 race 17/17 通过，详见 [G06 联合回归](../2026-12-18-isolate-runtime-turn-state/verification.md#联合回归)。

## 实现复核

缓存策略与会话协议族不匹配时，原先返回的普通错误会被归为 `turn_failed`。现在由 `BindConversation` 在建根、恢复接管或提交目标前返回 `invalid_configuration`。扩充 `TestOnlineBindingRequiresEnabledOperations`，同时验证缺少 Patch 传输能力、声明响应续写但没有清理操作的拒绝路径。复用已有 Hook 快照夹具，仍只沿启用路径要求操作。证据缺失、业务预检失败和真实写入失败仍由原边界处理。

与 G06 复核十处绑定和唯一控制循环。绑定持有同一实际会话，策略按会话复用，当前样本、事件出口和输入证据随操作退出。合法待交付 Stop 前缀要求交付准备器。交付安装后的投影错误由 G06 阻止交接，不能再通过工具历史观察者绕过。

复核后 `make verify` 通过 764 项普通测试和 70 项重点 race，原生 macOS 冒烟 61/61，全量 race 764/764，OpenSpec 严格校验 84/84。联合回归 24/24，无跳过。DeepSeek 兼容端点的两种协议均通过文件读取、跨轮中断、Stop 续轮与中断前缀恢复。验证范围、耗时和共同成本见 [G06 真实验收](../2026-12-18-isolate-runtime-turn-state/verification.md#真实服务端到端验收)及[最终自检](../2026-12-18-isolate-runtime-turn-state/verification.md#复核后的全局自检与联合回归)。

## 归档

2026-12-18 完成 17/17 项任务并归档。[architecture/single-current-contract](../../../specs/architecture/single-current-contract/spec.md) 新增 1 条在线装配要求和 10 个场景。核对全部增量与原有要求，归档后严格校验 82/82 通过。
