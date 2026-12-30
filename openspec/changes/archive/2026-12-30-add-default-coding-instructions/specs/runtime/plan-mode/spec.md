## MODIFIED Requirements

### Requirement: An operation keeps one immutable planning policy

工作模式与 `/effort` 的选择 SHALL 独立更新。切换模式保留已选 effort，设置或重置 effort 保留已选模式。每个新操作 SHALL 一次冻结当前模式和实际推理设置，主代理由同一选择派生默认编程指令或 Plan 规划指令、普通请求工具定义和准入。普通请求模式与指令或目录错配 MUST 在网络请求前拒绝。一个回合中的首次预检、普通采样、工具结果续采样、同轮追加、自动压缩后回到普通采样及 Stop 反馈续轮 MUST 使用同一模式、执行指令、推理设置和内置目录。默认主回合的动态声明 SHALL 受接纳时集合约束，按既有资格复核只可收缩。发送前发生收缩时，规划、请求属性与编译 MUST 使用同一份更新后的可用目录。手动压缩 SHALL 使用被接纳时冻结的选择为后续普通采样窗口预检。等待队列 SHALL 沿用当前排队和取消规则。普通模式切换不得改写、合并、隐式提交或重新排序输入。

Plan 回合中的普通采样 SHALL 使用工作区只读工具准入。会话级 Patch/Write grant 与已有 Read 证据不得解锁计划回合。用户配置并独立信任的只读、禁网 Stop 和 PreCompact 检查 SHALL 仍按既有契约运行，并且反馈不得改变模式或工具准入。现有 Session、搜索保存输出和任务清单的私有状态写入仍按各自契约进行。

#### Scenario: Keep a long planning turn read-only

- **WHEN** Plan 回合经过工具续采样、同轮输入、自动压缩或 Stop 反馈
- **THEN** 后续普通采样继续使用同一 Plan 工具许可和指令，已配对的调用与结果保持原生顺序

#### Scenario: Change effort and mode independently

- **WHEN** 用户在 Plan 内选择或重置 effort，或先改变 effort 再进入、退出 Plan
- **THEN** 下一普通操作使用两个当前选值，`/context` 的所选估算与实际请求对应，模式切换不撤销 effort，effort 控制不撤销 Plan
- **THEN** 若 effort 在 Plan 回合活动时更新，该回合所有续采样维持已捕获的模式与 effort，之后被接纳的操作使用新的 effort

#### Scenario: Exit without authorizing or starting implementation

- **WHEN** 用户在空闲的 Plan 会话中用 `/plan off` 或 `Shift+Tab` 请求回到普通模式
- **THEN** 仅更新有效模式，零新用户输入、Provider 请求、工作区修改和工具授权
- **THEN** 之后独立发送的用户输入才接纳为使用默认编程指令的普通回合，依照既有候选、grant、审批和 sandbox 规则处理工具

#### Scenario: Keep the default instructions through a long turn
- **WHEN** 默认主回合经历输入预检、工具续采样、同轮追加、自动压缩或 Stop 反馈
- **THEN** 首次和后续普通请求均使用该回合冻结的默认编程指令、内置目录和推理设置，动态声明只保留当次有效的子集。独立摘要省略模式指令，压缩后的普通请求仍带默认指令

#### Scenario: Start an approved implementation under the default policy
- **WHEN** 用户明确批准当前可实施方案，且交接成功接纳新回合
- **THEN** 交接本身不预先批准工具。原 Plan 回合记录保持不变。新回合的候选请求预检和采样都使用默认编程指令与普通目录，仍可按预算或既有输入规则拒绝该候选

#### Scenario: Keep default guidance when a shared tool becomes unavailable
- **WHEN** 同一普通操作已接纳的 MCP 声明在后续请求发送前部分或全部失效
- **THEN** 下一次采样只声明复核后有效的工具，编程指令、内置定义与推理设置不变。已发送调用按原绑定结算，不自动重放或替换
