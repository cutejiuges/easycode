# G15 结果校验验收

2026-12-19。G07 验收后起点为业务 Go 96,408 行、测试 Go 64,259 行。`validationInvocation`、占位命令及重复的 Write 计数判断已删除，审批目标沿用原路径及超时规则。

| 能力 | 单行证据 | 真实调用与已提交事实 |
|---|---|---|
| Read | 相对路径与请求、返回区间 | 原请求 offset 和 limit，规范路径不与用户文本硬比 |
| Glob 与 Grep | 匹配、计数、可见正文及保存流 | 原调用身份，Grep 另核对请求模式 |
| Patch、Write 与 Exec | 双 wire Patch、操作与计数范围、退出状态及双流归属 | 已选路径及替换数、成功写入字节与行数、工作目录及候选 |
| Skill 与 ReadArtifact | 真实行内输入、成功附件或页面与正文 | 技能输入、artifact 范围及已授权描述符 |
| Question 与 Task | 问答结构和计数、更新及完整英文确认 | 题序与指纹、选项标签、Task profile 与实际候选 |

- 原实现把 Grep 内容匹配的非零计数归零，又允许空匹配跨模式关联。以固定日志重算 checksum 后复现。现在前者在读取时拒绝，后者只在完整及元数据回放时拒绝，匹配模式的对照通过，残尾及原字节不变。合法残批、非法 Task 与直接混合联合分别验证。
- 搜索材料先关联再决定保存。错配材料未调用 Finish，Exec 目录错配按原调用记不确定。当前固定样本、改参后双协议请求、Task 和 Question 恢复、技能与 artifact 只读恢复通过。两家 Provider 夹具改从请求读取真实 Read 范围与 Grep 模式，未改原生输入、输出期望或固定数据。
- 复用端到端夹具的成功前置条件和文件、会话辅助函数。保留错误、故障与恢复断言。G16 从 `tool.ValidateResultFields` 收拢能力静态上限，动态计费仍归 G07。

## 独立全仓自检

分支检查、差异检查、OpenSpec 严格校验 85/85 通过。`make verify` 用时 72.774 秒，包含架构检查、普通测试 766 项及重点 race 70 项。macOS arm64 `make smoke` 通过 61 项，用时 36.525 秒，56 项 PTY 均恢复终端。业务 Go 96349 行、测试 Go 64177 行，`2P - 3T = 167`。测试脚本 4,933/4,933 行，固定样本 324 份。独立验收使用本地服务，真实端点与全量 race 见[第三阶段联合验收](../2026-12-19-centralize-tool-result-limits/verification.md#第三阶段联合验收)。未在其他系统上进行原生终端验证。

## 实现复核

- 复用固定日志改写结果并重算 checksum。Exec 有省略却声明未截断、Read 返回绝对路径、Grep 用路径后缀冒充可见行，原先均可通过。三种冲突现在由完整行拒绝。搜索核对完整行并按顺序消费，每行至多使用一次。
- 在已允许但未 started 的位置放入携带真实输出的取消结果，以及在恢复补偿中保留 Glob 匹配，均能通过行内校验，但完整回放和元数据回放都会拒绝。成功与执行结果不确定须有对应准入。两家 Provider 测试为已执行的结果显式提供准入，不改原生请求、期望正文或固定日志。
- `TestGrepResultShapeAndReadyBindingBeforeRepair` 用时 0.19 秒，含普通小额度的正例。`TestInvalidToolResultFactsBeforeRepair` 与 G16 共用，六个场景用时 0.35 秒。均检查带残尾原文逐字节不变，详见[联合复核](../2026-12-19-centralize-tool-result-limits/verification.md#实现复核与联合回归)。

## 归档

2026-12-19 完成 15/15 项任务并归档。[session/jsonl-store](../../../specs/session/jsonl-store/spec.md) 新增 2 条要求和 10 个场景，覆盖完整结果行校验与真实调用关联，保留修尾前的拒绝边界。已逐条核对原有条款与增量。第三阶段归档后，OpenSpec 严格校验 82/82 通过，活动变更为 0。
