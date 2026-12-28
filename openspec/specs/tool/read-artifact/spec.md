# tool/read-artifact Specification

## Purpose

定义双 Provider 共用的命令输出范围读取能力，通过当前会话已提交引用恢复被模型预览省略的内容，并确保范围、授权、字节编码和结果持久化有明确边界，不扩大工作区文件权限。

## Requirements

### Requirement: Artifact reads have a strict executable facade

两家 Provider SHALL 暴露 structured ReadArtifact，映射 artifact.read。输入只允许必需 artifact_id、可选 offset（默认 0）及 limit（默认 65,536，范围 1..65,536），后两者为无符号整数字节数。未知、重复、null、负数、溢出、非整数和尾随 JSON MUST 在 I/O 前拒绝。完整 ready durable 后才执行；catalog 声明能力前 MUST 具备双 Provider 编译、stream 归并、native restore、policy、executor、result codec 与 golden。

#### Scenario: Decode defaults identically
- **WHEN** 两家 Provider 完成仅带合法 artifact_id 的调用
- **THEN** typed input 的 offset 为 0、limit 为 65,536，wire 保留各自原生 call ID

#### Scenario: Reject malformed input
- **WHEN** 输入使用 null、重复 offset、未知 path 或大于 65,536 的 limit
- **THEN** 返回安全英文输入错误，零文件读取和零副作用

### Requirement: Artifact authorization is confined to committed thread references

系统 SHALL 仅允许读取当前 thread 已验证 durable result 中的 descriptor，调用方不得指定任意路径或其他 thread。未知和未授权 ID MUST 返回相同 unauthorized 语义。ReadArtifact SHALL 作为 parallel_read 遵守既有 ledger 和 ordered results，不产生 workspace ReadObservation 或任何 Write 覆盖证据。

#### Scenario: Reject a reference from another thread
- **WHEN** 模型传入另一个 thread 实际存在的 artifact ID
- **THEN** 返回 unauthorized，不读取其正文、不暴露路径或存在性

#### Scenario: Do not grant workspace writes
- **WHEN** 模型读取了包含某文件文本的命令输出
- **THEN** 后续 Write 覆盖仍需独立的 workspace Read 证据

### Requirement: Range results are bounded and preserve byte progress

回读 SHALL 返回实际 offset、next_offset、stored EOF、source_complete 与有界正文。offset 大于保存长度 MUST 返回 invalid_range，等于长度返回空 EOF；offset 位于有效 UTF-8 字符内部 MUST 拒绝。页尾不得切断有效字符，limit 不足以容纳下一个字符时 MUST 返回 invalid_range 和最小所需 limit；无效原始字节 SHALL 稳定转义为 \xHH。完整模型结果 MUST 不超过 256 KiB，转义扩大时减少实际消费 bytes，next_offset 必须准确且非 EOF 成功页必须前进。读取结果不得再次生成 artifact。

#### Scenario: Read a partial artifact to stored end
- **WHEN** 页到达 partial 对象保存末尾
- **THEN** stored EOF 为 true、source_complete 为 false，不声称原输出完整

#### Scenario: Preserve multibyte boundaries
- **WHEN** UTF-8 多字节字符位于页边界或 limit 小于其长度
- **THEN** 系统返回完整字符边界内的页或明确 invalid_range，连续成功页无重复/丢字节或零进度循环

#### Scenario: Bound binary expansion
- **WHEN** 页含大量无效字节和终端控制序列
- **THEN** 模型结果转义且不超 256 KiB，next_offset 对应真实消费原始 bytes，TUI 使用安全显示副本

ReadArtifact SHALL 支持当前 thread 已授权的 search_result，并将采集覆盖与保存 EOF 分别报告。页头、转义和范围字段 MUST 计入实际 allowance；从已取得的有界 raw window 渲染时即计算真实 next_offset，不得先冻结游标再裁短正文。若额度不能形成非 EOF 前进页，返回有界 result_budget_exceeded。不得为预算重新读取文件或生成递归 artifact/Write 观察。

#### Scenario: Page under reduced allowance
- **WHEN** 输入 limit 为 64 KiB 但分配额度较小且正文存在转义放大
- **THEN** 成功页不超 allowance 且 next_offset 等于真实消费 bytes，后续页不重复或跳过；无法前进则明确预算错误

### Requirement: Artifact read results restore without file access

成功、缺失、损坏、拒绝与取消结果 SHALL 保存冻结 preview 和 typed metadata。恢复 MUST 遵守现有 at-most-once 补偿，不重新读取对象；结果已经 durable 时，补齐原生 output 必须逐字节等价。

#### Scenario: Restore after deleting an object
- **WHEN** ReadArtifact result 已 durable、native output 未提交，而对象随后被删除
- **THEN** resume 从冻结结果补齐同一 Provider call output，后续 canonical request 与 fingerprint 不受删除影响

### Requirement: A committed MCP result is readable as bounded text

已完整保存的结果预览 SHALL 给出 ReadArtifact 和引用的读取指引，计入本次预算，不改内置声明。ReadArtifact SHALL 通过既有输入与授权边界读取当前线程已持久确认的完整 `mcp_result`。页长仍为 1 至 65536 字节，裁剪后以真实已消费字节给出下一偏移。保存的规范 JSON 作为文本分页，不把片段伪装为独立对象。读取须验证来源、所有者与完整性，禁止重启服务、递归保存和生成文件覆盖凭证。无法确认引用时返回有界错误。

#### Scenario: Read after a disconnect
- **WHEN** 工具已退出，当前线程持有已提交的长结果引用
- **THEN** 可连续读取并核对完整内容，不依赖连接，末页明确结束

#### Scenario: Reject a foreign or pending reference
- **WHEN** 引用来自另一线程、尚未确认、来源错误或内容损坏
- **THEN** 拒绝读取且不返回任何未授权正文
