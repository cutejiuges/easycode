# context/fork-summary Specification

## Purpose

让交互用户在保留源服务有效窗口的前提下，为另一协议准备一份可逐字审阅的历史参考。定义摘要的可靠来源、显式生成、两侧预算、失败归属及正文在授权前后的可见范围。

## Requirements

### Requirement: The latest verified conversation decides whether a summary can be reused

在相同规范创建目录、当前健康空闲实例已有至少一条已提交真实用户输入、目标为另一个 Provider family 的已冻结命名项时，系统 SHALL 在分支许可内完整验证源已确认范围、原生恢复证据及实际服务。恢复义务未收口、来源无法验证或目标无效时不得继续。来源错误不得被当成缺少摘要。

仅当最近成功安装的手动或自动 checkpoint 已覆盖所有真实对话增量时，MUST 直接取其经过源协议严格验证的唯一最终正文。核对该 checkpoint 覆盖的原生提交位置和整个已提交后缀。仅属于该 checkpoint 的合法 `SessionStart(compact)` 原生补充不构成新增对话，明确提示该补充留在源端。改名、检查收尾、失败压缩与独立分支摘要的记账事实也不使对话变旧。后续真实输入、模型样本、工具结果、Stop 反馈或已交付的异步上下文等普通原生提交一律使旧摘要失效。禁止只比对 JSONL 尾序号、最后一个压缩操作是否成功或当前可见转录。

复用 SHALL 零生成、零新增计量、零压缩检查，仍须审阅授权。已有导入起点本身不视为本线程真实输入或本地成功 checkpoint。仅在没有覆盖当前对话的 checkpoint 时仅可进入源端生成确认，不能拼接旧摘要与后续原始消息、从其他日志取摘要或复用已撤销的临时正文。本文件内原生派生继承的完整 checkpoint 与本地成功安装的 checkpoint 按同一规则核对。 覆盖已成立但无法唯一确定可转移正文时停止，保留合法源历史，不触发生成。

#### Scenario: Reuse after metadata and a checkpoint supplement

- **WHEN** 源的成功 checkpoint 后只有其已验证的 compact 补充、改名和后台结算
- **THEN** 立即进入审阅，正文等于该次已验证的唯一最终正文，指出未转移的补充，未重复请求或把任务包装附在末尾

#### Scenario: Reuse an inherited checkpoint locally

- **WHEN** 成功 `/compact` 后立即 `/branch`，普通子分支无新的对话增量且原日志已移走，此时请求跨协议交接
- **THEN** 仅从子分支经验证的本地前缀取摘要，无新生成，仍须本次全文审阅和独立授权

#### Scenario: Include the latest correction

- **WHEN** 自动压缩后提交了新的用户纠正，旧摘要仍可在完整历史中查看
- **THEN** 旧摘要不可直接授权，用户明确确认后生成请求使用当前完整有效窗口，纠正只作为源原生历史参加一次

#### Scenario: Reject a corrupt or empty source

- **WHEN** 最近 checkpoint 的原生证据不匹配，或目标摘要分支尚无真实用户输入便尝试再次转移
- **THEN** 前者按源损坏处理，后者拒绝空来源。均不重新生成来掩盖问题，不创建目标

### Requirement: A transfer selects only the final answer from verified native evidence

源 Provider SHALL 对独立生成和复用使用同一条原生选文规则。实时请求必须先确认流的完整成功终态。复用须先验证原有 checkpoint、生成与保存包装相符，再从已保存的原生生成选文。不要求补造未持久化的流元数据，不直接使用用于展示的合并文本。不得更改普通采样、安装压缩的历史解释或原生证据。

- Responses 的实时终态必须为匹配创建身份的 `response.completed`，各项完整闭合，status 若存在须为 completed，error 和 incomplete_details 只允许缺席或 null。仅允许原生 reasoning 与 assistant message，消息 status 如提供也必须为 completed，内容只允许 output_text。排除 reasoning、commentary 和 partial_answer。剩余须恰有一条 final_answer 或一条无 phase 的消息。未知 phase、多个候选、工具、拒答均失败关闭。按该条消息的原顺序连接全部文本段。
- Messages 要求完整的 `end_turn`，仅允许 text、thinking 与 redacted_thinking，按序取且只取 text。两方选文结果必须符合本规格的非空白正文约束。不以分隔符、标记、字面错误提示或最后一个片段判定成功。

#### Scenario: Exclude progress even on a reused checkpoint

- **WHEN** Responses 的原生生成依次含进度、局部回答和一条分两段的最终回答，现有本地压缩展示包含进度
- **THEN** 复用与同内容的实时生成均只以最终两段的原始拼接值审阅、计算哈希并编码目标。已安装窗口及本地展示不变

#### Scenario: Ambiguous or contradictory evidence cannot cross services

- **WHEN** 已验证的本地 checkpoint 含两个终答或未标阶段与终答混合，或实时完成帧携带非空错误、未完成状态或未闭合消息
- **THEN** 均不产生候选。前者不报源损坏、不隐式调用生成。后者按无可信完成证据的失败收口，零目标请求

#### Scenario: A single unphased answer retains its original bytes

- **WHEN** Responses 只有一个无阶段的助手文本，或 Messages 在两个 text 块间含私有思考，文本带有换行和首尾空格
- **THEN** 保留有效文本段原顺序与空白，不附加分隔符、思考或签名

### Requirement: One separately confirmed generation leaves the source window intact

获得本次源端生成授权后，源 SHALL 以独立身份冻结源模型、协议、推理策略、工具目录、已加载指令及 Skill、源缓存策略与完整有效原生历史。使用当前摘要请求指示，无用户自定义重点。只允许按 `extension/pre-compact-hooks` 追加本次已授权的重点。请求必须禁止工具选择，响应出现工具调用、非正常完成、无可用可见正文或非法原生结构时拒绝。网络阶段以 120 秒和更早的上层取消为限。由同一流所有者在接收帧时裁决网络期限与终态先后。期限已到且尚未接纳终态时不得再用迟到帧确认完成。已接纳的终态按其实际归并和计量结果分类，随后正文校验、排空或清理期间到达的网络期限不得追改为超时。用户取消与持久提交仍按 `session/jsonl-store` 单独裁决。沿用源端真实摘要输出上限、推理约束、请求编码上限及基础和最终预算预检。仅允许现有发送前协议握手回退，发送后不重放，不换模型、服务或转移方式。

源侧 SHALL 按 `session/jsonl-store` 持久收口实际操作，按 `provider/usage-accounting` 记账。生成结果仅供本次审阅，不建立 checkpoint 或压缩历史行。不要求比源窗口更短。成功、失败、取消或放弃正文均不得改变源原生序列、有效窗口、任务、历史锚点、权限、普通用量、已安装摘要计量、缓存成功基线、自动压缩抑制或待审计划。真实请求引起的瞬态连接失效遵循既有传输规则。不得触发 PostCompact、SessionStart(compact)、普通 turn、模型工具或自动续写。

#### Scenario: A short conversation can transfer

- **WHEN** 源只完成一条很短的对话，独立摘要比原文长但双方实际预算均允许，用户在看到摘要后取消
- **THEN** 不以未缩减拒绝该生成。源只保留必要操作、检查和计量事实，无新 checkpoint 或持久摘要正文。源可继续原窗口，目标零请求、零分支

#### Scenario: Fail a bounded request before disclosure

- **WHEN** 初始摘要请求超预算、前置重点使最终请求超预算，或 Anthropic thinking 预算不小于摘要输出上限
- **THEN** 均无模型请求。基础预检失败零生成记录和检查，已接纳的检查后失败只按真实前缀收口，不能降低推理策略或忽略重点

#### Scenario: Avoid a second attempt across transports

- **WHEN** OpenAI 发送前握手按既有条件回退，随后 SSE 断线，或 Messages 返回工具调用
- **THEN** 总共至多一次已发送生成、一次前置门禁，零工具执行。清理后报告真实失败，无可授权候选

#### Scenario: A network deadline elapses while draining a completed stream

- **WHEN** 可信完成帧已接纳，正文为空白，排空被阻塞至网络期限到达。另一请求在完成帧接纳前已到网络期限
- **THEN** 前者以 compaction_invalid_response 和 observed 收口。后者以 compaction_timeout 和 unavailable 收口，不采信迟到帧。均等待真实清理，不交付候选

### Requirement: Only exact approved text may seed a destination

候选 MUST 是源端严格校验的非空白 UTF-8 最终正文，最多 256 KiB。逐字保留换行、空白和 Unicode，不用原生响应、推理块、任务包装、自动继续指示、源侧补充或统一语义消息替代。生成或复用都必须将同一不可变正文、来源操作、源最终见证、完整目标及候选身份绑定到一次本地审阅。生成正文在授权前只存在于本次进程的受限候选和审阅视图，复用不新增副本到源存储。正文不得进入普通事件、输入历史、Hook 观察、临时文件、Catalog、错误或诊断。取消、失败、过期、退出后释放持有，重启不复活决定。已获准且实际保存的目标正文按目标的原生历史和本地历史详情规则处理。

目标 SHALL 在本地以目标的规范原生包装和目标初始配置、实际工作区指令、目录与普通输出预留检查完整初始窗口，纳入编码、记录及批次限制。按目标普通输入候选的原生编码和预算，在内存中验证带一条最短非空 ASCII 文本 `x` 的窗口。不得创建真实输入、推进修订、触发检查或把测算文本写入摘要、历史或稳定指纹。已配置上限而估算不足以判断、不可编码或无法容纳该最小候选时拒绝创建，不截断、不偷偷重写或再摘要。未配置窗口须明确容量未知，仍执行编码和大小检查，不保证服务可接受。实际输入及适用的 resume 上下文另按普通预算预检。首次发送前必须有真实用户操作，目标服务拒绝时不得改投其他服务或删除历史重试。

#### Scenario: The target has less room

- **WHEN** 源生成成功，目标有效输入上限不足以容纳初始窗口、恰被占满或仅剩不足以编码最短输入的一个 token
- **THEN** 保留源的真实结算，说明目标预算不足，零目标请求与发布。即使源可重新生成，也不自动重试

#### Scenario: Exactly enough room for the shortest input

- **WHEN** 初始摘要与最短输入的完整候选恰好等于目标有效输入上限
- **THEN** 通过预算检查，首次真实输入仍须重新预检

#### Scenario: Reject hidden payloads

- **WHEN** 两家协议的源摘要生成同时包含可见文本和协议私有推理，源 checkpoint 还带有任务状态
- **THEN** 只允许可见生成文本作为可转移正文。目标模型可见的历史资料限该文本及已说明的固定参考包装，不包含源任务段、推理或执行事实。目标自己的常规项目上下文独立适用

#### Scenario: Recheck the first real input

- **WHEN** 目标未配置窗口或首次用户输入带附件，完整输入超过有效限制
- **THEN** 前者明确容量未配置，后者按普通提交规则返还未提交输入，不使用初始摘要虚构可再压缩的普通历史
