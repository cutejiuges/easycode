## ADDED Requirements

### Requirement: Private child journals are excluded from user session discovery

私有子日志 SHALL 使用 Session 根下 `subagents/YYYY/MM/DD/<ThreadID>.jsonl`，只由已验证父关联访问。日期由子身份派生。普通枚举、索引、重建、最近选择、显式恢复、预览、分支和身份查找均不得把子日志作为用户会话。禁止将私有路径或正文写入普通索引。

#### Scenario: Keep continue stable
- **WHEN** 较新的子日志已完成、损坏、仍在写入或目录快照缺失
- **THEN** 重建、搜索、分页计数、忙占位和 --continue 只考虑合法普通线程，子活动本身不刷新父排序，不因子日志损坏阻止无关会话发现

#### Scenario: Reject explicit child selection
- **WHEN** 用户传入子 ID 尝试 --resume、切换、分支或跨服务选择
- **THEN** 不进入私有命名空间，不启动、不修复、不将其作为用户根或普通分支。内部恢复仍可按唯一父关联核验

#### Scenario: Separate private identity checks and ordinary discovery
- **WHEN** 新建普通线程需要排除 ID 冲突或重建普通目录时遇到私有目录
- **THEN** 冲突检查仅能核对目标是否已占用，不能加载私有内容或加入索引。普通发现和显式恢复不借私有路径兜底
