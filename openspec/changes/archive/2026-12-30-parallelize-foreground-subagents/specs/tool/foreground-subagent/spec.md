## MODIFIED Requirements

### Requirement: A single synchronous call delegates a bounded read-only task

普通父模型在交互、一次性 headless 和 stream-json 中 SHALL 以 Messages 的 `Agent` 或 Responses 的 `run_agent` 调用同一 `agent.run`。每项在前台等待并在原调用位置只交付一次。说明须引导把两个相互独立、各自完整的任务放在同一回复的相邻调用，依赖前一项结果的任务在后续采样发起。相邻项在名额、预算和执行条件允许时可同时请求当前服务。说明不得承诺一定并行或暗示跨任务共享工作区快照。说明须披露额外模型请求、显式任务、同服务和只读边界，并提示复杂调查提供自足的问题、范围、已知线索与期望证据。已知位置的简单查找优先直接读取。不得依靠提醒文字替代权限校验，也不因任务缺少某个词而拒绝合法参数。不得声明后台、等待、管理或恢复工具。

#### Scenario: Explore follows a code path
- **WHEN** 模型明确指定 Explore 的追踪入口
- **THEN** 角色指令要求按实际读取报告工作区相对路径、位置及依据，区分未发现、未读取与超出范围。父模型收到本次有界结论

#### Scenario: Review has no implicit diff
- **WHEN** Review 指明文件但没有提供修改内容
- **THEN** 角色指令要求按实际影响列出可核实问题、触发条件与位置，说明证据不足或未发现问题的范围。禁止自行执行 Git 或测试，不得将已有问题归因于未提供的修改

#### Scenario: Give independent tasks without another tool
- **WHEN** 两家协议的普通父模型分别查询可用工具
- **THEN** 两者都能发现同批独立委派的使用方式。每项仍只接受 description、subagent_type、prompt，无并发开关、任务 ID、后台参数或额外工具。并发状态不进入目录或缓存身份

#### Scenario: Keep siblings independent
- **WHEN** 两个相同角色、简述甚至任务正文相同的合法调用有各自的调用身份
- **THEN** 每个调用均只接收自己的结论，不能凭文字合并去重或推断依赖。两者均不得读取对方的历史、读取证据、产物或工具权限
