# G26 验收记录

## 实施基线

设计基线为 `f8e66ef8`，在含 G22–G25 的 `50ed9aaa` 上独立实施。沿用 G13 的宿主命令与代次、G14 的单次焦点分派、G18 的完整声明身份。G24 负责交接取消时的恢复提示，G25 负责接收后退役。两者均只联测。

| 判断 | 调用位置与验收重点 |
|---|---|
| 通用控制 | chat_composer 的 Ctrl+G、Hook 管理和 chat_resume 的切换申请共用真实请求、回合、压缩、输入变化、停止、切换意图、模式及计划等待。 |
| 编辑与补全 | chat_focus 决定优先级，chat_space、chat_composer、help 与 plan_review 使用编辑资格。completion_state 另排除全部待处理上下文命令。 |
| Hook 管理 | hook_browser 及 hook_review 的动作提示、选择及确认共同校验当前面板、管理能力、尺寸与输入领取。 |
| 会话切换 | submitHandoff 与 chat_shell 的 PickerFresh 准备完成时检查所有未处理输入、标题写入和真实推理设置。Runtime 许可独立裁决。 |

实施前 `make test-ratio` 为 P=98,782、T=65,845、2P−3T=29，脚本 4,933/4,933 行。复用现有窄屏审阅、插件摘要、焦点、交接、许可与原生 PTY 用例，补充真实故障和命令归属路径。无新增脚本预算。

## 复现与修复

- [真实按键回归](../../../../internal/tui/hooks_test.go)在实现前失败。打开忙碌的 `/hooks`，顶层 Esc 退出，宿主转为空闲。两个分支分别无法用 Ctrl+G 查看已折行的来源、用 `/resume` 申请切换。修复后无需重开即可执行两者。仍有退回输入时保留输入并拒绝切换。
- 管理请求只构造一次。空目录重载在绑定前收到 Esc 不到达宿主。再开后的旧 tick、旧请求与错误 Expected 不影响新操作。撤销后按原 Expected 接收真实成功，再取一次新版本。插件入口的确认、详情、返回分层处理。[静态入口](../../../../internal/tui/prompt_submit_hook_test.go)不发起轮询、不显示或接受重载。
- 本地临时 Go overlay 使用可控消息核对单次读取、同版本忙闲、错激活与旧代次、单项重置、插件计数和信任显示的值隔离、重复撤销与退役、抢占与缩放、已受理后退役失败。退回与领取、后台待投反馈、推理写入与查询分别对照。探针未加入默认质量门。
- 静态复查 [焦点](../../../../internal/tui/chat_focus.go)、[命令交付](../../../../internal/tui/hook_management.go)、[退役](../../../../internal/tui/operation.go)与[外壳](../../../../internal/tui/chat_shell.go)。根保留焦点、真实操作的组合判断和单次交付，不再读面板 Busy 或修改选择。仅当前浏览期延续刷新，回执不续订。Runtime 和 App 的许可、回源、接管及清理未改。

## 首轮成本

新增两项普通回归，补强现有插件与静态浏览用例。业务 Go +163、测试 Go +93，全部在 TUI。整树 P=98,945、T=65,938、2P−3T=76。脚本仍为 4,933/4,933，固定样本 324 份、5,177,412 字节，未调整质量门或 race 清单。

## 首轮全局自检与联合回归

2026-12-20 在 macOS arm64、Go 1.24.13 上完成。分支检查、差异检查和 OpenSpec 全量严格校验通过，覆盖 82 份主规格和本变更。

| 验证 | 结果 |
|---|---|
| `make verify` | 72.758 秒。格式、vet、Staticcheck、架构门通过。797 项普通及 73 项选定 race 通过。两项新增用例的 Go 报告各为 0.00 秒。 |
| 原生 `make smoke` | 35.879 秒，61/61。56 项有终端恢复回执，另 5 项为非终端插件验证。双协议的 PreToolUse、PostToolUse、PostToolUseFailure 六项都走过详情、重置信任、返回草稿、再次审阅及工具审批。另核对插件页粘贴隔离、停止、草稿恢复及选择器切换与取消。 |
| 定向联合回归 | `go test -count=1` 选取 29 项，全部通过，无跳过。TUI 16 项 0.311 秒，Runtime 5 项 0.420 秒，App 8 项 1.644 秒，按包分别计时。 |

联合回归覆盖[焦点和补全](../../../../internal/tui/completion_state_test.go)、[来源提示和候选交接](../../../../internal/tui/chat_resume_test.go)、[实际许可](../../../../internal/runtime/resume_permit_test.go)、[后台待投反馈](../../../../internal/runtime/hook_background_test.go)、[插件重载](../../../../internal/app/picker_owner_test.go)、[接收前回源](../../../../internal/app/in_chat_recovery_test.go)、[接收与关闭](../../../../internal/app/picker_handoff_test.go)、[终端清理与租约](../../../../internal/app/host_lease_test.go)及[双协议恢复请求等价性](../../../../internal/app/chat_resume_e2e_test.go)。

首轮仅使用本地可控宿主和协议服务，未调用真实模型。未运行原生 Linux、Windows 终端验收或全量 race。

## 实现复审

2026-12-20 按增量规格重新检查，复现以下问题后验证修复。

- [推理设置](../../../../internal/tui/effort_test.go)在交付前或接纳后编辑草稿会提前放行切换，回合代次变化又可能在快照到达后仍阻止切换。现在逐笔结算写入，仅更新仍有效的局部反馈。覆盖写入重叠、查询替换、交付失败和迟到快照。
- [新根接收](../../../../internal/tui/chat_resume_test.go)在基线就会把无标题新根判成非法候选。原生终端复现新会话已保存却无法接管。依照[新会话规格](../../../specs/session/fresh-session/spec.md)仅接受请求和候选均未命名的空标题新根，保留身份、历史与标题检查。
- [声明及插件返回](../../../../internal/tui/hooks_test.go)在替换声明后丢失原事件，移除前一行后丢失摘要高亮，清空后仍提示无效入口。现在按事件定位，失效确认不能转移到新行，清空后 Enter 不触发技能。
- 临时 Go overlay 共 9 项，通过受控消息核对上述交错、刷新与回执身份、抢占、交接和退役。未加入默认门禁。复审净增业务 Go 97 行、测试 Go 47 行，仅新增一项普通回归，其余复用原有用例。G26 累计业务 Go +260、测试 Go +140，整树 P=99,042、T=65,985、2P−3T=129。脚本、样本、race 清单均未变。

原生 macOS PTY 使用 DeepSeek 的 Responses 与 Messages 兼容服务，各完成一次真实模型回合。用无标题 `/new` 创建会话，在回合中打开只读 `/hooks`，退出后核对草稿。回合完成后用 Ctrl+G 查看来源，恢复原会话再恢复新会话，均找回原回答、正常退出并恢复终端。临时目录已清理，未保留真实服务数据。未验证 OpenAI 或 Anthropic 官方托管端点。

| 复审后验收 | 结果 |
|---|---|
| 分支、差异与 OpenSpec | 分支与差异检查通过，`openspec validate --all --strict` 通过 83/83。 |
| `make verify` | 69.951 秒。格式、vet、Staticcheck、架构门通过。普通 798/798，选定 race 73/73，无跳过。新增的写入交错回归可独立检出后一次快照错误解除前一次等待，Go 计时 0.00 秒。 |
| 原生 macOS arm64 `make smoke` | 35.605 秒，61/61。56 项终端恢复，5 项非终端插件场景。核对双协议下 6 项 Hook 场景的详情、重置、草稿返回、再次审阅和审批后工具完成记录。 |
| TUI、Runtime、App 联合回归 | `go test -count=1` 定向 35/35，无跳过。TUI 22 项 0.381 秒、Runtime 5 项 0.346 秒、App 8 项 1.591 秒。复用首轮链路并补验未命名接收、分支、历史重发、交错写入、重复快照及编辑后补全。 |

未执行全量 race 或 Linux、Windows 原生终端验收。G26 复审完成。未改变 G24 的回源、G25 的退役及 Runtime 的最终许可职责。

## 归档

2026-12-20 按 spec-driven 完成 13/13 项任务，同步[基础聊天](../../../specs/tui/basic-chat/spec.md)和[Hook 浏览器](../../../specs/tui/hooks/spec.md)。各增加一条要求，分别包含 3 个和 4 个场景，保留此前所有条款。归档前严格校验通过 82 份主规格和本变更，归档后 82 份主规格全部通过，活动变更为 0。[治理路线图](../../../../docs/roadmap/architecture-governance.md#g26-独立实施)已同步。继续暂停新功能开发。
