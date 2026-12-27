## MODIFIED Requirements

### Requirement: Write exposes one strict structured capability to both Providers

当前 catalog SHALL 向 Anthropic 与 OpenAI 各暴露一个名为 `Write` 的 structured facade，映射唯一共享 `fs.write`；两者 SHALL 具有相同输入语义，分别保留 tool_use/tool_result 和 function_call/function_call_output。原生 `Write` 的写入语义和名称独立保存。其他入口只有符合下列只创建条件时才可使用 `fs.write`，不得由能力反推原生工具名。

Write MUST 要求且只接受字符串 `file_path` 与 `content`。JSON bytes 和规范化参数均不得超过 1 MiB；路径为规范工作区相对路径，最多 4096 UTF-8 bytes、64 个组件，禁止绝对路径、`.`/`..`、空组件、反斜杠及控制字符。content MUST 是合法 UTF-8、无 NUL，可为空；重复字段、缺字段、null、未知字段、非法或无法无损解码的 Unicode 转义及尾随 JSON MUST 在 ready/I/O 前拒绝。

#### Scenario: Decode matching Write calls
- **WHEN** 两家完成同一合法路径和 content 的 Write 调用
- **THEN** 两者产生等价的 typed Write 输入及各自原生调用身份

#### Scenario: Reject malformed Write input
- **WHEN** 输入有重复 content、null、缺字段、额外字段、孤立代理项转义、越界路径或超出预算
- **THEN** sample 失败且不存在 Write ready、approval 或 workspace I/O

#### Scenario: Keep custom apply_patch independent
- **WHEN** OpenAI 请求一次 Write 和一次合法 Update-only apply_patch
- **THEN** 分别形成 structured Write 与 custom Patch 调用，不按名称猜测或转换 wire kind

## ADDED Requirements

### Requirement: Creation from edit tools is exclusive and lossless

系统 SHALL 从已声明的 Responses 单个 `Add File` 或 Messages `Edit` 明确创建输入导出只创建请求，绑定其真实来源。原生调用和 `fs.write` 均须在当前模式获准声明。不得依赖供应商域名、模型名称、文件扩展名或用户提示词。普通 `Write` 仍须显式提供合法路径和完整内容。

两种创建输入 MUST 同时满足各自完整原生输入上限、规范 Write 路径及规范化字节上限。已有目标即使为空、已被完整读过或持有会话授权也不得变成覆盖。目标在准备时存在或发布时被抢占均按冲突收口，保留现有对象。危险路径和不安全文件类型拒绝。复用目录层数、私有暂存、排他发布、Sync、取消和不确定结果约束。

#### Scenario: Create equivalent files using either protocol
- **WHEN** 一个合法的单文件添加与一个空旧串创建描述相同路径和最终字节
- **THEN** 二者进入相同只创建检查和完整审批，相同的已批准字节最多发布一次，各自保留原调用和原生输出类型

#### Scenario: Refuse every existing target
- **WHEN** 目标已是非空文件、空文件、目录或符号链接，或审批后有其他进程占据目标或首个缺失组件
- **THEN** 不覆盖、不合并、不跟随链接，不改变已有内容与权限，不降级为另一种写入方式

#### Scenario: Preserve normal Write semantics
- **WHEN** 单独使用结构化 Write 覆盖已有文件
- **THEN** 仍要求先前已交付的完整 Read、匹配的证据和已授权的覆盖候选，缺失时不执行
