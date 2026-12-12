## MODIFIED Requirements

### Requirement: Stop checks guard successful root turn completion

系统 SHALL 仅在 root 用户回合的成功、无 ready calls 的 sample 未选择本轮有界异步续轮且完整归并并持久化后触发 Stop。有同步匹配项时所有同步检查通过之前 MUST NOT 发布 turn_completed。没有合法 completed、仍有未闭合工具调用、Provider/API 错误、用户取消、摘要操作或恢复阶段 MUST NOT 启动 Stop。合法空来源/无 Stop 沿既有完成路径；用户或项目来源无效或含同步项的 Stop 匹配超限 SHALL 在完成边界失败关闭，不从部分来源推断通过。所有候选答复和已有工具结果保持真实提交状态。

#### Scenario: Complete after passing checks
- **WHEN** 无 calls 最终候选已保存且全部同步 Stop 检查通过
- **THEN** 只在通过决定与成功 terminal 同批 Sync 后发布一次完成，答复不重复提交

#### Scenario: Skip an unsuccessful provider sample
- **WHEN** 模型断流、API 错误、取消或参数未完整
- **THEN** Stop 执行次数为零，沿原失败路径结束，不让 Hook 触发重试

#### Scenario: Fail on a damaged source
- **WHEN** 冻结 Hook 来源无效，无法可靠判断其中是否有 Stop
- **THEN** 已保存正文及只读诊断可读，最终以 hook_config_invalid 失败，零 Stop 命令且不宣称检查通过

异步 Stop SHALL 只观察已提交且到达 Stop 的完成候选，不取得同步控制权、续轮或模型反馈资格。未预审直接跳过，不阻塞终态。实际运行仍须在安全点独立提交 `hook_run_started` 后执行，并以对应的 `hook_run_finished` 结算，不穿插到同步检查前缀或专属反馈交付批次。无同步匹配不构造同步 Stop 计划。以下阻断、反馈、续轮额度和全量审查只适用于同步项。

#### Scenario: Inspect only a true completion candidate
- **WHEN** 第一份无调用答复已选择有界异步续轮，下一份答复进入完成检查
- **THEN** 仅后者触发 Stop。此前没有 Stop continued 时仍收到 `stop_hook_active=false`，两次 Stop 纠正额度均保留，异步脚本不能再次阻断、唤醒或改变续轮额度

### Requirement: Stop continuations have independent bounded budgets

每 turn SHALL 至多两次提交同步 Stop 的 continued 反馈决定。仅当同一 turn 此前已有确定提交的 continued 决定时，该候选的 `stop_hook_active` 才为 true。同步及异步 Stop 看到同一候选冻结的值，不因异步命令实际启动较晚而改用较新的计数。第三次候选检查仍可通过，但原本可授权续轮的第三次正常 model 阻断 MUST 以 stop_hook_limit_exceeded 结束；none/exit2 仍以 hook_denied 终止。每候选的同步和异步声明共用 8 项匹配上限。同步项串行检查，遇阻断或错误停止后项，单项默认 5 秒、配置 1..30 秒，同 turn 同步 Stop 累计运行至多 30 秒。信任等待不计执行时间但可取消；预算耗尽不得当作通过或伪造已运行项。

单次规范模型反馈 SHALL 至多 8 KiB、同 turn 至多 16 KiB UTF-8 文本 bytes，并继续满足原生/请求编码和上下文窗口约束。16 sample/64 tool call 原上限、工具结果预算、自动摘要熔断均不重置。Hook 自身不伪造真实用户输入、InputID 或新 TurnID；但 continued 决定闭合后必须在下一普通请求前，经唯一 owner 领取队首连续 auto 前缀，保留真实 InputID/原文，strict-next 不可跨越。通过后的队列沿原下一 turn 语义。上述领取仅服务 Stop 自动续轮。

由 `async_hook_context` 单独触发的有界额外采样 SHALL 使用同一 turn 的普通采样额度。该决定不触发本次候选的 Stop，不领取真实追加输入，不设置或清除 `stop_hook_active`，不消费或重置 Stop 的纠正次数、运行期限、文本额度及自动摘要熔断。反过来，Stop 的 continued 也不重置同一 turn 已用的异步续轮机会。不得将异步增量插入既有 Stop 反馈与其配对的真实输入之间。

#### Scenario: Preserve completion state across an asynchronous continuation
- **WHEN** 同一 turn 先提交一次 Stop continued，下一无调用候选接纳唯一异步续轮，随后又有候选进入 Stop
- **THEN** 中间候选不产生 Stop 计划或检查。后续 Stop 仍收到 `stop_hook_active=true`，只剩一次纠正机会。已用执行时间、反馈预算和自动摘要熔断保持，第二次纠正后不能再因异步结果单独加采

#### Scenario: Block twice then finish
- **WHEN** 两次合法反馈后第三次候选通过
- **THEN** 三次答复同 TurnID，active 为 false/true/true，普通 usage 按实际 samples 聚合且只有一个成功终态

#### Scenario: Stop a repeated block
- **WHEN** 已有两次 continued 而 model 检查再次正常 exit 0 block
- **THEN** 不提交第三段反馈、不发第四次请求，以稳定上限错误结束

#### Scenario: Keep the original sample limit
- **WHEN** 较长工具回合到 Stop 时已消耗普通 sample 额度
- **THEN** 第 16 个 sample 的检查可通过；若正常 model 阻断且无下一 sample 余量，在 continued 决定前以 blocked/tool_loop_limit_exceeded 结束，不保存反馈意图、不领取或摘要；64 calls 上限仍在新 ready 提交前校验，纯文本续轮不因此禁止

### Requirement: Stop uses explicit trust and one cancellation cleanup owner

同步 Stop SHALL 需要与事件、来源、声明、披露策略及真实回合目标绑定的独立进程内信任，默认拒绝。sample/计划成功提交及预检通过后审查全部同步声明，全部信任前零同步 Stop 命令。命令 started 的成功 Sync 为执行接收点；接收前取消零进程，接收后恰好取得一次真实结果并等待 owned 清理。运行采用现有只读/禁网边界，不允许自动批准修复工具、提升权限或生成 Read 证据。

#### Scenario: Cancel before run admission
- **WHEN** 最终 sample 已保存但在首个 Hook started 接收前取消
- **THEN** 正文保持已保存，零进程并以唯一取消终态结束

#### Scenario: Keep ownership during shutdown
- **WHEN** 已接收 Stop 的 Wait 或输出清理阻塞而 shutdown 到期
- **THEN** 同一 owner 保留进程与 lease，禁止下一 turn，最终 cleanup 后才结束，不另建遗留等待 goroutine

### Requirement: Stop has no implicit unattended or recovery execution

同步 Stop 前检 SHALL 按已保存且健康的 sample/plan、当前取消、不可用来源/匹配、headless、交互平台/沙箱、stdin 编码、剩余执行额度、信任、运行的顺序处理，并在实际接收点复核取消。三个 headless 入口在有效匹配同步 Stop 时以 hook_trust_required 失败，零新增 Stop 专用正文投影/平台前检/runner，不等待输入或使用配置绕过信任。既有启动 availability 探测及普通采样上下文投影不计入 Stop 门禁调用；启动平台错误快照不能覆盖 headless 拒绝。交互平台在每次真实检查时重做能力前检，无法兑现沙箱时在信任前失败，已信任也不能跳过。仅有异步项的无交互路径跳过执行。恢复只读取已验证 durable facts，不运行旧检查或请求模型；已接收但未完成的本地反馈交付必须从冻结最终字节纯内存编码并补齐一次，不能重新渲染或重复交付；历史信任不恢复。外部 JSONL v1 和文本输出形状保持，脚本双流不成为宿主 stdout。

#### Scenario: Fail a headless completion check
- **WHEN** --print、--json 或 stream-json 回合匹配同步 Stop
- **THEN** 安全失败且零 Stop 执行/信任等待，不新增外部 Hook 或伪用户消息

#### Scenario: Resume an interrupted completion
- **WHEN** 合法 journal 留有未闭合 Stop
- **THEN** 本地补偿并关闭旧回合，零配置/脚本/工具/Provider 访问，下一真实用户输入才可开始新工作

#### Scenario: Resolve headless and input limits deterministically
- **WHEN** 有效同步 Stop 匹配的 headless 回合同时位于不支持平台且最终正文超过 stdin 上限
- **THEN** 固定 hook_trust_required，零新增 Stop 平台探测/专用正文投影/命令；若来源先已无效则使用来源错误，当前取消则遵循取消优先

#### Scenario: Respect a correction before automatic continuation
- **WHEN** Stop 检查时队列为 auto 纠正 A、strict-next B、auto C，随后合法阻断
- **THEN** 下次普通请求前只领取 A，反馈数据在前、A 的真实用户原文在后；B/C 不越过屏障

#### Scenario: Reject a stale availability success
- **WHEN** 启动探测曾成功，但当前平台前检已无法提供只读禁网
- **THEN** 确认本次平台失败后不投射新正文、不询问信任、不执行命令，已提交答复保留
