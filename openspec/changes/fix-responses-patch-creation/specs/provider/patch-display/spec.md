## MODIFIED Requirements

### Requirement: Edit drafts use confirmed JSON string boundaries

Messages SHALL 按活动块只计入每个已接纳的 `partial_json` 字符串的 UTF-8 字节，不计起始块的 input 或外层事件包装。系统 SHALL 按顶层字段语义识别 `file_path`、`old_string`、`new_string`，允许任意合法字段顺序。已完整解码的换行或字符串结束确定一行，可在对象结束前展示。旧串和新串暂作为拟替换和拟写入片段。在创建所需的全部字段及可选开关已确定、对象闭合且校验通过前不得断言创建。明确创建后仅标识为待审新文件草稿，MUST NOT 声称实际文件行号、命中次数或完整文件差异。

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

#### Scenario: Do not guess an empty old string
- **WHEN** 新串先到，后续旧串未到、空旧串后追加 true 的 replace_all 或出现重复键
- **THEN** 不提前标记创建或成功。已知不成立时撤下目标和内容，未出现审批或文件访问

### Requirement: Freeform drafts follow native input and item identity

Responses 的 HTTP 和 WebSocket 采样 SHALL 依原生 item、输出位置和输入形态核对初值与增量。已接纳的非空初值和后续增量各计一次 UTF-8 字节。空增量不重发。输入完成帧仅在此前输入为空时补入全文，否则须与现有输入完全相同。禁止按两份全文累计或把一次性输入拆成虚构生成过程。

更新仅在确认起始行、单个更新路径和精确的 `@@` 后才能展示有明确前缀的完整增删行。添加须确认起始行和唯一合法添加路径，只展示完整的 `+` 数据行，按单文件添加规则解释为待审新文件草稿。上下文、未完成行与控制标记不充当增删行。头部及前缀按原始行精确识别，禁止先去除空白。相邻展示片段之间若隔有上下文、区块头或未保留的修改行，必须标识间隔。出现第二个文件、混合操作、移动、删除文件或不支持的语法时 MUST 停止展示该调用的内容。输入完成、原生项完成、响应终态及适用的尾帧检查各保留原有判据。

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

#### Scenario: Retire a provisional addition
- **WHEN** 有合法完整添加行后又收到第二操作、非法尾帧、同组未执行决定或本次采样结束
- **THEN** 立即撤销对应草稿，不把预览当作批准、历史修改或创建成功。完整审批始终从最终候选独立生成
