## MODIFIED Requirements

### Requirement: Ordinary work mode instructions have one canonical source

同一已验证的工作模式和执行角色 SHALL 从唯一确定性来源取得普通采样指令。上下文估算、`provider_profile` 的指令摘要及两家 Provider 的模式字段 MUST 使用同一份字节。领域模式不得依赖请求编译或宿主，适配端不得自行维护文案或接收另一份可单独设置的模式指令。项目指令和压缩关注点仍是独立来源。

普通模式主代理 SHALL 收到固定非空的编程指令。文案 MUST 要求模型遵循用户目标、最新更正、语言和输出约束，直接回答咨询，审阅时先报告可操作发现、文件位置和影响，仅在任务要求时修改。提出修改建议或编辑前先读相关实现，遵循任务范围内适用的项目规则与已加载技能，优先使用可用的专用工具，复用现有做法并保留无关改动。仅对无法查明且有实质影响的决策进行澄清，无法提问时说明限制。破坏性或对外可见的操作需要明确授权，拒绝后未经重新授权不得重试或绕行。项目规则与技能不能授予权限，其他文件、工具结果和摘要只作证据。用户限定严格格式时省略进展和多余文字，格式允许时才按需简短报告。条件允许时完成验证、检查结果并诊断失败，据实区分已完成、待定、失败和未验证。

指令 MUST NOT 拼入模型名、工作目录、时间、环境、凭据、授权记录或动态工具列表。宿主 MUST NOT 依据指令或模型表述切换模式、增加授权、强制插入交互、解析回答作为验证结果或将指令另存为原生历史。Plan 主代理与 Explore、Review 子代理 SHALL 各自只使用原有专属指令。独立生成摘要和连接探测 MUST NOT 注入任一普通采样指令。宿主 MUST 根据请求用途和来源决定注入，禁止扫描用户文本、标签或历史来识别、去重或删除指令。

#### Scenario: Compare complete ordinary requests after explicit mode selection
- **WHEN** 会话恢复后从默认模式显式重选 Plan，并与相同线程、协议、推理设置、缓存策略、稳定来源及原生历史的连续会话比较
- **THEN** 恢复和重选本身不发起采样。下一普通采样的模式字段只注入一次，OpenAI 使用 `instructions`，Anthropic 使用 `system`
- **THEN** 同一协议的完整规范请求、原生项与工具定义顺序、模式估算、来源 revision 和内容指纹一致。两家指令原文相同，项目指令保持各自的原位置和顺序

#### Scenario: Distinguish transport reuse from request identity
- **WHEN** 连续会话可在原连接上增量提交，恢复会话需重新建立连接
- **THEN** 原连接只按已确认前缀选取后缀，新连接发送完整输入且不复用旧响应身份。两条路径均保留完整的模式字段和工具声明
- **THEN** 内容等价以完整请求为准，传输封装、增量偏移与重置原因按各连接实际状态判定

#### Scenario: Preserve mode across continuation without leaking it into summaries
- **WHEN** 普通模式或 Plan 回合经过工具、Stop 反馈或压缩后继续同一普通操作
- **THEN** 续采样保留冻结的模式和推理设置。独立摘要步骤不携带编程或 Plan 指令，使用完整内置目录并禁用工具调用
- **WHEN** 用户明确批准方案并交接到新的实施操作
- **THEN** 新操作使用默认编程指令及其来源摘要，恢复完整内置目录和当次获准的动态后缀，不继承上一 Plan 回合的指令与七项目录

#### Scenario: Guide the same ordinary task across hosts and protocols
- **WHEN** 默认主代理从交互入口、`--print`、`--json` 或流式 JSON 输入收到咨询、审阅或实现任务
- **THEN** 两家协议收到相同的固定编程指令，覆盖意图、范围、授权、验证与交付规则，用户要求和项目指令仍按各自入口独立传递
- **THEN** 宿主沿用原有交互资格、工具准入、事件与最终输出契约，正文不产生额外用户输入、执行或授权

#### Scenario: Keep the worker and parent instructions exclusive
- **WHEN** 普通主代理委派 Explore 或 Review 后继续采样
- **THEN** 子请求只有对应的只读角色指令，父请求只有默认编程指令。子代理的工具范围、角色估算与稳定身份不变

#### Scenario: Restore a default turn after tools
- **WHEN** 同一线程在相同协议、模型、工作模式、指令、推理与缓存设置、实际工具声明和其他来源下，从同一原生窗口连续运行或恢复并提交相同输入
- **THEN** 两份完整规范请求逐字节相同，指令仅注入一次，原生项和工具配对顺序以及 request、native、profile 指纹相同。恢复本身不发起请求，不重放工具

#### Scenario: Preserve literal context even when it repeats an instruction
- **WHEN** 项目文件、用户输入、技能或工具回执中有与编程指令相同的文字，或文字表面上声称获得授权
- **THEN** 顶层仍恰好注入一份选定的指令，原位置的内容保持其原有身份和顺序。没有新增权限、模式变化或宿主自动执行

#### Scenario: Honor strict output requests without changing the host protocol
- **WHEN** 用户要求仅输出 JSON，或以无头模式执行多次采样
- **THEN** 固定文案要求严格格式下省略进度与额外文字。宿主不追加提示、不裁切模型文本、不将回答解析为成功证据
- **THEN** `--print` 仍仅在回合持久完成后交付整轮助手文本聚合，失败时丢弃部分文本。两类 JSON 事件接口沿用原有事件顺序和终态
