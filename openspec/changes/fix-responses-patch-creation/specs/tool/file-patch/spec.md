## MODIFIED Requirements

### Requirement: One patch capability has Provider-native facades

当前 Tool Catalog SHALL 增加唯一共享 capability `fs.patch`。Anthropic facade MUST 名为 `Edit` 并使用 strict structured JSON，至少包含 `file_path`、`old_string`、`new_string` 与可选 `replace_all`；OpenAI facade MUST 名为 `apply_patch` 并使用 custom freeform input。两个 facade SHALL 具有稳定描述、wire kind、canonical definition bytes和确定 fingerprint，其中既有文件的更新路由到同一 typed patch plan 与真实 executor。仅当同一冻结目录也具备完整 `fs.write` 能力时，这两个入口才可以按 tool/file-write 的封闭条件提出只创建请求。

Catalog 只有在对应 Provider 的 request compiler、stream reducer、native persistence/restore、result codec、policy、approval presenter、executor 和 golden 全部存在时才能暴露该 facade。动态 invocation、approval、workspace绝对路径、base evidence、diff 和临时权限状态不得进入稳定 schema bytes或fingerprint。

#### Scenario: Compile both patch facades
- **WHEN** 使用相同已实现能力构造 Catalog snapshot
- **THEN** Anthropic view 包含 structured `Edit`，OpenAI view 包含 custom freeform `apply_patch`
- **THEN** 两次构造的 facade 顺序、canonical bytes和fingerprint完全相同

#### Scenario: Reject an incomplete patch registration
- **WHEN** 任一 facade 缺少 decoder、policy、executor、result codec或presenter
- **THEN** Catalog 构造失败且两家请求都不会声明半成品 patch 工具

### Requirement: Provider inputs strict-decode to one immutable existing-file plan

一个 `fs.patch` invocation SHALL 恰好修改一个 workspace 内已经存在的常规 UTF-8 文件。共享 typed plan MUST 保存规范化 workspace 相对路径和至少一个有序 replacement；不得接受绝对逃逸、`.`/`..` traversal、NUL、空修改、重复/重叠 replacement、创建、删除、移动、权限修改、二进制内容或超过 1 MiB 的工具输入。

已有文件的 Anthropic `Edit` SHALL 要求非空 `old_string`；`replace_all=false` 时 old string 在 base 文件中必须恰好匹配一次，`replace_all=true` 时必须至少匹配一次。已有文件的 OpenAI freeform input SHALL 严格使用 `*** Begin Patch`、单个 `*** Update File:`、一个或多个非空 `@@` update hunks和 `*** End Patch`；Delete/Move、多个文件、尾随非空内容、模糊匹配和未消费内容 MUST 被拒绝。

单个 `Add File` 或明确空旧串创建只按 tool/file-write 生成排他新建请求，MUST NOT 作为 replacement。可完整分类的纠错输入仅按 tool/invocation-loop 返回未执行反馈，不生成可执行计划。

Provider delta 只能更新无副作用 staging/draft。只有原生 item 完成、输入完整、strict parser消费全部输入且共享 plan验证成功后才能形成 ready call；任何 partial、未知 facade、重复 call ID或超限输入都必须使 sample 失败，且不得读取或写入文件。

#### Scenario: Decode an Anthropic Edit
- **WHEN** 完成的 `Edit` tool_use 提供合法路径、非空 old string、有效 new string 和 replace_all，并且同组均合法
- **THEN** reducer 产生一个 `fs.patch` typed ready call并保留原 Provider call ID

#### Scenario: Decode an OpenAI update patch
- **WHEN** custom `apply_patch` call 完成一个单文件、完整且无尾随内容的 Update File patch
- **THEN** reducer 产生等价的有序 typed replacement plan

#### Scenario: Reject unsupported patch operations
- **WHEN** freeform patch 尝试 Delete File、Move to、添加后更新或修改多个文件
- **THEN** sample以stream protocol failure结束且没有ready fact、approval或文件I/O

#### Scenario: Prevent implicit file creation from an update
- **WHEN** 已有文件更新语法指定不存在的目标，或出现只有新增行且无法匹配旧内容的更新块
- **THEN** 不猜测创建，不改用命令或整文件覆盖。前者按现有候选检查失败，后者仅在完整符合纠错条件时反馈给模型
