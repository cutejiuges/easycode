# provider/patch-display Specification

## Purpose

定义单文件 Patch 在普通采样期间可交付给宿主的临时进度及修改片段，明确两家原生工具输入的取值范围、分片与完成语义、资源限制和撤销规则，保证预览不改变最终解码、执行权限和原生历史。

## Requirements

### Requirement: Only advertised patch calls produce isolated draft snapshots

系统 SHALL 仅在普通采样的冻结工具目录实际声明匹配的能力、名称和输入形态时，对 Anthropic 结构化 `Edit` 或 OpenAI 自由文本 `apply_patch` 发布临时草稿。每个受跟踪的调用在本次采样内使用独立且不复用的展示序号。系统 MUST 在该调用的合法开始帧发布一次生成中快照，空输入也要发布零字节。开始帧内的初值与该次发布合并。每次更新 SHALL 是可独立替换的快照。相同路径不能合并，不按到达顺序重排正式调用。没有可展示内容时允许只报字节数，禁止猜测百分比或生成速度。

已确认的路径 MUST 是完整、非空、最多 4096 字节的 UTF-8 工作区相对路径，排除绝对路径、盘符前缀、反斜杠、NUL、空段、点段和父目录段。路径不可用时不得披露正文。可展示内容限于声明路径、拟删除和拟增加的文字片段及展示元数据。MUST NOT 透传原始参数对象、未知字段、原生标识、推理、签名或密文，不从文件、Git、其他调用或历史中补全。

#### Scenario: Interleave calls to the same path
- **WHEN** 同一采样中两份修改同一路径的调用交错送达，中间还有正文、推理和 Write
- **THEN** 只有两份 Patch 分别产生草稿，计数和片段按调用隔离，正文和推理保持原顺序，正式调用顺序不变

#### Scenario: Keep starts ordered inside a single throttle interval
- **WHEN** 同一时间点连续开始两项空输入和一项含合法初值的调用，随后第二项先产生新片段
- **THEN** 在片段到来前已交付序号 0、1、2 的生成中快照，计数依次为零、零和实际初值字节数，不丢首帧或伪造空初值

#### Scenario: Respect the delivery granularity of the selected service
- **WHEN** Messages 服务将整份 Edit 放在唯一一个增量中，或 Responses 仅在完成输入时提供全文
- **THEN** 只投影真实收到的状态，不人为拆片或延迟交接，不为预览添加 `eager_input_streaming`、额外请求字段或请求重试

#### Scenario: Exclude non-sampling and unadvertised inputs
- **WHEN** Plan Mode、主动探测、独立摘要、同名但输入形态不匹配或其他未声明调用返回看似合法的修改
- **THEN** 不发布任何草稿，不扩大工具目录，原本应拒绝的调用仍在既有边界被拒绝

#### Scenario: Do not disclose an unresolved target
- **WHEN** 修改片段先到，路径尚未闭合、越界或含不允许的前缀
- **THEN** 仅交付进度，不显示部分路径或修改片段，展示层不改写路径参与正式校验

### Requirement: Edit drafts use confirmed JSON string boundaries

Messages SHALL 按活动块只计入每个已接纳的 `partial_json` 字符串的 UTF-8 字节，不计起始块的 input 或外层事件包装。系统 SHALL 按顶层字段语义识别 `file_path`、`old_string`、`new_string`，允许任意合法字段顺序。已完整解码的换行或字符串结束确定一行，可在对象结束前展示。旧串和新串分别作为拟替换和拟写入片段，MUST NOT 声称实际文件行号、命中次数或完整文件差异。

未完成的转义、代理对或行必须等待后续输入。发现重复键、未知键、解码后的 NUL、非法值或无法可靠解释的结构时，SHALL 在构造快照前永久撤去受影响调用的路径与片段，保留可确定进度或沿既有流失败收口。完整块仍须严格解码，展示成功、截断或放弃均不能代替校验。

#### Scenario: Preview a split edit before the object closes
- **WHEN** 起始块带 input，随后增量先给旧串，再给路径，并在新串的引号转义、换行和 Unicode 代理对间拆分，最后才给出 `replace_all`
- **THEN** 只累计实际增量一次，路径确认后能在块结束前看到已确定的旧行和新行，半个转义不出现，不推断全文件替换次数

#### Scenario: Distinguish data from fields
- **WHEN** 旧串内有类似字段名的文字，新串为空，或者后续又出现等价转义名称的重复键
- **THEN** 字符串内的文字不能改变目标，合法空新串不伪造新增行，重复键导致草稿内容失效且完整调用被拒绝

#### Scenario: Bound incomplete and ineligible strings
- **WHEN** 路径已显示后在增删文字中收到 `\u0000`，或遇到极长的未知键、超长路径
- **THEN** 当帧起只保留该调用的进度，不发非法片段，不为判断超限复制整个字符串，完整解码仍在原生块结束时独立判定

### Requirement: Freeform drafts follow native input and item identity

Responses 的 HTTP 和 WebSocket 采样 SHALL 依原生 item、输出位置和输入形态核对初值与增量。已接纳的非空初值和后续增量各计一次 UTF-8 字节。空增量不重发。输入完成帧仅在此前输入为空时补入全文，否则须与现有输入完全相同。禁止按两份全文累计或把一次性输入拆成虚构生成过程。

仅在确认起始行、单个更新路径和精确的 `@@` 后才能展示有明确前缀的完整增删行。上下文、未完成行与控制标记不充当增删行。头部及前缀按原始行精确识别，禁止先去除空白。相邻展示片段之间若隔有上下文、区块头或未保留的修改行，必须标识间隔。出现第二个文件、添加、移动、删除文件或不支持的语法时 MUST 停止展示该调用的内容。输入完成、原生项完成、响应终态及适用的尾帧检查各保留原有判据。

#### Scenario: Observe a hunk across frames
- **WHEN** 初值包含半个头，后续增量跨越路径、区块头、上下文、空白修改行和多个区块，结束标记没有末尾换行
- **THEN** 合法的完整增删行可在输入结束前出现，前缀本身不进入正文，分片不产生重复行，补丁的正式解码和原生输入保持原样

#### Scenario: Keep data separate from control lines and mark gaps
- **WHEN** 区块中出现以空格开头的 `*** End Patch` 上下文、`+@@` 新增行，以及跨越上下文或下一个 `@@` 的更多修改
- **THEN** 上下文不结束补丁也不进入展示。新增行正文为 `@@`，不连续的修改带间隔提示，不合成为一段连续替换

#### Scenario: Distinguish completion from new bytes
- **WHEN** 分别收到仅在输入完成帧给出的全文、与已收内容相同的完成帧、相互冲突的完成帧或错误位置的增量
- **THEN** 前两者各计全文一次，仍须等待原生项完成。后两者按原协议失败，不能借草稿修复冲突

#### Scenario: Withdraw an invalid last line without a new byte
- **WHEN** 已显示目标和增删行，末尾停在没有 LF 的 `*** End Pat`，随后 `input.done` 携带相同全文，原生项完成帧尚未到达
- **THEN** 确认尾行不完整的当帧即撤下该调用的目标和片段，累计字节不变。相同全文的合法末行无需等量刷新，正式解码仍由原生项完成触发

#### Scenario: Withdraw a provisional success
- **WHEN** 首个区块看似可用，随后出现第二文件，或原生项合法后出现失败终态或非法 HTTP 尾帧
- **THEN** 第二文件被识别时立即撤下路径与片段，采样失败时清空进度。上述情形均不形成该采样的已提交调用，不读写目标，不为展示重试请求

### Requirement: Bounded delivery preserves the original sample

每次采样 SHALL 最多跟踪 64 份草稿。每份快照的路径与片段合计至多 8 KiB UTF-8、至多六个片段，完整序列化载荷含转义至多 64 KiB。单个采样额外长期保留的草稿文字合计不得超过 64 KiB，观察元数据合计至多 64 KiB，单次提取的原始输入暂存至多 96 KiB，未跟踪项不附带观察状态。在途副本受现有队列容量限制。截取必须保持字符边界、方向和省略提示。超出展示预算只收缩展示，不改变原生输入限制或合法调用的结果。

每项开始、首次非空进度、首个目标、首次可见的两种修改方向、首次可见省略、已展示内容失效和原生项收齐 SHALL 在相应帧处理时及时反映，单帧可合并。其余连续更新按采样节流，仅在该项下一次满足发布条件时交付最新完整快照，静默期间不强制定时刷新。禁止每片重扫累计全文、复制全部历史变更或新增无界队列。取消、失败不等待待发刷新，不能挤占终态通路。正式调用仍仅从完整原生输入严格解码。

#### Scenario: Bound work on fragmented input
- **WHEN** 相同大输入被拆成大量小帧，含超长行、大量需转义字符或多个交错调用
- **THEN** 有界更新仍可见，片段被裁剪时明确标识，扫描工作随新输入推进，单次发布成本受快照预算限制，末次收齐反映实际字节数

#### Scenario: Preserve success and failure independently of preview limits
- **WHEN** 合法 Patch 超出草稿容量，或正式输入超过 1 MiB、原生身份冲突或完整解析失败
- **THEN** 合法输入仍按完整内容处理，非法输入沿既有失败路径结束。超过跟踪上限的调用不分配草稿，仍执行原生解码与整轮调用上限检查
