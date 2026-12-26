## MODIFIED Requirements

### Requirement: Candidate search and selection are deterministic

命令与 Skill 的名称匹配 SHALL 使用 ASCII 大小写无关查询，按完全匹配、前缀匹配、名称子序列、说明子串依次排序；只保留命中项。同一等级 SHALL 按内置命令优先、规范名称 ASCII 升序、来源身份升序稳定排序。空查询 SHALL 依相同类别及名称/来源次序提供全部候选。不使用时间、随机值、文件枚举顺序、历史调用次数或远端结果排序。

↑/↓ SHALL 在当前匹配列表循环选择；当编辑后的完整首词新近精确命中小写 `/changes`、`/context`、`/diff`、`/status`、`/usage`、`/clear` 或 `/new`，对应内置命令已启用且光标在名称末尾，SHALL 将高亮移至该内置项。其他查询变化中仍命中的选择 SHALL 按稳定候选身份保留，否则选首项。目录或编辑目标改变时 SHALL 重新验证选择。无匹配项 SHALL 关闭候选，不吞掉普通 Enter、上下键或 Esc。

从候选提交 `/context` 失败、拒绝或接纳前撤销时 SHALL 恢复补全前原稿和光标，沿用面板返回后的候选抑制规则，允许 Tab 重开。成功消费输入后，全新输入同名命令仍按当前词重新匹配。

#### Scenario: Prefer a precise command name
- **WHEN** 查询与一个名称完全匹配，同时与其他名称前缀或说明命中
- **THEN** 完全匹配排第一，重复同样输入获得相同列表顺序

#### Scenario: Preserve a selected source under filtering
- **WHEN** 用户选择一个候选后继续输入，所选身份仍在结果中，未触发上述精确命中条件
- **THEN** 选择保持该候选；不再命中时选择新的首项

#### Scenario: Ignore discovery enumeration order
- **WHEN** 同一合法冻结目录以不同条目枚举顺序注入两个 TUI
- **THEN** 相同查询的候选、选择顺序和展示完全一致

#### Scenario: Align exact matches with the visible action
- **WHEN** 同时存在 `/status` 与合法的 `/status-report` 技能，用户在 `/sta` 高亮后者并继续输入至精确的 `/status`
- **THEN** 高亮移至 status，直接 Enter 打开状态面板。若用户在精确命中后主动移至 status-report 再按 Enter，则只填入所选技能，不执行查询或技能

#### Scenario: Align a newly typed fresh session command without overriding a later choice
- **WHEN** 用户逐字输入至精确的 `/new`，另有名称仍匹配的 `/new-feature` 技能
- **THEN** 此刻高亮内置 new。若随后主动改选 new-feature 再按 Enter，只填入技能，当前会话保持原状

#### Scenario: Select the exact local review command

- **WHEN** 已高亮其他仍匹配的候选，用户刚输入完整小写 `/changes` 且光标在名称末尾
- **THEN** 可见高亮移到该内置命令，之后仍可手动改选

#### Scenario: Align a typed diff command while preserving a deliberate later selection

- **WHEN** 用户高亮仍匹配的 `/diff-tool` 后将首词补足为小写 `/diff`，光标停在词尾
- **THEN** 选中内置项。随后主动改选 `/diff-tool` 再按 Enter 只填入技能，不启动审阅或加载技能

#### Scenario: Inspect context without accidentally compacting
- **WHEN** 用户逐字输入完整小写 `/context` 且光标位于词尾，先前高亮的 `/compact` 说明仍含匹配词
- **THEN** 高亮移至内置 `/context`，直接按 Enter 仅发起一次上下文查询，不请求压缩或提交模型输入
- **THEN** 若在完整命中后主动改选其他可见项再按 Enter，则遵循该项既有提交规则，不强制切回 `/context`

#### Scenario: Restore a prefix without arming compaction
- **WHEN** 用户在 `/co` 上手动选中 `/context` 后提交，查询在接纳前被取消或拒绝
- **THEN** 恢复 `/co` 和原光标，不自动重开 `/compact` 候选，Tab 可以重新打开列表
