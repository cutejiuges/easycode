## MODIFIED Requirements

### Requirement: Both possible post events are reviewed before mutation

以下计划、事前信任与分支跳过规则适用于同步项。系统 SHALL 在同步 Pre 门禁通过后、候选准备和普通批准之前冻结同调用两个可能后置分支，按 PostToolUse、PostToolUseFailure 及各自来源/配置顺序完成独立信任。仅保存有匹配的分支；每分支在同步异步分流前最多 8 项。同一命令的跨事件信任 MUST NOT 复用，任一匹配分支未信任、被拒绝或取消均不得进入原工具执行。

已验证的 durable 准入/原结果 SHALL 确定唯一 success/failure/none 选择，只允许与选择一致的事件运行；另一分支不得产生 finished、模型提示或执行统计。success/failure 对应事件未配置但存在另一分支时 SHALL 保留选择、固定 skipped/hook_event_unmatched，无 Hook started/finished/反馈，processed/unstarted_from=0，不要求存在未运行后缀；turn 取消仍由外层取消流程处理。none 不借用任何分支，同样无运行与反馈。无任何匹配保持既有无 Post 路径。headless 匹配任一同步或异步后置分支 SHALL 返回 hook_trust_required，零脚本与目标副作用。

#### Scenario: Trust two mutually exclusive possibilities
- **WHEN** 同一次 Write 匹配成功和失败声明且两者已分别信任
- **THEN** 执行前冻结完整计划，结果确定后最多运行一个分支，不重复预留或关闭调用

#### Scenario: Refuse an untrusted failure handler before changing a file
- **WHEN** 成功分支已信任但失败分支未获授权，或 headless 无交互信任
- **THEN** 工具不进入候选或执行，没有文件修改和事后授权请求

#### Scenario: Skip an unmatched selected event
- **WHEN** 只配置失败分支而工具执行成功
- **THEN** 后置明确 skipped/hook_event_unmatched，零失败进程、零反馈，释放唯一预留

异步项 SHALL 只使用事先获得的相应信任及真实准入和确定结果。同步计划未配置时仍按真实结果选择分支，不伪造同步计划。预审未授权不向交互用户追问或阻塞原调用。

#### Scenario: Run a pre-reviewed background failure diagnosis
- **WHEN** 只有已预审的异步失败声明，调用完成真实准入并得到确定 error
- **THEN** 可以观察失败，既无同步 Post 计划和预留，也不进入成功分支

### Requirement: Failure feedback is explicit complete and independent of the original error

同步失败事件 SHALL 默认 feedback=none；仅 model 且该精确事件/来源/策略已获执行前信任时，允许把严格 additionalContext 作为原调用的冻结工具数据发送给 Provider 并保存 Session。exit 0 仅接受空白、严格空对象，或唯一 hookSpecificOutput，其中 hookEventName=PostToolUseFailure、additionalContext 为非空无 NUL UTF-8 且最多 4 KiB。正文必须完整通过实际编码、身份与共享预算验证，不截断。

none 的非空正文 SHALL hook_feedback_not_allowed；错事件、未知/重复字段、null、尾随值、decision/continue/permissionDecision/改写/async SHALL hook_output_invalid；普通非零退出包括 2 SHALL hook_exit_failed。原 stdout/stderr 与被拒正文 MUST NOT 进入 Session、模型、错误、snapshot、diagnostic 或 artifact。检查普通错误不改变原错误、不制造额外工具调用，不提升反馈为 system/developer 或用户输入。

同步执行 SHALL 沿用现有只读/禁网沙箱、最小环境和进程 owner，单项默认 5 秒/最大 30 秒，与同步 Pre 和 PermissionRequest 共用每调用 30 秒执行预算；输出各 16 KiB。取消/超时等待 owned 资源清理，shutdown 超时不释放 lease 或接收下一 turn；不支持安全 adapter 的平台失败关闭。

#### Scenario: Deliver project advice while retaining the tool failure
- **WHEN** 已信任 model 失败检查返回合法 additionalContext
- **THEN** 仅正文和安全来源按原调用输出配对提交，两家 Provider 仍看到相同原错误，不自动重试

#### Scenario: Keep failure checks private by default
- **WHEN** none 检查输出带合成 secret 的 additionalContext、普通 stdout 或 stderr
- **THEN** 只保存安全统计与分类，所有未授权正文不进入持久化或展示

#### Scenario: Do not turn a hook error into a new tool failure
- **WHEN** 失败检查自身 exit 2、超时或输出非法，且 cleanup 已确认
- **THEN** 保留原工具错误和独立检查错误，不递归运行失败 Hook，后续允许的调用仍保持原顺序

异步失败项 SHALL 采用相同受限输入，但按 extension/async-hooks 独立结算和交付。不能重试原调用、覆盖错误或改动工具预算。

#### Scenario: Do not reopen a failure result
- **WHEN** 已结束的工具调用产生迟到的合法后台诊断
- **THEN** 其原错误、工具输出与费用保持不变，独立诊断不可取得工具权限
