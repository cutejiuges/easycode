## MODIFIED Requirements

### Requirement: Glob and Grep expose strict bounded inputs

Tool Catalog SHALL 暴露 `Glob` 与 `Grep`，分别映射到唯一当前 capability `fs.glob` 与 `fs.grep`。两者 SHALL 具有严格 JSON schema、typed constructor、strict decoder、validator、executor 和 result renderer；未知字段、尾随 JSON、空 pattern、绝对路径、路径穿越、非法 UTF-8、超限字符串或非法枚举 MUST 在文件系统 I/O 前失败。

`Glob` SHALL 接受必需的 `pattern`、可选的 workspace 相对 `path` 和可选 `limit`；默认 limit 为 100，合法范围为 1 至 1000。`Grep` SHALL 接受必需的 `pattern`，可选的相对 `path`、文件过滤 `glob`、`output_mode`、`case_insensitive`、前后 context 行数和 `limit`；默认 mode 为 `content`，默认 limit 为 250，最大为 1000，context 合法范围为 0 至 20。

两个 Provider 的 Glob 和 Grep 仅在完整原生对象的可选目录字段 `path` 解码后恰为单个 `.` 时，SHALL 与省略及空串同义，得到同一工作区根目录输入。原生历史保留原始表示，恢复时适用同一解释。此别名不得传播到内部规范值、Glob 的 pattern、Grep 的 glob 过滤器、文件名、Skill 资源或其他字段。不得修剪、清理、展开或放宽一般路径校验。`./src`、`a/./b`、`..`、空组件及原有非法路径仍被拒绝。普通 `.cache` 等合法相对路径保留原值。搜索在默认和 Plan 模式下使用相同规则。

#### Scenario: Decode valid search calls
- **WHEN** 任一 Provider 完成 schema 合法的 Glob 与 Grep 调用
- **THEN** Provider 层产生对应 capability 的强类型输入，且两家 Provider 的语义字段一致

#### Scenario: Reject unsafe search inputs
- **WHEN** 输入包含绝对 path、`..` 穿越、未知字段、非法 output mode、limit 超界或超限 pattern
- **THEN** 调用以稳定安全的英文验证错误结束，且 workspace 不被遍历

#### Scenario: Search the root without widening path handling
- **WHEN** 两家调用 Glob 或 Grep，依次省略 path、传空串、传单个点或使用等价 JSON 转义
- **THEN** 对同一工作区返回相同搜索范围和结果，不触发额外纠错。原始输入在恢复前后保持一致，实际遍历仍从已验证的工作区句柄开始

#### Scenario: Reject nearby path mistakes with a precise explanation
- **WHEN** 合法结构中 path 是含点段的子路径、含穿越段或绝对路径，或检索表达式本身无效
- **THEN** 在访问前拒绝，安全摘要区分目录、glob 与 RE2 表达式。不得自动改参或追加模型请求，不回显值
