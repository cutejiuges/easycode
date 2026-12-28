## ADDED Requirements

### Requirement: A committed MCP result is readable as bounded text

已完整保存的结果预览 SHALL 给出 ReadArtifact 和引用的读取指引，计入本次预算，不改内置声明。ReadArtifact SHALL 通过既有输入与授权边界读取当前线程已持久确认的完整 `mcp_result`。页长仍为 1 至 65536 字节，裁剪后以真实已消费字节给出下一偏移。保存的规范 JSON 作为文本分页，不把片段伪装为独立对象。读取须验证来源、所有者与完整性，禁止重启服务、递归保存和生成文件覆盖凭证。无法确认引用时返回有界错误。

#### Scenario: Read after a disconnect
- **WHEN** 工具已退出，当前线程持有已提交的长结果引用
- **THEN** 可连续读取并核对完整内容，不依赖连接，末页明确结束

#### Scenario: Reject a foreign or pending reference
- **WHEN** 引用来自另一线程、尚未确认、来源错误或内容损坏
- **THEN** 拒绝读取且不返回任何未授权正文
