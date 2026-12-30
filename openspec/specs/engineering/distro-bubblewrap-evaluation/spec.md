# engineering/distro-bubblewrap-evaluation Specification

## Purpose

评估 Ubuntu 自带保护下发行版 Bubblewrap 的实际表现，给出与 Claude Code、Codex 开启沙箱时可比的结果和最小接入建议，让维护者可判断适用范围并避免重复尝试已被拒绝的路径。

## Requirements

### Requirement: Evaluate stock environments independently

评估 SHALL 区分 Ubuntu 24.04 与 26.04、发行镜像与实机、架构、工具是否配备、默认策略状态和实际运行结果。每个结论须能追溯到具体内核、发行包、普通执行身份与对照结果。只要求一次性评估记录，不得把发行清单、策略摘要或管理员检查引入日常 CLI 准入。

#### Scenario: Keep the original installation distinct from the controlled comparison

- **WHEN** 原始镜像没有工具，或另一应用有自己的授权
- **THEN** 分别记录依赖缺失和既有授权的适用对象。不能把未安装判为内核拒绝，也不能借用其他程序的成功作为对照
- **THEN** 仅在一次性客户机、确认不改变默认保护时才可配备发行版工具。保留配备前后两项记录，不推及未测架构或其他安装

#### Scenario: Run one bounded observation without changing the host

- **WHEN** 系统工具存在且可以普通身份检验
- **THEN** 只在私有空目录运行固定的无害离线命令，核对准备事件、目标程序结果、等待与清理。不得接入实际用户工程、凭据、终端、模型或代理
- **THEN** 不得改动安全策略、内核开关、调试权限或现有主机安装。拒绝即停止，不改变权限、隔离参数或执行程序重试。结束后核对状态及临时资源

### Requirement: Compare behavior with the reference sandboxed path

评估 SHALL 对照两份参考工程启用沙箱时的行为，采用 Claude Code 的简短交互与系统工具优先的执行方式。只需核对 EasyCode 当前已有的工作区和离线边界、逐次批准、取消、收尾与恢复。不得要求新增隔离层、专用授权、相同内部进程拓扑或参考工程的可选功能。

#### Scenario: Prefer a supported workspace over additional compatibility mechanisms

- **WHEN** 系统工具可准备隔离，但不能保证最终工作目录与审批对象一致，或会引入额外子挂载、放宽读写、网络或后代权限
- **THEN** 该场景不能判为可接入。只有能够可靠识别并在执行前拒绝不支持的输入，才可单独推荐其余普通场景。无法区分时整个受影响范围保留为未验证或不符合
- **THEN** 不为兼容这些场景新增挂载修复、宿主规则或降级路径。不同内部机制达到相同效果可以接受

#### Scenario: Explain a single attempt in the existing interaction

- **WHEN** 参考工程只提示依赖问题、允许关闭沙箱或提示扩大权限后重新执行
- **THEN** 接入建议只沿用简短原因和现有命令详情。正常逐次批准，无法隔离时停止，不虚构命令退出码，不改为裸执行，不新增配置页、审批选项或自动重试

#### Scenario: Retain one owner for the command

- **WHEN** 已获批准的命令处于准备、取消、转后台、输出收尾或恢复阶段
- **THEN** 沿用已有执行开始持久化、唯一放行、同一份运行期限和清理责任。停止先被接纳时不启动命令，放行后按原规则收尾。不得提前释放资源或重放
- **THEN** 进程创建通知不代表隔离就绪。监控进程退出、输出管道关闭和真实命令结束须区分。固定对照未覆盖这些条件时如实标明

### Requirement: Return an actionable decision without enabling a backend

评估 SHALL 按组合分别记录固定执行成功、已知不可用或证据不足，说明剩余差异与下一步。评估完成不得直接启用新执行路径、扩充权限、修改其他变更或宣称产品已支持。

#### Scenario: Close a negative evaluation or recommend a minimal follow-up

- **WHEN** 有明确拒绝、缺少依赖或一次固定程序运行成功
- **THEN** 前两种情况记录停止点。最后一种只允许推荐进一步核对既有契约。未执行项目保持未验证，不以缺失数据推断原因或性能收益
- **THEN** 优先复用已有验收证据。只有环境变化、独立缺口或证据失效时才安排针对性复核，不新增重复矩阵
