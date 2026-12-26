## MODIFIED Requirements

### Requirement: Titles use strict thread-local journal facts

唯一当前 Session 词汇 SHALL 包含 `session_title_updated`，payload 恰含必需规范 `title`。根线程每次改名 SHALL 在唯一初始 metadata batch 之后以一个单条 batch 追加。分支每次改名 SHALL 在本线程已验证的 `thread_forked` 或 `thread_summary_forked` 之后以同样的单条 batch 追加。`turn_id` 和 `parent_thread_id` MUST 缺省，显式空字符串也不合法。已提交标题 batch MUST 位于完整活动操作之间，不得穿插在活动 turn、压缩、独立分支摘要生成、工具 ledger、Hook 或恢复补偿的未闭合前缀中。加载与回放 SHALL 拒绝未知/重复/缺失/null 字段、非规范标题或非法位置，在恢复 repair、补偿或 Provider 连接之前返回安全错误。

根线程没有已提交标题时 SHALL 显示未命名。分支 SHALL 使用其创建边界中的必填规范标题初始化本线程标题。`thread_summary_forked` 的创建标题固定为 `Summary branch`，不沿用源标题，也不从摘要正文、配置名或模型名推断。对任一线程，存在已提交的本线程改名时，最大序号的改名 SHALL 成为当前值。继承前缀中的标题事实仅用于验证原记录，禁止作为本线程标题的回退。合法 EOF 半行或未完成尾 batch 遵循已有 committed 前缀与显式 repair 契约。现有 envelope、初始 metadata 和其他 record 编码继续适用。标题仅供宿主投影和发现，不参与 Provider 原生 item、请求或 cache fingerprint，不作为 transcript 消息、工具/Hook 输入、诊断正文或遥测。

#### Scenario: Read the latest complete title after interruption

- **WHEN** journal 有两次完整命名，末尾第三次命名为尚未完整提交的半行
- **THEN** 只读验证返回第二个标题且保留全部原 bytes，正式恢复按现有流程校验后才可修复尾部

#### Scenario: Reject a misplaced committed title before repair

- **WHEN** 一个完整且 checksum 正确的标题 batch 位于活动 turn 或压缩内，末尾另有可修复半行
- **THEN** 校验失败，全部原 bytes 保留，无模型请求、repair 或恢复补偿

#### Scenario: Reject a complete line claiming an impossible title batch

- **WHEN** EOF 前一条换行终止且 checksum 正确的标题记录宣称 `batch_size` 大于 1，或携带 `turn_id` / `parent_thread_id` 字段，即使值为空字符串
- **THEN** 加载报告损坏并保留全部 bytes，不能把该行判断为可修复的未完成 batch

#### Scenario: Continue the original native conversation after rename

- **WHEN** 用户重命名并恢复任一 Provider 的会话，然后提交同一后续输入
- **THEN** 会话身份保持一致，同一 transport 形态下的完整 canonical request、原生 item 顺序和 cache fingerprint 与相同对话未改名时等价，OpenAI WebSocket 恢复仍遵循新连接完整请求规则

#### Scenario: Use only titles belonging to the current branch
- **WHEN** 父线程有已提交标题，子线程携带用户提供或创建时派生的标题，且创建后没有已提交改名
- **THEN** 子线程显示其自身已保存的创建标题。父线程后来改名不改变分支标题，分支后续已提交改名优先于其创建标题，并在恢复及索引重建时保持相同

#### Scenario: 在摘要分支首轮前改名

- **WHEN** 源线程已有标题，用户进入获准的摘要分支，在第一条真实输入前先提交 `Summary branch`，再提交有效的新标题
- **THEN** 同名请求不追加记录。新标题在本地第 2 条记录成功同步后生效。重建目录、预览和恢复均使用新标题，源标题不变，目标请求与未改名时等价
