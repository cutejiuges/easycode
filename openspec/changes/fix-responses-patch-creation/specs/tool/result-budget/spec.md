## ADDED Requirements

### Requirement: Rejected batches share the existing tool output budget

原生未执行反馈 SHALL 计入本轮既有调用总额、每 sample 512 KiB 和每 turn 2 MiB。按原序计每项实际模型可见 UTF-8 字节，每项最多 1 KiB，不分配 artifact，不借用未来调用的保底额度。无法完整放入预算的组不得部分交付或自动续轮。

#### Scenario: Preserve the remaining budget after correction
- **WHEN** 一次未执行反馈后同轮继续调用工具
- **THEN** 被拒各项与未执行的同批项各占一次调用额度，下一组依扣除后的余额分配，恢复与在线核算一致
