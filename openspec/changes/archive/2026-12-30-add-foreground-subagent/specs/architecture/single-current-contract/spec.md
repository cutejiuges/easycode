## MODIFIED Requirements

### Requirement: Hook execution uses one typed contract and shared owned lifecycle

Hook 能力 SHALL 限于 PreToolUse、PostToolUse、PostToolUseFailure、Stop、PreCompact、PostCompact、SessionStart、UserPromptSubmit、PermissionRequest、SessionEnd、Notification、StopFailure、Interrupt、PreModelRequest、PostModelRequest、SubagentStart、SubagentStop 的 command 声明。每种事件必须具备真实触发、严格解码、校验、实际消费和测试。未实现事件或行为不得保留可执行 kind、空 facade 或占位策略。Hook 输入/结果、信任命令/事件、执行计划、Session facts 和 recovery 子状态 MUST 使用封闭强类型，核心导出边界不得接受或返回 any 或动态 map，未知字段或 kind 必须失败关闭。

Exec 与 Hook SHALL 共用语义一致的进程接受、并行 I/O、取消、退出观察和最终清理保证，同时分别保留审批、输出、sandbox 和结果策略；不得通过伪造模型调用或借用普通工具 grant 启动 Hook。共享进程边界不得依赖 Runtime、宿主、Provider wire、Tool result 或 Session。Skills 与 Hooks 共用文件打开骨架时 MUST 保留各自来源 authority 与既有安全语义，不得引入跨来源 fallback。

构造、getter、编码和 View MUST 保持纯内存；资源打开、运行和关闭必须使用显式生命周期。每个后台任务必须有唯一 owner 和最终 done，关闭超时不能丢弃所有权。新契约 MUST 直接更新唯一当前 codecs/fixtures，不添加内部格式版本、legacy reader 或迁移器。

#### Scenario: Reject an executable future hook
- **WHEN** 尝试暴露尚未实现的事件、async 或 updatedInput 的可执行入口但没有真实完整消费者
- **THEN** 架构或契约验证失败，不能按占位 capability 宣称支持

#### Scenario: Preserve existing consumers during reuse
- **WHEN** Exec/Hook 共用生命周期、Skills/Hooks 共用安全打开骨架
- **THEN** Exec 仍需原审批且预算/artifact/nonzero-exit 行为不变，Skills 仍保持 no-follow、来源隔离与相同 catalog/request fingerprints

#### Scenario: Construct without external resources
- **WHEN** 只构造 Hook、共享 owner 或信任请求以及读取内存投影
- **THEN** 没有文件打开、进程、网络、数据库或隐藏 goroutine

#### Scenario: Require explicit capability and lifecycle ownership
- **WHEN** 新事件进入边界，或将相同命令从同步改为异步
- **THEN** 事件、匹配、执行模式、授权、输出、反馈上限、投递及可持久化目标均须显式匹配。未知组合在执行前拒绝，不继承其他分支的正文或审批能力。实例持有不可变描述，执行与清理由显式启动的单一所有者负责

## ADDED Requirements

### Requirement: Only the implemented foreground boundary exits the P7 placeholder

子代理能力 SHALL 以实际使用的准入、预算、取消、清理及完成事实接入。控制边界只消费稳定领域值，不依赖运行时、具体服务、存储、工具实现或终端。应用负责装配，运行时驱动既有回合与原始调用提交，工具只定义可执行契约和结果，服务解释原生语义。仅已落地的子代理占位可退出例外。禁止无消费者的 fork 模式、后台协议、通用空控制接口、假执行器及兼容读取分支。

#### Scenario: Keep guards for the remaining exceptions
- **WHEN** 启用受限前台执行并更新真实消费者及边界检查
- **THEN** 子代理脱离原占位清单，其他例外和禁止反向依赖的检查保留。新增协议事实均有严格构造、解码、验证与实际消费者

#### Scenario: Enforce real bindings
- **WHEN** 尝试只给普通父线程配置四项工具，或为子线程装配写入、MCP 或普通用户入口
- **THEN** 配置不合法，不能用空执行器、默认全目录或仅在展示时隐藏工具规避检查

#### Scenario: Isolate role-specific dependencies at startup
- **WHEN** 尝试用可发出审批的配置、缺失终答投影或缺失读取执行器的资源打开子操作
- **THEN** 必须在子请求前拒绝并释放本次持有资源。只读子操作不得间接取得普通宿主、扩展、委派或命令执行入口
