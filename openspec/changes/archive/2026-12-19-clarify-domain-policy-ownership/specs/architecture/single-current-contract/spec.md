## ADDED Requirements

### Requirement: Hook declaration syntax is resolved before facts are shared

用户、项目和插件的命令声明 SHALL 经过同一配置语法归一化。声明身份、跨包范围校验和执行前复核 MUST 使用封闭事件和规范范围。外部工具拼写只能由配置入口解释。进程内信任载荷和持久化事实须分别满足各自的当前契约，均不得回退到配置解析。

#### Scenario: Equivalent tool spellings identify the same check
- **WHEN** 同一来源同一位置的声明仅在 `Edit`、`apply_patch` 与 `Edit|apply_patch` 之间替换
- **THEN** 规范范围、来源 revision 和声明指纹相同，单次匹配只产生一项检查，范围仅覆盖 `fs.patch`
- **THEN** 另一条不同 ID 的声明即使命中同一能力也按原顺序保留，信任和委托资格仍分别判定

#### Scenario: Invalid declarations retain their source boundaries
- **WHEN** 配置出现 `Edit|Edit`、混合通配符或用 `fs.patch` 充当配置拼写
- **THEN** 拒绝该来源，用户或项目诊断阻止部分放行，错误插件沿用插件隔离规则，失败的重载不替换活动快照

#### Scenario: A trust request cannot reinterpret a declaration
- **WHEN** 进程内声明把工具范围的数值集合换成配置字符串，或观察范围携带不属于该事件的过滤值
- **THEN** 严格解码拒绝该范围，错误目标不能通过信任或启动校验
- **THEN** 合法声明往返后保留原身份、作用范围与事件，不能从载荷取得本地文件委托资格

#### Scenario: Replay needs no active command declaration
- **WHEN** 恢复工具检查计划时当前文件已修改、移除或停用
- **THEN** 回放只核对已提交的调用、能力、事件、冻结引用、顺序与摘要，不重选命令，不执行脚本，不为工具计划增写声明或 matcher
- **THEN** 压缩和会话启动检查仍校验各自已保存的字面 matcher 与实际触发来源，不将显示文字当作规范事实

### Requirement: Hook projections cannot redefine execution authority

运行入口 SHALL 对冻结的有效声明和真实目标执行检查，沿用每事件每目标的共同匹配上限。界面 SHALL 以事件、规范范围和声明身份定位行，展示文字 MUST NOT 作为匹配、授权或回放的依据。前置工具检查的固定阻断摘要只能取自冻结的阻断引用、能力与封闭码，相同输入产生的预览字节必须一致。已提交的结果不得重新格式化。

#### Scenario: Browsing survives an activity refresh
- **WHEN** 同一事件有多项声明，用户进入某一范围后活动状态、计数或行顺序刷新
- **THEN** 仍存在的范围和详情按原身份定位，消失的行按既有规则回退，不能将操作转给原行号上的其他声明
- **THEN** 浏览筛选不改变启用集合、派发顺序或信任决定

#### Scenario: Synchronous and asynchronous checks share one limit
- **WHEN** 同一工具事件对同一能力有九条匹配，且至少一条是同步检查
- **THEN** 同步选择报告 `hook_match_limit`，不执行部分前缀，不能拆成两份独立额度
- **WHEN** 九条命中均为异步检查，交互宿主具备后台派发条件
- **THEN** 同步选择返回空且无错误，后台派发时整组跳过并记录诊断，不改变原业务决定
- **WHEN** 非交互宿主命中同一组纯异步前置工具检查
- **THEN** 保持 `hook_trust_required`，不执行命令或工具，不把同步选择为空解释为无需信任

#### Scenario: Live blocking and crash compensation keep their own outcomes
- **WHEN** 同步前置检查在线拒绝，或恢复时停在冻结计划、已完成前缀或已开始但未完成的检查
- **THEN** 分别使用实际阻断项或按已提交进度确定的引用，保留各自的状态和码。固定摘要不含命令、脚本原始输出或工作区路径
- **THEN** 不确定执行不能降为普通拒绝。已提交结果按原身份、顺序和冻结内容配对，再次恢复不重复追加或执行

### Requirement: Ordinary work mode instructions have one canonical source

同一已验证工作模式的普通采样 SHALL 从唯一确定性来源取得指令原文。上下文估算、规划指令摘要及两家 Provider 的模式字段 MUST 使用同一份字节。领域模式不得依赖请求编译或宿主，适配端不得自行维护文案或接收另一份可单独设置的模式指令。项目指令和压缩关注点仍是独立来源。默认模式一律省略模式指令与规划指令摘要字段。

#### Scenario: Compare complete ordinary requests after explicit mode selection
- **WHEN** 会话恢复后从默认模式显式重选 Plan，并与相同线程、协议、推理设置、缓存策略、稳定来源及原生历史的连续会话比较
- **THEN** 恢复和重选本身不发起采样。下一普通采样的模式字段只注入一次，OpenAI 使用 `instructions`，Anthropic 使用 `system`
- **THEN** 同一协议的完整规范请求、原生项与工具定义顺序、模式估算、来源 revision 和内容指纹一致。两家指令原文相同，项目指令保持各自的原位置和顺序

#### Scenario: Distinguish transport reuse from request identity
- **WHEN** 连续会话可在原连接上增量提交，恢复会话需重新建立连接
- **THEN** 原连接只按已确认前缀选取后缀，新连接发送完整输入且不复用旧响应身份。两条路径均保留完整的模式字段和工具声明
- **THEN** 内容等价以完整请求为准，传输封装、增量偏移与重置原因按各连接实际状态判定

#### Scenario: Preserve mode across continuation without leaking it into summaries
- **WHEN** Plan 回合经过工具、Stop 反馈或压缩后继续同一普通操作
- **THEN** 续采样保留冻结的模式和推理设置。独立摘要步骤不携带 Plan 指令，使用完整目录并禁用工具调用
- **WHEN** 用户明确批准方案并交接到新的实施操作
- **THEN** 使用默认模式和完整目录，省略模式指令和规划指令摘要字段，不继承上一 Plan 回合的七项目录
