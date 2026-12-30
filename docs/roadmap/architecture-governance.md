# EasyCode 架构治理与重构计划

2026-12-18 启动集中治理。2026-12-16 的全仓评审基于 `5812471`。G01–G04 已通过 [PR #62](https://github.com/cutejiuges/easycode/pull/62) 合入 `main`，原八阶段治理以 `1025697` 为起点。第八阶段复审后追加 G20–G26，基线为 `9985f2f2`。P1–P3 表示治理风险，G01–G37 是稳定的事项编号，产品路线图 P0–P8 的含义不变。

## 当前决策

**2026-12-20 结束本轮集中治理，正式恢复新功能开发。** [主线复审](#本次全仓复审)已完成，[G28 托管保护](../testing.md#g28-单人仓库主线保护方案)已启用并回读确认。[剩余事项](#后续治理顺序)按风险安排，以下各轮记录保留当时的判断。

- 第一阶段 G08、G05 已通过 [PR #63](https://github.com/cutejiuges/easycode/pull/63) 合入 `main`。第二阶段 G10、G06 已归档并通过 [PR #64](https://github.com/cutejiuges/easycode/pull/64) 合入 `main`。第三阶段 G07、G15、G16 已完成联合验收、主规格同步与归档，并通过 [PR #65](https://github.com/cutejiuges/easycode/pull/65) 合入。[第四阶段](#第四阶段资源生命周期治理) G09、G11 已按顺序实施，通过独立自检、实现复核与联合回归，已同步两份主规格、归档并通过 [PR #66](https://github.com/cutejiuges/easycode/pull/66) 合入。
- [第五阶段 TUI 状态治理](#第五阶段-tui-状态治理) G13、G14 已通过独立验收、实现复核与联合回归，按顺序同步主规格、归档并通过 [PR #67](https://github.com/cutejiuges/easycode/pull/67) 合入。[第六阶段历史与事件成本](#第六阶段历史与事件成本) G12、G17 已通过独立验收、实现复核和联合回归，两份主规格已同步，两个变更已归档并通过 [PR #68](https://github.com/cutejiuges/easycode/pull/68) 合入。
- [第七阶段职责与 API 清理](#第七阶段职责与-api-清理)的 G18、G19 已通过独立自检、实现复核和联合回归，已同步主规格并归档，通过 [PR #69](https://github.com/cutejiuges/easycode/pull/69) 合入。G01–G19 全部归档。
- 第八阶段复审已完成。[收尾计划](#复审后的治理计划)中 G20、G21 已完成实现复审、联合验收、主规格同步与归档。R01 已通过 macOS 与 Linux 真实管道复验，两项已通过 [PR #70](https://github.com/cutejiuges/easycode/pull/70) 合入 `main`。G22–G25 已按顺序实施，通过独立验收及[联合复审](#g22g25-联合复审)，同步七份主规格并归档，已通过 [PR #71](https://github.com/cutejiuges/easycode/pull/71) 合入 `main`。
- [G26](#g26-独立实施) 已通过独立验收、实现复审和联合回归，同步两份 TUI 主规格并归档。[PR #73](https://github.com/cutejiuges/easycode/pull/73) 已完整合入 `main`。[全仓复审](#g01g26-全仓复审)后按 [G27–G34 治理计划](#g27g34-治理计划)推进。G27、G28 已归档并通过 [PR #74](https://github.com/cutejiuges/easycode/pull/74) 完整合入 `main`。
- [G35 与 G36](#g35-与-g36-主线交付) 已通过 [PR #75](https://github.com/cutejiuges/easycode/pull/75) 完整合入 `main@36d97391`。[G37 和 G34 优先子项](#g37-与-g34-优先子项主线交付)已同步主规格并归档，通过 [PR #76](https://github.com/cutejiuges/easycode/pull/76) 完整合入 `main@ab15c250`。托管 Ubuntu 首轮验证通过。
- 一次集中解决一个所有权问题。保留单 writer、单回合提交者、双 Provider 原生历史和单向投影。每次拆分都要能说明谁接纳、谁写状态、谁处理失败、谁完成清理。仅移动文件、增加接口或改变包名不能作为完成依据。
- 新功能沿[产品路线图](product-roadmap.md)按独立切片走 OpenSpec。触及存储、恢复、工具提交或宿主退出时，在对应边界保留故障对照。若复现提交不一致、越权读取、资源泄漏或合入验证失败，优先处理受影响路径。

## G37 与 G34 优先子项主线交付

2026-12-20 12:56:17 UTC，[PR #76](https://github.com/cutejiuges/easycode/pull/76) 从 `fix/artifact-reads-and-compaction-timeouts` 合入 `cutejiuges/easycode:main`。[集成提交 ab15c250](https://github.com/cutejiuges/easycode/commit/ab15c250e3a5614203bff81c7fe3b1ef6e875227) 和 PR 受测候选 `e3a625a9` 的父提交均为 `36d97391`、`1717a82d`。候选、源提交和主线的树均为 `638c252ed01608f31961f95bdc089b0aee04c8d7`。逐项核对新增 13、修改 19 个文件（+1,055 / −367），含实现、测试、两份完整归档、[产物规格](../../openspec/specs/session/output-artifacts/spec.md)、[测试执行规格](../../openspec/specs/engineering/test-execution/spec.md)及文档，无遗漏。

| 首次尝试 | 普通 / 选定 race | `make verify` | 压缩回退 |
|---|---|---:|---:|
| PR 的 [branch-governance](https://github.com/cutejiuges/easycode/actions/runs/50627563594/job/156218818272) 与 [verify](https://github.com/cutejiuges/easycode/actions/runs/50627563594/job/156218818010) 均成功 | 775 / 72 通过 | 99.452 秒 | 0.42 秒 |
| 主线 push 的 [verify](https://github.com/cutejiuges/easycode/actions/runs/50627988264/job/156220145800) 成功 | 775 / 72 通过 | 113.320 秒 | 0.40 秒 |

- 两份 Ubuntu amd64 报告与本地提交的执行源码摘要均以 `e6fb9e247144` 开头。主线普通 66.424 秒、选定 race 46.790 秒，两阶段清单内无失败或跳过。push 按工作流跳过 PR 分支检查及诊断作业。macOS 提交门禁通过普通 804、选定 race 73（61.434 秒）和原生烟测 61/61（35.687 秒，56 项确认终端恢复）。
- G37 在[读取前与交付前](../../internal/session/artifact/read_unix.go)复核持有对象仍属当前私有根。主线通过根脱离、同名替换、权限与损坏回归，macOS 另验[宿主恢复](../../internal/app/artifact_resume_unix_test.go)。恢复沿用已冻结的结果，失权后不交付新正文。G35、G36 的清理和建根回归同样通过。
- G34 的[原失败用例](../../internal/app/compaction_e2e_test.go)仍是 App 第二片第 3 个入口。首次拒绝已落盘，第二次经过一次握手和一次完整摘要，两次终态后均确认对应会话空闲。结合[受控停滞与主线时间线](pitfall-log.md#压缩回退用例的共享超时)，已证实共享期限会干扰后段，未发现生产终态丢失。无法还原 #75 当时的具体慢点。保留原失败并在复发时按阶段定位，不延长生产期限。

## 本次全仓复审

**2026-12-20，基于 `main@ab15c250`。** G01–G28、G35–G37 和 G34 优先子项的仓内目标已达成。综合评价约 8.7/10，属于工程判断。未发现新增 P1 故障，现有问题可以按影响面逐项治理。与[上轮](#g35-与-g36-合入后复审)相比，产物新增读取的归属缺口和 Ubuntu 集成验证缺口已关闭。G28 仓内检查与[托管强制条件](../testing.md#g28-单人仓库主线保护方案)分别核验。

- **保留的设计。** 双 Provider 原生历史独立保存，历史投影只读。回合、工具组、writer 分别负责预算、有序交付和确定提交。恢复依据合法日志前缀，副作用、写入健康和终态义务分别处理。App 持有取消与关闭，TUI 只协调交互。无需改写核心协议或引入通用控制层。
- **变化与局限。** 相对 `1025697`，业务 Go 文件 588→637、行数 95,621→99,488，至少 500 行的文件 16→10，最大文件 1,455→741 行。`replay` 357→31 行，`runTurn` 248→28 行。Runtime 字段/方法 56/205→52/124，TUI Model 82/264→50/195。控制入口已缩短，内部依赖和变更影响面仍需按真实用例收窄。三平台 CLI 的内部依赖均为 29 包、114 边。
- **核验边界。** 32 份治理归档完成 499/499 项任务，累计 72 条增量要求、358 个场景，涉及 19 份主规格。71 条逐段一致，G27 扩充 G25 配额要求且保留原约束。归档点名的 309 个不同测试均有 macOS 或 Ubuntu 通过记录。活动变更 0，OpenSpec 严格校验 82/82。复用同源码的提交和 CI 结果，未另跑全量 race、付费模型或 Windows 原生终端。

### 后续治理顺序

以下工作按[原计划的职责和验收条件](#g27g34-治理计划)独立排期，不作为恢复开发的共同前置。

| 优先级 | 触发依据与下一步 |
|---|---|
| **P2 G29 已实现** | [对账](../../internal/session/artifact/quota_unix.go)通过公开目录 API 分批遍历并响应线程内取消。另一线程有 1,024 个已释放空预留时，macOS arm64 扫描中位数 96.72 → 80.30 ms，Go 堆累计分配 2.382 → 2.775 MiB，GC 后存活堆增量采样峰值 72.6 → 8.8 KiB。Linux amd64 扫描 21.15 → 17.47 ms，累计分配 1.270 → 0.528 MiB。两端首笔中断后额外打开的预留从 1,023 降至零。保留根锁与完整核算，暂无持久索引。详见[验收](../../openspec/changes/archive/2026-12-30-bound-artifact-quota-scan/verification.md) |
| **P2 中 G30** | [Stop](../../internal/provider/anthropic/stop.go)、[恢复](../../internal/app/session_service.go)、[转录](../../internal/app/transcript_projection.go)与[召回](../../internal/tui/composer_history.go)分别测量全历史复制。现有[原生恢复基准](../../internal/provider/anthropic/history_replay_bench_test.go)在 64/128 组约用 3.61/6.66 MB，不能据此估算投影收益。先区分 TUI 与 headless 消费者，保留请求字节、锚定和配对 |
| **P2 中 G31、G32** | `toolGroup` 的 51 个方法跨 21 个文件，仍可访问整个 Runtime。下一次 Hook、Stop 或压缩规则变化时按实际读写收窄。TUI Model 跨 50 个文件，面板改动时复核事件路由、互斥和焦点，避免引入全能接口 |
| **P3 G33、G34 其余维护、G28 静态检查** | 随调用点变化复核六个无引用入口、单值参数与同值校验。测试先合并重复准备，保留独立故障断言。P=99,488、T=66,320，业务行数不变仅余 5 行测试，脚本 4,933/4,933。具名 HTTP 客户端 Get、Post 与 Dialer.DialContext 的[构造器检查](../../internal/architecture/current_contract_test.go)仍有盲区，本轮未见实际违规 |

## G35 与 G36 主线交付

2026-12-20 09:10:21 UTC，[PR #75](https://github.com/cutejiuges/easycode/pull/75) 从 `fix/artifact-cleanup-and-initialization` 合入 `cutejiuges/easycode:main`。[集成提交 36d97391](https://github.com/cutejiuges/easycode/commit/36d97391de57a6e42abdffe474aa46e962ccbbaf) 的两个父提交为 `a25eba76`、`b216bcc9`。复核时远端仍指向该提交。首次 `pull_request` 尝试中 [branch-governance](https://github.com/cutejiuges/easycode/actions/runs/50605520316/job/156149847330) 与 [verify](https://github.com/cutejiuges/easycode/actions/runs/50605520316/job/156149847084) 均成功，实际检出的 `e7d82918` 与集成提交有相同父提交。候选、开发分支最终提交及集成提交的树均为 `c49a06c8d708f60302db65a1505b5ec120dd6faf`。

- 核对路径、内容和模式共 23 个文件，新增 12、修改 11，+797 / −44。含实现 3 个、测试 2 个、含元数据的完整归档 12 个、主规格 1 份和文档 5 份。G35 的清理报告及发布复核、G36 的共享根创建及移交均已交付，未发现遗漏或后续覆盖。
- **该版本首次集成验证失败。** [主线 push 的 verify](https://github.com/cutejiuges/easycode/actions/runs/50605887247/job/156150984178) 第 1 次尝试普通测试 774 通过、1 失败，未进入 race。G35、G36 的 `TestDiscardFailureKeepsSavedPeer`、`TestTextCapturePublicationFailuresRemainUnavailable`、`TestSharedRootInitialization` 均通过。失败在另一个 App 压缩用例，详见[时间线](pitfall-log.md#压缩回退用例的共享超时)。push 按工作流跳过分支检查。保留本次失败，[后续主线](#g37-与-g34-优先子项主线交付)已补齐验证。

## G35 与 G36 合入后复审

**2026-12-20，基于 `main@36d97391`。** 逐项检查 G01–G28、G35、G36 的源码、规格及验证记录，综合评价约 8.5/10，属于工程判断。未发现新的 P1 提交一致性故障。核心设计可以持续演进，新增读取的一致性与主线验证仍有实际缺口。下面列出对[上轮结论](#g01g28-全仓复审)的复核和变化。

| 治理项 | 已建立的边界 | 仍需关注 |
|---|---|---|
| G01–G03、G05、G08、G22–G24 | [样本](../../internal/runtime/sample_commit.go)与[回放](../../internal/session/replay_turn.go)区分回合级 Provider 身份和线程级调用身份。续轮、中断与独立恢复义务有明确位置。writer 接纳后给确定结果，执行封锁和写入健康分开 | 保留租约、唯一提交方和合法前缀。未发现需要重做的恢复模型 |
| G06、G07、G10、G15、G16、G18、G19 | 在线能力按路径绑定。回合持预算，工具组等待退出并按序提交。结果自身、调用关联和领域策略各有归属，原定冗余入口已清理 | [toolGroup](../../internal/runtime/input_selection.go) 仍持完整 Runtime。G31 收窄实际依赖，G33 区分协议构造器、未引用入口和同值重复校验 |
| G09、G11、G20、G25、G27、G35、G36 | 流与管道可取消，宿主负责关闭结果。跨进程配额、内联清理和首次共享根创建已复核 | 已复现[产物回读](pitfall-log.md#持有目录句柄与当前产物归属)在根失去归属后仍成功，归 G37。配额扫描交 G29 |
| G12、G17 | 普通采样仅复制有效窗口，文本增量按类型及完整编码复用，恢复与缓存对照通过 | G30 单独测量 Stop、恢复、Transcript 和输入召回的全历史投影 |
| G13、G14、G26 | App 持操作生命周期，Hook 面板负责浏览期和回执，根负责焦点和交接 | G32 按真实交互缩小跨面板判断 |
| G04、G21、G28 | 三平台 CLI 均为 29 个内部包、114 条内部依赖边。仓内检查、测试清单及 PR 核验已生效 | 具名 HTTP 客户端 Get、Post 及 Dialer.DialContext 等构造器检查仍有盲区，未证实生产违规。当时[托管检查](../testing.md#g28-单人仓库主线保护方案)尚未强制。测试成本和失败定位归 G34 |

**结构与性能。** 相对 `1025697`，业务 Go 文件 588→636，业务行数 95,621→99,422，至少 500 行的文件 16→10，最大文件 1,455→741 行。`replay` 357→31 行，`runTurn` 248→28 行。Runtime 字段/方法 56/205→52/124，toolGroup 仍有 51 个方法分布于 21 个文件。TUI Model 82/264→50/195，仍跨 50 个文件。本机真实 CLI 配合本地模拟服务，其他线程有 0、256、1,024 个已释放空预留时，模型发出 Glob 到下一请求的间隔中位数分别为 30.11、45.51、103.92 ms。各档预热后取三次，包含工具与日志成本，不能推算纯持锁时间或 P95。

**复审证据。** 提案前活动变更为 0，严格校验 82/82。30 份归档合计 472/472 项任务、70 条增量要求和累计 344 个场景，涉及 19 份主规格。69 条要求逐段一致，G27 扩充 G25 的配额要求并保留原约束。归档点名的 308 个不同测试均有通过记录。隔离副本中 macOS arm64、Go 1.24.13 的 `make verify` 88.542 秒，普通 804、选定 race 73 通过。原生 `make smoke` 61/61，40.600 秒，56 项终端恢复。PR 的 Ubuntu 普通 775、选定 race 72 通过。未另跑真实付费服务、全量 race、Windows 原生终端或完整性能基准。上述数据属于复审基线，不计为新方案验收。

## 最后一轮集中治理

2026-12-20 两份 spec-driven 变更已完成联合设计评审。按独立预算依次完成 [G37](../../openspec/changes/archive/2026-12-20-verify-artifact-read-ownership/verification.md)、[G34 优先子项](../../openspec/changes/archive/2026-12-20-diagnose-compaction-fallback-timeouts/verification.md)的实施、实现复审与联合回归。两项已归档，共完成 27/27 项任务。[产物读取](../../openspec/specs/session/output-artifacts/spec.md)主规格保留原要求并补齐失权与交付前复核场景，[测试执行](../../openspec/specs/engineering/test-execution/spec.md)主规格新增压缩回退要求。归档后活动变更为 0，严格校验 82/82。

| 优先级 | 事项与边界 | 退出条件 |
|---|---|---|
| P2 高 [G37](../../openspec/changes/archive/2026-12-20-verify-artifact-read-ownership/proposal.md) · [设计](../../openspec/changes/archive/2026-12-20-verify-artifact-read-ownership/design.md) · [规格](../../openspec/changes/archive/2026-12-20-verify-artifact-read-ownership/specs/session/output-artifacts/spec.md) · [任务 13/13](../../openspec/changes/archive/2026-12-20-verify-artifact-read-ownership/tasks.md) | 产物回读归属。承接 G25、G27、G35、G36，仅约束新增读取，模型与宿主共享判据 | 授权先行，读前及交付前核实私有目录链和打开对象。失去归属不交付新正文，恢复沿用已冻结结果，不重做工具 |
| P2 高 [G34 优先子项](../../openspec/changes/archive/2026-12-20-diagnose-compaction-fallback-timeouts/proposal.md) · [设计](../../openspec/changes/archive/2026-12-20-diagnose-compaction-fallback-timeouts/design.md) · [规格](../../openspec/changes/archive/2026-12-20-diagnose-compaction-fallback-timeouts/specs/engineering/test-execution/spec.md) · [任务 14/14](../../openspec/changes/archive/2026-12-20-diagnose-compaction-fallback-timeouts/tasks.md) | 压缩回退超时归因和必要测试维护。沿用 G21 的普通及选定 race 集合，仅处理已出问题的用例和同类重复准备 | 保留两次压缩、一次握手和一次摘要等业务证据。区分准备、拒绝、回退、提交、空闲及清理，能定位失效阶段。已按[验收口径](../testing.md#最后一轮集中治理验收)核对最终 Ubuntu 证据 |
| P2 高 G28 | 经所有者授权独立启用[单人仓库主线保护](../testing.md#g28-单人仓库主线保护方案)。两份提案未修改托管规则 | 强制 PR 和两项检查，0 次人工批准，管理员同样受限。首份正常 PR 的检查和实际合入分开留证 |

**改前测试成本**为 P=99,422，T=66,279，`2P−3T=7`，P 不变时仅可净增 2 行 Go 测试。脚本 4,933/4,933，fixture 324 个、5,177,412 字节。G34 仅复用等价准备并保留独立断言。各项独立核算净变化，不预支另一项尚未落地的行数，不改比例、脚本预算、race 清单或默认进程配置。

**归档前联合复审。** G37 业务 +66、测试 +39，单独 `2P−3T=22`。G34 不改业务，测试净增 2 行，可独立通过原基线预算。最终 P=99,488，T=66,320，`2P−3T=16`。脚本和 fixture 不变。G37 已验证失权后不读正文、读后换件不交付，小对象额外开销约 0.26 ms/页。G34 补齐跨线程快照、摘要历史缺失和接纳前取消的诊断。两项保持独立，未改共享空闲等待、生产超时或测试调度。最终 macOS 普通 804、选定 race 73、原生烟测 61/61 与严格 OpenSpec 84/84 通过。

**Ubuntu 复验。** 与 macOS 执行源码摘要一致的临时 Ubuntu 24.04 arm64 按 CI 参数通过普通 775 和选定 race 72，App 分片与原顺序一致，目标 0.11 秒。旧共享期限能中断后续操作。新用例在摘要响应和查询回执分别停滞时，均能在当段到期后报错、区分位置并完成退出。历史触发点未确定。托管 Ubuntu 的 PR 候选与合入后 `main` 的首轮报告已[分别核验](#g37-与-g34-优先子项主线交付)。

### 恢复开发决定

1. **G37 已交付。** 失权、同名替换、读取中变化及正常恢复均有对照，已核实主线包含修复。
2. **G34 优先子项已交付。** 已定位共享期限的影响，故障注入能区分终态与空闲等待。主线 Ubuntu 首轮完整通过普通和选定 race，本地完整验证和原生烟测通过。保留 #75 的失败历史及归因限制。
3. **G28 托管保护已落实。** 2026-12-20 13:17 UTC 回读 `main` 确认强制 PR、严格同步、两项指定来源检查及管理员适用。无独立审批要求，未采用临时风险豁免。配置生效与[首份正常 PR 的合并核验](../testing.md#g28-单人仓库主线保护方案)分别留证。
4. **复审与决策已记录。** 以 `ab15c250` 核实实现、回归、两份主规格与归档。按所有者决定结束暂停，[产品路线图](product-roadmap.md)恢复按功能切片推进，[剩余治理](#后续治理顺序)独立排期。恢复开发不扩大已验收的平台和功能范围。

## G01–G28 全仓复审

**2026-12-20，基于 `main@a25eba76`。** 综合评价约 8.4/10，属于工程判断。核心提交链已具备持续演进的基础。本轮未发现新的 P1 提交一致性故障，但复现了一处能影响下次恢复的清理漏报。优先收尾已证实的问题，保留单 writer、单向投影、双 Provider 原生历史和有序工具提交。下方 G01–G26 结论保留当时的观察。

### G27 与 G28 主线交付

- [#74](https://github.com/cutejiuges/easycode/pull/74) 在 2026-12-20 07:32 UTC 合入 `cutejiuges/easycode:main`。基线 `5cda2afd`，分支 `fix/artifact-quota-and-delivery-guards` 最终提交 `d660e696`。从 PR 详情追到 [branch-governance](https://github.com/cutejiuges/easycode/actions/runs/50596473909/job/156121557528) 和 [verify](https://github.com/cutejiuges/easycode/actions/runs/50596473909/job/156121557800)，两项都在同一次 `pull_request` 尝试中成功。检出的候选 `925fa342` 与[实际集成提交](https://github.com/cutejiuges/easycode/commit/a25eba7683bc8f038f5f92a977f17144954aff5a) 的父提交相同。候选、最终开发提交及集成提交的树均为 `6ac424c2219bccc056fee3827130e2018f7c03eb`。复核时远端仍指向该集成提交。
- 按路径、内容和模式核对 36 个文件，新增 15、修改 21，合计 +1,919 / −683。含产物实现和测试 9 个、架构测试 5 个、归档 13 个、主规格 3 份、文档 5 份及 PR 模板。没有遗漏或合入后覆盖。[主线 push 验证](https://github.com/cutejiuges/easycode/actions/runs/50596879456/job/156122813008)另行成功。当时未强制托管检查，后续状态见[单人仓库方案](../testing.md#g28-单人仓库主线保护方案)。

### 治理效果与验证范围

| 事项 | 当前状态所有者与复核结果 | 后续约束 |
|---|---|---|
| G01、G02、G03、G05、G08、G22、G23、G24 | [样本](../../internal/runtime/sample_commit.go)同轮查 Provider ID、全线程查本地 ID。[回放](../../internal/session/replay_turn.go)解释续轮与五种位置，另收集[独立义务](../../internal/session/independent_recovery.go)。App 在租约内复核并移交，[writer](../../internal/session/writer.go)接纳后给确定结果。未确认 Sync 封锁执行，合法前缀重开只补缺失事实 | 保持预览与完整恢复的一致判定、失败前缀和取消接纳点 |
| G06、G07、G10、G15、G16、G19 | [按需绑定操作](../../internal/runtime/provider_operations.go)。回合持账本，工具组等 worker 退出后按序冻结和提交。[调度器](../../internal/runtime/tool_scheduler.go)只给出一次收尾决定。结果自身与调用关联分离，四项无用入口已删除 | G31 收窄访问范围，G33 复查同值校验及未引用 API |
| G09、G11、G20、G25、G27 | SSE 禁止自动重定向，管道可取消，退役连接与捕获资源由宿主收口。[对账](../../internal/session/artifact/quota_unix.go)区分活跃预留、实占和准备中断。两种协议的本地模拟服务均验证了空目录与合法准备前缀并存时实际取得搜索预留、跨进程恢复、原生配对及其他线程内容不变 | G35 处理内联暂存删除漏报，G36 处理首次建根，G29 控制扫描成本 |
| G12、G17 | [采样](../../internal/provider/native_history.go)仅复制有效窗口，[文本增量](../../internal/protocol/payload.go)按种类及完整编码复用。请求字节、原生顺序、缓存、用量及严格解码回归通过 | G30 单列 Stop、恢复、Transcript 和输入历史的全量投影成本 |
| G13、G14、G18、G26 | 领域持规范作用域，扩展解释配置，上下文提供 Plan 指令。[Hook 浏览器](../../internal/tui/hook_browser.go)拥有刷新、确认与退役，[宿主](../../internal/app/chat_operations.go)取消并等待命令。迟到回执与旧忙状态不再影响交接 | G32 复查跨面板控制条件 |
| G04、G21、G28 | 三平台 CLI 内部依赖图均为 29 包、114 边。仓内架构检查与交付核验有效。构造器规则只识别有限操作，具名 HTTP 客户端的 Get、Post 及 Dialer 的 DialContext 存在覆盖盲区，未证实当前生产构造器违规 | G28 按实际入口补反例，托管约束单列。G34 保持测试成本与独立故障覆盖 |

- **结构变化。** 相对 `1025697`，业务 Go 文件 588→636，至少 500 行的文件 16→10，最大文件 1,455→741 行。`replay` 357→31 行，`runTurn` 248→28 行。Runtime 字段/方法 56/205→52/124，TUI Model 82/264→50/195。后者仍横跨 50 个文件，持有整个 Runtime 的 `toolGroup` 仍有 51 个方法分布在 21 个文件。按实际改动涉及的状态和依赖验收后续拆分。
- **性能与预算。** 隔离目录中其他线程有 0、128、1,024、3,072 个已释放且无输出的合法调用时，单次搜索预留子测试约 20、20、90、260 ms。含少量读写，每档只测一次，不能外推 P95。G29 优先分批遍历和线程内取消检查。P=99,321，T=66,188，`2P−3T=78`，业务行数不变仅余 26 行测试。脚本 4,933/4,933 行，fixture 324 个、5,177,412 字节。
- **本轮复审基线。** G01–G28 共 28 份归档，443/443 项完成，68 条增量要求、326 个场景与 19 份主规格逐段核对，归档点名的 300 个测试均有通过记录。提案前活动变更为 0，严格校验 82/82。macOS arm64 的 `make verify` 90.724 秒，普通 802、选定 race 73，原生烟测 61/61，41.248 秒。Ubuntu 主线报告普通 773、选定 race 72，命令和搜索的真实跨进程竞争及崩溃测试两种模式均通过。已补齐归档时 Linux 仅交叉编译的证据。未另跑付费服务、全量 race、Windows 原生终端或第六阶段完整基准。下述提案尚无实施验收。

## G35–G36 治理计划

| 优先级与进度 | 问题、范围与前置 | 验收与交付 |
|---|---|---|
| **P2 高 G35** [内联暂存清理](../../openspec/changes/archive/2026-12-20-report-inline-artifact-cleanup-failures/proposal.md) · [设计](../../openspec/changes/archive/2026-12-20-report-inline-artifact-cleanup-failures/design.md) · [任务 14/14](../../openspec/changes/archive/2026-12-20-report-inline-artifact-cleanup-failures/tasks.md) · [本地验收通过](../../openspec/changes/archive/2026-12-20-report-inline-artifact-cleanup-failures/verification.md)，已归档，[主线已核验](#g35-与-g36-主线交付) | 已复现[内联删除失败漏报](pitfall-log.md#内联暂存清理失败)。沿用 G25 的 Store 归还结果、G20 的宿主退出语义和 G27 的维护权限 | 独立清理失败由宿主报告，保留已提交引用。保存流失去归属时拒绝候选。恢复期间持续失败不重做工具，解除故障后按日志清理并续写 |
| **P2 中 G36** [共享产物根首次并发创建](../../openspec/changes/archive/2026-12-20-coordinate-shared-artifact-root-creation/proposal.md) · [设计](../../openspec/changes/archive/2026-12-20-coordinate-shared-artifact-root-creation/design.md) · [任务 15/15](../../openspec/changes/archive/2026-12-20-coordinate-shared-artifact-root-creation/tasks.md) · [本地验收通过](../../openspec/changes/archive/2026-12-20-coordinate-shared-artifact-root-creation/verification.md)，已归档，[主线已核验](#g35-与-g36-主线交付) | 已用[真实创建冲突](pitfall-log.md#共享目录与独占调用目录的创建语义)验证先见缺失、随后创建遇到 EEXIST 的窗口。只处理共享 `artifacts` 根。保留线程 lease 与 G27 调用目录独占 | 两个合法参与者都能取得已验证的同一根，各自独立归还。身份、权限、同步或重开不确定时拒绝，保留已有数据 |

**G35 首轮本地验收。** macOS 隔离 CLI 的正常、删除失败、持续拒绝与解除后恢复均符合[故障对照](pitfall-log.md#内联暂存清理失败)。补充空流删除失败与真实同名替换回归，保护另一流发布和归还结果，定向测试约 0.06 秒。临时验证覆盖目录脱离、预留被换、实占边界及切换时源关闭失败。双流内联 `Finish` 各预热一次、取 21 次中位数，增加身份校验后由 0.212 ms 增至 0.457 ms。净增业务 Go 18 行、测试 Go 37 行，脚本预算不变。独立 `make verify` 通过 803 个普通和 73 个选定 race 顶层用例（66.8 秒），原生 smoke 61 项通过（36.3 秒）。

**G36 首轮本地对照。** macOS arm64、APFS SSD、Go 1.24.13，相同构建参数，使用已准备好的 Layout。只计 Store 打开与归还，排除编译、进程启动、其他参与者和对账。各预热一次、取 21 次中位数。同步次数由独立观测核对，按 Session 存储父目录与产物根分别列出。

| 路径 | G35 完成后 | G36 完成后 | 同步次数（父目录 / 产物根） |
|---|---:|---:|---|
| 首次建根及线程 | 9.278 ms | 9.811 ms | 1 / 1 → 1 / 1 |
| 已有根，新线程 | 5.030 ms | 5.974 ms | 0 / 1 → 1 / 1 |
| 已有根，已有线程 | 1.112 ms | 1.387 ms | 0 / 0 → 1 / 0 |
| 建根冲突的后建者 | 0.876 ms 后拒绝 | 5.549 ms 后成功 | 0 / 0 → 1 / 1 |

冲突对照通过同一包内控制点触发真实建目录调用，旧路径未交付 Store，不能直接比较成功吞吐量。另三条路径的中位增量均小于 1 ms。为独立确认共享目录项，接受打开阶段的这笔开销，预留与扫描不增加父目录同步。此结果仅代表本机文件系统。G36 净增业务 Go 50 行、测试 Go 32 行，定向建根回归约 0.04 秒，不扩大默认脚本或 race 清单。

**联合复审与交付。** 两项以 `a25eba76` 为共同基线，先 G35 后 G36。G36 负责共享根打开及移交，G35 在完整 Store 上结算捕获，沿用 G27 的预留、计量与维护权限。2026-12-20 已按此顺序同步[输出产物主规格](../../openspec/specs/session/output-artifacts/spec.md)并归档两项变更。G35 修订 1 条要求并新增 6 个场景，G36 新增 1 条要求和 6 个场景。主规格共 10 条要求、51 个场景，原有场景均保留，其他 8 条要求逐字不变。已按[主线交付流程](../testing.md#pr-与主线交付核验)完成[内容核验](#g35-与-g36-主线交付)。

G36 的 `make verify` 通过 804 个普通及 73 个选定 race 顶层测试（69.1 秒），macOS 原生 smoke 61 项通过（34.8 秒）。额外 9 个定向 race 顶层测试及真实双进程受控交错通过，覆盖建根冲突、内联删除失败、另一线程继续申请与独立关闭、有权恢复和日志配对。真实 DeepSeek Responses 与 Messages 均完成 Glob、清理失败和跨进程恢复验证。Linux amd64 完成交叉编译，未原生实跑。首轮完成时 P=99389、T=66257，`2P-3T=7`，脚本 4933/4933 行，预算未调整。

**代码联合复审。** 发现并修复两处遗漏。共享根脱离或暂存被替换时，丢弃方可能已拒绝删除，保存方却返回无法正确回读的 `complete`。现由[流结算](../../internal/session/artifact/capture_unix.go)在发布前和目录同步后分别核对原件及归属。另一处是两次取元数据之间权限变化，曾导致非私有根被交付或非私有暂存被删除。[目录项校验](../../internal/session/artifact/reservation_unix.go)同时检查句柄与名字的私有属性，仍向 G27 保留合法消失的依据。保留共用判据，在临时构建中分别去除另一项业务改动，两项关键用例均能独立通过。

**本次复审性能。** 与首轮同机、同构建参数。以下直接对比两项均已实施的工作树在本次修复前后各预热一次、21 次取中位数的结果。打开与归还沿用上表范围，冲突双方均成功。结算只计 `Finish`，stdout 11 字节，stderr 为空，不含预留与最终关闭。

| 路径 | 复审修复前（ms） | 修复后（ms） |
|---|---:|---:|
| 首次建根并建线程 | 9.031 | 9.029 |
| 已有根新线程 | 5.673 | 5.861 |
| 已有根已有线程 | 1.054 | 1.148 |
| 创建冲突后重开 | 5.381 | 5.783 |
| 双流内联 | 0.369 | 0.388 |
| 保存一流并丢弃空流 | 8.885 | 9.887 |

保存路径中位数增加约 1.00 ms。四分位区间为 8.474–9.193 ms 和 8.974–10.484 ms，存在重叠。为避免失效引用，保留两处归属核对。未增加同步、重试或全根扫描。此对照含文件系统波动，不能推断其他设备或整轮请求的延迟。

复审后 `make verify` 通过普通 804、选定 race 73 个顶层测试（69.184 秒）。原生 macOS smoke 61 项通过（35.356 秒），其中 56 项确认终端恢复。另有 13 个定向 race 顶层用例通过，复验了双进程首次竞争、隔离清理、授权及两个真实兼容端点的跨进程恢复。Linux amd64 仅交叉编译产物包测试。复审净增业务 Go 33 行、测试 Go 22 行，仅扩充两个既有测试。P=99422、T=66279，`2P-3T=7`，脚本 4933/4933 行，fixture 和默认 race 清单未变。

**合入后更新。** G35 和 G36 均已交付，后续决定见[当前决策](#当前决策)。

## G01–G26 全仓复审

**2026-12-20 结论。** 核心架构已回到可持续演进的轨道，综合评价约 8/10。双 Provider 原生历史、单向投影、单 writer 与有序工具提交是应保留的设计。主要差距集中在故障隔离、门禁可执行性、长历史成本和中央对象的访问范围。当时决定继续暂停，先验收 G27 和 G28，再单独决定恢复时间。G29–G34 不要求在恢复前全部完成。

### 主线交付与验收证据

- 源码复审以 `d2acc17d` 为准。当时 `main@0c6424f0` 缺 G26，原因及补交过程见[交付记录](#g26-独立实施)。现已核对 [PR #73](https://github.com/cutejiuges/easycode/pull/73) 的合并提交 [5cda2afd](https://github.com/cutejiuges/easycode/commit/5cda2afdc9499dc0b675afbfab5e20f55678d9a0) 与验收提交 `96f716ac`，两者整树同为 `477f9cde`。35 个文件涵盖 17 个 TUI 实现、5 个测试、7 个归档文件、2 份主规格和 4 份文档。与原提交相比仅两份路线图及踩坑记录增加交付说明。该 P1 交付缺口已关闭。
- G01–G26 共 26 份归档，416/416 项任务完成。61 条增量需求、294 个场景与 18 份主规格逐段核对一致。归档点名的 292 个测试均有通过记录。复审时 82 份主规格严格校验通过，活动变更为 0。后续提案单独统计。
- 复审工作树 `make verify` 用时 60.595 秒，普通 798、选定 race 73 项无跳过。补交版本再经本地提交钩子验证，`make verify` 60.124 秒，原生 macOS 冒烟 61/61，含 56 项终端恢复，35.316 秒。[PR 检查](https://github.com/cutejiuges/easycode/actions/runs/50588523267)两项通过。性能沿用[第六阶段](#第六阶段历史与事件成本)，双协议真实服务与联合回归沿用[G26 记录](../../openspec/changes/archive/2026-12-20-narrow-tui-root-coordination/verification.md)。本轮未另跑全量 race、性能基准、真实 API 或 Linux、Windows 原生终端。
- darwin/arm64、linux/amd64、windows/amd64 的 CLI 依赖图均有 29 个内部生产包、114 条直接内部依赖，未发现中间层反向依赖宿主。图检查不代表跨平台运行验收。

### 治理效果与剩余风险

| 路径 | 已验证的职责和边界 | 剩余问题 |
|---|---|---|
| G01–G03、G05、G08 | [样本提交](../../internal/runtime/sample_commit.go)和[回放](../../internal/session/replay_turn.go)统一同轮 Call ID。异步续轮落盘后进入待采样，未确认提交保留前缀。完整和元数据回放按同一状态机响应取消 | 继续以合法中断前缀验证恢复，不回到上层拼装状态 |
| G06、G07、G10、G15、G16 | 按启用路径绑定 Provider，单轮持有预算，工具组等 worker 退出再按序提交，Tool 负责结果及额度规则 | 工具组仍持整个 Runtime，Hook 和压缩编排较重。同一只读结果存在重复验证，交 G31、G33 |
| G09、G11、G20、G25 | SSE 不跟随重定向，流与管道、连接退役、捕获器归还有明确责任。App 在移交前清理候选、移交后等待来源退役 | 关闭结果已有接收者，跨会话配额对账仍可能扩散失败，交 G27、G29 |
| G12、G17 | 有效窗口减少普通采样复制。固定 256 组前缀时 Responses、Messages 的采样分配字节中位数分别下降 91.1%、90.4%。正文复用绑定当前字节，改写后严格解码 | Stop、恢复和输入召回仍可多次复制或投影完整历史，交 G30 |
| G13、G14、G18、G26 | App 管操作，Hook 浏览期、确认和回执归面板，根仲裁焦点，Runtime 最终准入。领域持有规范匹配，固定 Plan 指令归上下文 | 根模型仍组合多种局部状态，交 G32。G26 已进入主线 |
| G22–G24 | 同批、跨轮和继承的 InvocationID 统一查重。执行封锁与 writer 健康分离，Session 从实际前缀解释独立义务，App 接管、报告部分成功和不确定性 | 维持提交前取消、接纳后确定结果、Sync 不确定封锁、重开不重做的联合断言 |
| G04、G19、G21 | 架构检查已接入统一验证，原定四项无用工具入口已清理，Provider 重复测试已缩减 | 子包与副作用门禁、远端保护、无消费者 API 和预算余量交 G28、G33、G34 |

相较 P1 后的 `1025697`，业务 Go 从 588 个文件、95,621 行变为 634 个文件、99,042 行。至少 500 行的文件 16→10，最大文件 1,455→741 行。`replay` 357→31 行，`runTurn` 248→28 行。Runtime 字段 56→52、方法 205→124，所涉文件 49→33。TUI Model 字段 82→50、方法 264→195，所涉文件 49→50。近期 12 次第一父合并（截至 #71）的 `tui/model.go`、`app/session_service.go`、`session/replay.go`、`runtime/runtime.go`、`runtime/agent_loop.go` 修改次数由 10、8、7、6、5 降至 3、5、3、3、1。两段工作负载不同，恢复功能开发后用真实改动复核变更范围。

**故障证据分级。** 在隔离存储根复用 [TestArtifactQuotaChild](../../internal/session/artifact/quota_process_test.go)，模拟 A 已创建调用目录但未写预留就中断。B 申请搜索保存返回 `unavailable`，换成合法且已释放的预留后成功。已复现跨线程保存失败。另据[计量](../../internal/session/artifact/store_unix.go)和[发布](../../internal/session/artifact/capture_unix.go)源码，枚举、读大小与探测锁的先后次序可能叠加文件发布或释放，存在误拒与少计风险。尚未观察到超额写入或历史数据丢失。损坏或无法验证的对象仍须保守拒绝。

## G27–G34 治理计划

以 `main@5cda2afd` 为基线。G27、G28 已依次实施，完成联合复审与回归，2026-12-20 同步三份主规格并归档。已通过 [#74](https://github.com/cutejiuges/easycode/pull/74) 交付至 `cutejiuges/easycode:main`，见[核验记录](#g27-与-g28-主线交付)。G34 优先子项已随 [#76](#g37-与-g34-优先子项主线交付) 交付。其余事项按[后续治理顺序](#后续治理顺序)安排，启动前分别确认真实成本和契约增量。

| 优先级与状态 | 范围、依赖与边界 | 可验收的结果 |
|---|---|---|
| P1 G27 [产物预留与对账](../../openspec/changes/archive/2026-12-20-isolate-artifact-quota-accounting/proposal.md) · [设计](../../openspec/changes/archive/2026-12-20-isolate-artifact-quota-accounting/design.md) · [任务 14/14](../../openspec/changes/archive/2026-12-20-isolate-artifact-quota-accounting/tasks.md) · [验收与复审](../../openspec/changes/archive/2026-12-20-isolate-artifact-quota-accounting/verification.md) | 承接 G07、G22、G25。Store 统一预留发布、对账与中断识别。保持 G24 的维护权限和 G25 的归还语义 | 空目录不阻塞其他线程，活跃预留和已释放实占不重不漏，无法验证时拒绝。跨进程竞争、崩溃和发布交错均有证据 |
| P2 G28 [架构与交付门禁](../../openspec/changes/archive/2026-12-20-enforce-architecture-and-delivery-guards/proposal.md) · [设计](../../openspec/changes/archive/2026-12-20-enforce-architecture-and-delivery-guards/design.md) · [任务 13/13](../../openspec/changes/archive/2026-12-20-enforce-architecture-and-delivery-guards/tasks.md) · [联合验收](../../openspec/changes/archive/2026-12-20-enforce-architecture-and-delivery-guards/verification.md) | 承接 G04、G21 和 #72 教训。覆盖两端子包、核心层外部副作用和构造器检查。核对 PR 目标、实际合入内容及托管保护 | 正反例可定位，不增加默认 CI 工作流。仓库内验证与远端强制状态分开记录。用 #71–#73 回看目标错位与正确补交 |
| P2 G29 产物扫描成本 | 依赖 G27 的一致性判据。按线程数、空调用数、对象数测量全根扫描、锁等待与取消延迟，先改善遍历和取消，再决定是否需要可重建索引 | 在相同占用及中断前缀下对照结果、峰值内存、打开次数和持锁时间，不用缓存替代实际占用或放宽 lease |
| P2 G30 长历史投影 | 承接 G12 与 R08。分别测量 [Stop](../../internal/provider/native_projection.go)、[恢复](../../internal/app/session_service.go)、[Transcript](../../internal/app/transcript_projection.go) 和输入召回，区分 TUI 与 headless 的实际消费者 | 任意历史样本、压缩分界、完整锚定、工具配对和恢复请求字节保持一致。按归档长度对照分配和常驻内存，不能跳过无界面校验 |
| P2 G31 Runtime 内部职责 | 承接 G06、G07、G23。用真实规则变化核对 [toolGroup](../../internal/runtime/input_selection.go) 对 Runtime 的访问，按需收窄 Hook、Stop、压缩依赖 | 可独立验证的判断与有序提交分开，唯一提交者、失败前缀和清理顺序不变，无全能接口或容器 |
| P2 G32 TUI 协调 | 承接 G13、G14、G26。以真实面板变更复核 [update](../../internal/tui/model.go)、[事件投影](../../internal/tui/chat_events.go) 和控制条件 | 局部状态由组件解释，根仅协调互斥与焦点，抢占、撤销、迟到回执与终端恢复仍成立，不预建通用面板框架 |
| P3 G33 API 与验证 | 承接 G15、G19 和 R09。核对六个无引用入口、[CurrentInput](../../internal/context/planning.go) 单值参数和[只读批次](../../internal/runtime/readonly_batch.go)同值校验 | 区分契约必需、应接入和可删除项。保留强类型构造器要求、独立信任边界和 `current_input` 规范字节 |
| G34 测试维护 | 承接 G21。[压缩超时与必要精简](#最后一轮集中治理)提前处理，其他维护仍为 P3。先核对重复准备、实现镜像和无独立风险矩阵 | 逐项记录保留的故障断言、净行数与耗时。禁止弱化测试、更改统计口径或填充生产代码 |

**主规格。** G27 更新[产物配额与维护](../../openspec/specs/session/output-artifacts/spec.md)。G28 更新[架构约束](../../openspec/specs/architecture/single-current-contract/spec.md)和[交付核验](../../openspec/specs/engineering/branch-governance/spec.md)。两项合计修订 1 条要求、新增 6 条要求与 27 个场景。

**本轮复核。** 已修复跨线程误拒、提前读取长度造成的少计，以及目录或文件被替换后仍准入或清理的问题。同步后若出现未计量输出，维护会保留预留并报告未完成。G28 补齐构造期系统调用、局部函数重绑定和 Provider 共享子包检查，装配例外收窄到实际声明。已验证两种真实兼容协议在其他线程准备中断时均可搜索并跨进程恢复。架构包同机单跑从 3.785 秒降至 1.192 秒。三平台 CLI 内部依赖均保持 29 包、114 边，G27 内部仅依赖 domain 和 tool。本次复审后 P=99,321、T=66,188，`2P−3T=78`。归档时 Linux 存储包仅交叉编译，后续主线 CI 已执行普通和选定 race 测试，该轮交付时托管强制检查尚未生效。

**交接与恢复条件。** 本次先 G27 后 G28，二者可独立实施和回退。G27 不依赖新门禁，G28 不接管存储算法。联合验收已核对 `session/artifact` 实际依赖、静态违规对照及跨进程普通和 race 测试。基线 P=99,042、T=65,985，`2P−3T=129`，脚本 4,933/4,933 行。两项共享全仓余量，每次实施前重新测量，必要时先在对应范围等价精简。G34 不替当前变更承担超支。

[G01–G28 全仓复审](#g01g28-全仓复审)已复核 G27 的故障与交错、G28 的仓内门禁、主线内容及平台保护实况，并完成联合自检。当时 `main` 要求一次批准，两个 CI 作业未列为必需，管理员可豁免，未查到额外生效规则。后续单独核对 [G28 的托管执行情况](../testing.md#g28-单人仓库主线保护方案)。

## 基线与验收口径

| 观察 | `1025697` 起点 | 后续如何核对 |
|---|---|---|
| 规模与变更集中度 | 588 个业务 Go 文件，16 个至少 500 行。沿第一父提交回看最近 12 次合并，`tui/model.go` 改过 10 次，`app/session_service.go` 8 次，`session/replay.go` 7 次，`runtime/runtime.go` 6 次，`runtime/agent_loop.go` 5 次 | 每次合并与第一父提交比较，按文件计一次。结合真实需求检查哪些改动还会穿过多个无关模块，避免把单纯拆文件当作改进 |
| 回放与恢复 | `session.replay` 357 行，`activeReplayTurn` 24 个字段。完整与元数据路径共用校验，预览与目录各有一处调用丢失上游取消信号 | 同一日志前缀在不同入口做相同的语义判定。追踪批次、主回合状态与独立收尾事实各自的修改者 |
| 回合与交互 | Runtime 56 个字段、205 个方法，`runTurn` 248 行。TUI Model 82 个字段、264 个方法。两类接收者的方法各分布在 49 个生产文件 | 对照具体改动需要理解和修改的状态。复查回合退出时需要手动重置的字段，以及面板内部变化能否限制在相应子模型 |
| 验证成本 | P1 验收为普通 753 项、重点 race 70 项、macOS 冒烟 61 个场景。业务 Go 95,621 行、测试 Go 63,424 行、脚本 4,933 行 | 记录每次变更的实际执行集合、运行时间及净增减。按当时的 `2P >= 3T`，在起点测试行数不变时最多可净减业务 485 行。优先合并重复准备与同风险矩阵，保留独立断言，不放宽策略 |
| 性能 | 采样仍复制完整历史，流式正文在多个边界重复解码，起点未量化成本 | 固定有效后缀及分包对比分配、复制和解析次数，单列身份表和队列成本。实测结果见[第六阶段](#第六阶段历史与事件成本) |

## 八阶段交付顺序

| 阶段 | 事项与实施顺序 | 交付边界 | 退出证据 |
|---|---|---|---|
| 一　Session 回放（已归档） | G08、G05 | 先贯通回放取消，再分离批次验证、回合迁移、投影与恢复决策 | 取消可释放租约且不发布半成品。完整和元数据回放对合法性结论一致，重开只补缺失事实 |
| 二　Runtime 与 Provider（已归档） | G10、G06 | 先核对已启用路径的 Provider 操作，再分离会话依赖与临时回合状态 | 连续回合不串状态，样本只有一次终结，缺少必要能力时在相关副作用发生前失败 |
| 三　工具组（已归档） | G07 → G15 → G16 | 一处决定有序提交，分开结果本身与调用关联验证，收敛静态限额 | 乱序完成仍按原序配对，预算只扣一次，无虚构调用，故障后不重复执行 |
| 四　资源生命周期（已归档） | G09 → G11 | 区分建立流、使用和关闭，明确会话资源的取得、移交、回滚及超时后清理 | 无响应、取消和切换失败均可确认最终关闭，交接前保留源会话及单 writer |
| 五　TUI 状态（已归档） | G13 → G14 | 宿主掌握操作生命周期，子模型拥有局部状态，根模型保留焦点和事件仲裁 | 切换后迟到结果被丢弃，审批抢占、草稿恢复、取消和原生终端恢复通过 |
| 六　历史与事件成本（已归档） | G12、G17 独立 | 限制原生历史复制范围，复用与当前正文绑定的强类型值 | 对照规范请求、缓存指纹、用量、事件顺序和非法输入拒绝，记录测量结果和取舍 |
| 七　职责与 API 清理（已归档） | G18、G19 独立 | 明确 Hook 和 Plan 指令的归属，清理无消费者的工具 API | 核对全平台引用与真实绑定，无反向依赖，权限、指令与工具声明保持一致 |
| 八　全仓复审（已完成） | 汇总 G01–G19，核对新增发现 | 复查生产包、关键链路与变更集中点，区分已解决、保留理由和风险 | [完成标准](#第八阶段的完成标准)已逐项核对，复审时发现的 R01 已由 G20 修复，G22–G26 已复审并归档，后续见[当前决策](#当前决策) |

阶段顺序适配单人连续开发。下图只画技术前置，同一阶段中可独立评审的变更仍各自验收。第一阶段的两个变更都涉及 `replay.go`。G08 先通过验收，G05 沿用其取消回归用例，两项分别记录验证结果。

```mermaid
flowchart LR
  G01["G01 调用 ID"] --> G05["G05 回放义务"]
  G02["G02 异步续轮恢复"] --> G03["G03 不确定结果收口"]
  G03 --> G05
  G01 --> G06["G06 回合状态"]
  G03 --> G06
  G05 --> G07["G07 工具组提交"]
  G06 --> G07
  G10["G10 能力绑定"] --> G07
  G09["G09 流建立与关闭"] --> G11["G11 资源装配与交接"]
  G10 --> G11
  G13["G13 UI 操作生命周期"] --> G14["G14 交互子模型"]
  G05 --> G15["G15 结果校验"]
  G07 --> G15
  G07 --> G16["G16 结果额度"]
  G04["G04 架构门禁"] --> G17["G17 事件解码"]
  G06 --> G17
  G14 --> G17
  G04 --> G18["G18 领域策略归属"]
  G10 --> G19["G19 无用接口清理"]
  G08["G08 回放取消"]
  G12["G12 有效窗口复制"]
```

## 第七阶段职责与 API 清理

2026-12-19 基于 `main@f96e6bc7` 依次完成 [G18 的 14 项任务](../../openspec/changes/archive/2026-12-19-clarify-domain-policy-ownership/verification.md)和 [G19 的 12 项任务](../../openspec/changes/archive/2026-12-19-remove-unused-tool-apis/verification.md)。先固定模式指令、请求与工具目录，再检查权限和删除成本。通过仓库外 overlay 分别还原另一项的源码，验证两项可独立实施。

按 G18、G19 顺序同步主规格并归档。[单一当前契约](../../openspec/specs/architecture/single-current-contract/spec.md)新增 3 条要求、10 个场景，[工具调用](../../openspec/specs/tool/invocation-loop/spec.md)新增 2 条要求、6 个场景。原有要求和场景均保留。严格校验归档前通过 82 份规格和 2 个变更，归档后通过 82 份规格，活动变更为 0。

| 变更 | 技术前置与增量规格 | 负责范围 | 保持不变 |
|---|---|---|---|
| [G18 设计](../../openspec/changes/archive/2026-12-19-clarify-domain-policy-ownership/design.md) | G04，`architecture/single-current-contract` | 配置入口解析工具别名，领域持有规范身份与匹配。Runtime 根据冻结引用生成阻断摘要，TUI 按规范范围定位。上下文规划与普通采样共用固定指令 | Hook 触发与执行范围、指纹、恢复、项目指令、工具目录、压缩摘要及缓存 |
| [G19 设计](../../openspec/changes/archive/2026-12-19-remove-unused-tool-apis/design.md) | G10，`tool/invocation-loop` | 清理旧只读策略及无调用方的解析和错误辅助，验证真实策略。区分模式拒绝、后项策略拒绝和持久化后的任务拒绝 | 能力集合、默认权限、调度屏障、批准和任务结果。直接对照阶段起点的请求 |

**实现复核**　G18 修复 Hook 声明消失后仍保留旧确认的问题，固定来源 revision 和默认模式摘要字段的省略行为。G19 核对任务执行开始、持久化结果和进度通知的身份与来源，校正输入限制和预算失败的验证条件。

**联合回归**　全仓检查、全量 race 和 macOS 原生 smoke 通过。九个包的 46 个顶层用例无跳过，六份固定请求和 Plan 原文与 `f96e6bc7` 一致。真实双协议兼容端点通过 Plan 读取、任务更新与跨进程恢复，详见[验收记录](../../openspec/changes/archive/2026-12-19-remove-unused-tool-apis/verification.md#实现复核与最终联合回归)。

| 交叉点 | 验收依据 |
|---|---|
| 目录与模式 | 双协议默认十项、Plan 七项的顺序和指纹保持。工具、Stop 和自动压缩后继续原 Plan 操作，摘要单独使用禁用调用的完整目录。批准方案后的新操作回到默认模式，仍需独立批准工具 |
| 恢复与传输 | 同一协议按相同模式和历史比较完整规范请求、原生项、配对和缓存内容。单独检查连接复用时的增量和重连后的完整输入。历史变更调用可恢复，不能扩大当前 Plan 的能力 |
| Hook 与权限 | 进程内信任、执行范围、文件委托和工具审批分别验证。工具计划按冻结引用补偿，已有结果原样复用，第二次恢复不追加相同事实或重跑脚本 |
| 拒绝与任务投影 | Plan 模式拒绝和默认模式后项策略拒绝均无部分提交。已持久化的任务被拒绝时，正常写入下只有一次配对输出，先前任务内容和来源序号保持 |
| 成本与收尾 | `2P−3T` 起点 49，复核后 G18 单独为 136，G19 单独为 5，两项合并实测 92。`make test-ratio` 通过。合入后作为第八阶段复审基线 |

## 第六阶段历史与事件成本

2026-12-19 基于 `main@7599be2b` 创建两个独立变更。G12 完成 18/18 项任务，G17 完成 16/16 项任务。两项均通过独立自检、实现复核和联合回归。

按 G12、G17 顺序同步主规格并归档。[原生历史持久化](../../openspec/specs/provider/native-history-persistence/spec.md)新增 3 条要求、15 个场景，[回合事件](../../openspec/specs/runtime/chat-turn/spec.md)新增 3 条要求、11 个场景。原有要求和场景均保留。严格校验归档前通过 82 份规格和 2 个变更，归档后通过 82 份规格，活动变更为 0。

**实现复核**　G12 把恢复条目与分界留在私有状态，拒绝用错配分界投影，确保失败或末尾取消后能干净重试。G17 在复制时释放过期正文引用，避免从错误的控制项分支取得可写载荷。满队列下分别验证推理和正文的取消处理。

**独立验收**　[原生窗口](../../openspec/changes/archive/2026-12-19-limit-active-native-history-copies/verification.md)在双协议自动压缩与恢复用例中把完整快照从 26 次降到 8 次，保留 6 次预检、2 次实际压缩。在 256 组归档前缀下，Responses 与 Messages 采样分配字节中位数复测分别下降 91.1% 和 90.4%。[正文事件](../../openspec/changes/archive/2026-12-19-reduce-stream-event-decoding/verification.md)在隔离控制项的可写字节后，标准未改写正文的严格解析从单次 4 次、流式与 TUI 5 次降至 0 次。保留原有信封校验及输出次数。

| 变更与增量规格 | 负责的决定 | 固定的对照 |
|---|---|---|
| [G12 设计](../../openspec/changes/archive/2026-12-19-limit-active-native-history-copies/design.md) · [原生历史](../../openspec/changes/archive/2026-12-19-limit-active-native-history-copies/specs/provider/native-history-persistence/spec.md) | 普通读取只复制活动窗口，保留真实采样前驱、跨分界身份和工具配对。单列压缩预检、实际压缩、恢复及常驻状态的成本 | 固定摘要、有效后缀和事件分包，改变归档长度。按同一历史核对持续与恢复请求、体量、用量和缓存 |
| [G17 设计](../../openspec/changes/archive/2026-12-19-reduce-stream-event-decoding/design.md) · [回合事件](../../openspec/changes/archive/2026-12-19-reduce-stream-event-decoding/specs/runtime/chat-turn/spec.md) | 只复用与当前字节严格绑定的正文，隔离可写副本。保留身份、时序、推理和清理校验 | 固定历史、提交与正文，改变分包。分别核对 TUI、流式和单次 headless 的解码、分配、存活内存和输出 |

**采纳依据**　先测量两组原始基线，完成 G12 后固定相同历史复测 G17。两家四条历史路径与三个宿主正文路径的分配均五对下降。保留按唯一身份数增长的前缀表、正文的不可变副本和控制项隔离成本。完整历史查询、压缩和恢复仍有全量工作。

**[联合回归](../../openspec/changes/archive/2026-12-19-reduce-stream-event-decoding/verification.md#联合回归)**　全量 race 785 项通过，两家真实兼容协议均完成工具续轮、压缩、恢复、流式中断与重开。另复用[自动压缩](../../internal/app/auto_compaction_test.go)、[缓存与续写](../../internal/app/cache_e2e_test.go)、[会话内恢复](../../internal/app/chat_resume_e2e_test.go)和[单次与流式输出](../../internal/app/headless_e2e_test.go)的本地协议服务。固定相同提交与工具结果，比较持续运行和中断恢复，再单独改变正文分包。请求、指纹和用量按同一历史对照，展示按同一分包对照。确认取消后能重开、没有残留事件或重复提交。两项性能分别按独立测量记录。

**验证成本**　提案时业务 Go 97,730 行、测试 Go 64,962 行，`2P - 3T = 574`。业务行数不变时两项合计最多净增 191 行测试 Go。脚本已用 4,933/4,933 行。优先复用现有样本与应用链，计数和计时分开，原始基准和剖析留在忽略目录。

## 第五阶段 TUI 状态治理

2026-12-19 基于 `main@3261c7c` 创建两份变更并完成源码与设计交叉复核。共 8 条增量要求、45 个场景。G13 完成 24/24 项任务，G14 完成 29/29 项任务，[G13 独立验收](../../openspec/changes/archive/2026-12-19-move-ui-operation-contexts-to-host/verification.md)和 [G14 独立验收与联合回归](../../openspec/changes/archive/2026-12-19-separate-tui-interaction-models/verification.md)均通过。

按 G13、G14 顺序完成主规格同步与归档。[聊天](../../openspec/specs/tui/basic-chat/spec.md)新增 5 条要求、29 个场景，[转录](../../openspec/specs/tui/tool-transcript/spec.md)新增 3 条要求、16 个场景。两份主规格逐段核对，原要求和场景均保留。严格校验归档前通过 82 份规格和 2 个变更，归档后通过 82 份规格，活动变更为 0。

**验证成本**　设计时实测业务 Go 96,763 行、测试 Go 64,455 行，`2P - 3T = 161`。实现复核后分别为 97,730 行与 64,962 行，`2P - 3T = 574`。复用了接纳屏障、转录查询、切换和终端场景，测试脚本仍为 4,933 行，预算不变。

| 变更与增量规格 | 负责的决定 | 交给下一项的边界 |
|---|---|---|
| [G13 设计](../../openspec/changes/archive/2026-12-19-move-ui-operation-contexts-to-host/design.md) · [聊天](../../openspec/changes/archive/2026-12-19-move-ui-operation-contexts-to-host/specs/tui/basic-chat/spec.md) · [转录](../../openspec/changes/archive/2026-12-19-move-ui-operation-contexts-to-host/specs/tui/tool-transcript/spec.md) | app 独占短操作的登记和归还。区分交付、接纳与快照，按真实目标停止。替换主线时同步撤销补读，接受候选时封闭来源入口 | 沿用 G11 的关闭顺序，保留 Runtime 接纳点。交付经独立验证的操作入口和身份规则，暂不搬迁界面状态 |
| [G14 设计](../../openspec/changes/archive/2026-12-19-separate-tui-interaction-models/design.md) · [聊天](../../openspec/changes/archive/2026-12-19-separate-tui-interaction-models/specs/tui/basic-chat/spec.md) · [转录](../../openspec/changes/archive/2026-12-19-separate-tui-interaction-models/specs/tui/tool-transcript/spec.md) | 主线、详情和视口保留各自状态，共用四页预算。按内容变化使页面失效，隔离编辑与补全、审批与问卷及面板的局部写入。根模型仲裁焦点、草稿结算和控制事件 | 复用 G13，保持唯一控制消费者和宿主端口。记录仍需解码的事件边界，交给 G17 评估 |

**实施与验收顺序**

1. G13 先独立验收。对照交付前与接纳后取消、接纳与快照之间的关闭、压缩后读取最新页、来源退役时的延迟命令。检查控制流背压和最后一次操作结束前的资源所有权。G14 以该结果为实施基线。
2. G14 按状态逐批迁移写入者。检查相同游标内容变化、反向翻页、缓存替换和补读预算。验证按键不穿透、恢复草稿不回滚新事实、缩放不发起查询。比较根字段、接收者分布及具体职责，保留必要的全局仲裁。
3. 两项独立验收后复核并修正接纳与启动之间的停止、终态撤销、阻塞交互抢占与转录阅读。普通和全量 race 各 782 项通过，逐项核对其中 33 项联合场景。macOS 原生冒烟 61 项通过，真实双协议兼容端点完成续写和切换。

## 第四阶段资源生命周期治理

2026-12-19 基于 `main` 合并提交 `2913635` 创建两个 OpenSpec 变更并完成设计复核。共 6 条增量要求、23 个场景，含实现复核在内，G09 完成 17/17，G11 完成 26/26。两次独立自检通过，复核后完成 773 项普通测试、72 项重点 race、773 项全量 race 与 61 项 smoke。G11 同时依赖已归档的 G10，沿用 G05 的恢复决策。

第四阶段按 G09、G11 顺序完成主规格同步与归档。[HTTP 流传输](../../openspec/specs/provider/http-stream-transport/spec.md)新增 3 条要求和 10 个场景，[宿主输入控制](../../openspec/specs/runtime/input-control/spec.md)新增 3 条要求和 13 个场景。OpenSpec 严格校验归档前通过 82 份规格和 2 个变更，归档后通过 82 份规格，活动变更为 0。

| 变更与增量规格 | 治理前的缺口 | 交付边界 |
|---|---|---|
| [G09 设计](../../openspec/changes/archive/2026-12-19-bound-stream-opening-and-close/design.md) · [HTTP 流传输](../../openspec/changes/archive/2026-12-19-bound-stream-opening-and-close/specs/provider/http-stream-transport/spec.md) | Resty 返回前可能等不到响应头或卡在压缩头初始化。原先关闭返回时无法确认全部读写退出及空闲连接池释放 | HTTP 建立有独立的五分钟预算，交接后撤销。单流排空时该登记已解除，客户端关闭还要等输出关闭并释放自有池，不等待 Runtime、宿主或 writer |
| [G11 设计](../../openspec/changes/archive/2026-12-19-separate-chat-resource-lifecycles/design.md) · [宿主输入控制](../../openspec/changes/archive/2026-12-19-separate-chat-resource-lifecycles/specs/runtime/input-control/spec.md) | 单次输出可能在进入应用关闭流程前等待终态，流式宿主内部也可能先于父取消发起停止。装配、候选与已运行会话的清理责任需要分开 | 同一会话从宿主观察到终止开始共享五秒等待预算。先停止准备与接纳，继续排空，必要时关闭 Provider。最终释放 writer、租约和自有根 |

**设计复核结论**

- G09 在已接纳请求上保留同一份取消登记，直接核对调用方取消，避免子请求稍后才取消时交付失效响应。单流排空和客户端等待各有独立的完成条件。建立到期为解阻发出的取消不能把采样错误或 Hook 观测改成用户取消。
- **已确认的行为变化**　G09 禁止 HTTP SSE 自动重定向。使用跳转地址的网关需要改用最终 API 前缀。本地 307 对照中，零重试仍会发出两次 POST，治理后原端一次、目标端零次。
- G11 将流式故障停止提前到可能阻塞的描述符关闭之前，取消未接纳的附件准备。输入输出分别响应取消，关闭失败独立结算。由同一清理方执行升级和最终释放，保留原始错误与清理证据，机器流已报告失败后不再重复写出。
- G11 区分首次浏览的自有资源、终端共享资源和候选私有资源。交付前复核操作与会话两个生命周期。预览取消不能打断恢复。创建候选被撤销时仍保留发布结论和两个真实 ID，发布不确定的目标不能激活。

**联合验收**　[G09 验收记录](../../openspec/changes/archive/2026-12-19-bound-stream-opening-and-close/verification.md)提供建立到期、交接及关闭的对照。[G11 验收记录](../../openspec/changes/archive/2026-12-19-separate-chat-resource-lifecycles/verification.md)覆盖宿主升级、真实 HTTP 取消和跨进程租约。四项本地联测均只有一次请求、一个失败终态，正常和故障退出都能收回资源。DeepSeek 两种兼容协议均验证了新进程续写、首个增量后关闭会话，以及中断后的再次恢复。

## 第三阶段工具组治理

2026-12-18 创建三份提案。2026-12-19 基于 `62df5c9` 完成设计复核，按 G07、G15、G16 顺序实施并独立验收，49/49 项任务全部完成。实现复核和联合回归通过后，按相同顺序同步三份主规格并归档。G15 同时依赖已归档的 G05。

| 交接 | 负责的决定 | 不得越过的边界 |
|---|---|---|
| [G07 工具组](../../openspec/changes/archive/2026-12-19-isolate-tool-group-commit/design.md) | 控制每个位置的准入、安装和票据生命周期。收齐同步终态才配对，原生输出安装成功后激活有效观察 | G06 保留回合推进和终态，G10 提供 Provider 绑定，G05 提供恢复计划。组不解释磁盘形状或计算静态上限 |
| [G15 结果校验](../../openspec/changes/archive/2026-12-19-separate-tool-result-validation/design.md) | Session 验证完整行，Tool 核对真实输入。G07 的在线候选失配与 G05 的已存记录损坏分别收口 | 不推断执行事实，不接管票据、扣费、修尾或输出提交 |
| [G16 结果限额](../../openspec/changes/archive/2026-12-19-centralize-tool-result-limits/design.md) | Tool 统一十项能力的预览上限。在线取当前票据或账本，回放按序核账，补偿使用原计划或安全额度 | 不改变 G07 的提交点、G15 的字段归属或已有额度。`internal/tool/result.go` 的在线和行内检查共用一个上限来源 |

**主规格同步结果**　G07 向 [tool/invocation-loop](../../openspec/specs/tool/invocation-loop/spec.md) 新增 2 条要求和 11 个场景。G15 向 [session/jsonl-store](../../openspec/specs/session/jsonl-store/spec.md) 新增 2 条要求和 10 个场景。G16 向 [tool/result-budget](../../openspec/specs/tool/result-budget/spec.md) 新增 2 条要求和 9 个场景。共新增 6 条要求和 30 个场景，保留所有原有条款。严格校验归档前通过 82 份规格和 3 个变更，归档后通过 82 份规格，活动变更为 0。

**设计复核结论**

- G07 中门禁拒绝与结果可以同批确认，本地投影仍可能失败。区分回执、已安装结果和允许配对三个条件。文件读取证据按路径代次激活，禁止同组未发布的 Read 直接授权 Write。
- G15 中 Grep 的 `content` 分支可能在转换时丢失非零 `count`，需要在完整行检查。一个合法模式与真实请求模式不符则要等到关联检查。已落盘的冲突不允许被在线错误结果替代。
- G16 的 Skill 静态回退遗漏在当前生产调用链中未发现在线入口。恢复不能以空账本代替授权。回放时分别验证普通单段、仅 Pre、已有 Post 计划的结果。恢复补偿不得忽略冻结错误或重复添加说明。

**实现与验收**

- G07 将跨样本状态留给回合。每组只持有一份原序调用和一份定位索引。复现并修复 started 已持久化后投影失败导致的 Exec 漏派发及只读错误被覆盖。已接纳项各派发一次取消，未接纳项零执行。
- G15 分开完整行与真实输入校验，移除虚构调用。重算 checksum 后的非法 Grep 内容计数在读取时拒绝，合法但与请求错配的模式在两种回放时拒绝。搜索结果不匹配时不能发布捕获。
- G16 统一十项能力限额。缺少账本或票据失效时拒绝新调用。普通结果保留存量额度，同步反馈按实际增量结清，补偿沿用原计划且实际不超过 1 KiB。

**[第三阶段联合验收](../../openspec/changes/archive/2026-12-19-centralize-tool-result-limits/verification.md#第三阶段联合验收)**

复核修复了相邻调用重复回执仍能派发、结果行与真实执行事实不符、无 Post 计划的补偿额度可漂移等问题。普通测试与全量 race 各 769 项，原生 macOS 冒烟 61 项通过。183 份固定日志的读取和回放判断与起点一致，133 个结果的重编码前后逐字节相同。双协议本地服务核对原生顺序、规范请求和缓存指纹。DeepSeek 两个兼容端点验证同组 Read 和 Grep 在保存一项、两项结果后中断的恢复和重复重开。相对 `62df5c9`，业务 Go 由 96,342 行变为 96,401 行，测试 Go 由 64,225 行变为 64,226 行，`2P - 3T = 124`，脚本 4,933/4,933 行。

## 第八阶段的完成标准

1. 从最近的真实改动中各选一次恢复分支调整、工具规则调整、交互面板调整，沿生产调用链列出必须改动的模块、状态写入点及清理方，与起点比较。若上层仍需组合多个内部标志推导同一决策，说明剩余耦合并安排处置。
2. 沿提交前取消、接纳后取消、Sync 结果不确定、进程中断、再次恢复、会话移交失败逐项核对副作用次数、提交顺序与资源归属。核对两家 Provider 的原生顺序、请求字节、指纹和用量，复查日志保密、权限与严格解码。
3. 复查依赖图、公开接口的真实消费者、测试成本与性能证据。对照下文覆盖索引和每项验收记录，逐项核对主规格、架构文档及可执行回归。尚未解决的正确性或资源所有权问题单独列明，不以关闭 change 数量判定全仓完成。

## 第八阶段复审结论

2026-12-19，工作树 `4ba2f173` 与 `main@9985f2f2` 的 Git tree 同为 `52183ebd`。G01–G19 的 310 项任务完成，44 条需求、214 个场景与 13 份相关主规格逐段核对一致。复审时 82 份主规格严格校验通过，活动变更为零。归档只说明原范围已验收，以下新增发现另行跟踪。

### 三条真实改动路径

| 样本 | 起点与当前决策 | 事实写入和退出责任 | 剩余耦合 |
|---|---|---|---|
| 工具后异步续轮（G01–G03、G05、G08） | 起点分别暴露三个主恢复字段。现在同轮 Provider 身份先核对，[续轮接纳与 EOF 分类](../../internal/session/replay_turn.go)将完整续轮转成待采样，末尾只给出一个主结论。已配对不确定结果保留失败原因 | 完整和元数据回放共用判定，响应取消。App 在原 lease 内验证再接管，writer 只补缺失事实，不重跑已执行工具 | R03 本地身份与 R04 独立收尾义务 |
| 结果额度与补偿（G06、G07、G10、G15、G16、G19） | 原有 Runtime 额度分支和虚构调用已移除。先绑定实际 Provider 操作，`turnRun` 持账本，`toolGroup` 顺序安装，[Tool 票据](../../internal/tool/result_ticket.go)核算基础与反馈额度 | 已接纳的只读任务等 worker 退出，结果按调用顺序 Sync。调用负责关闭票据，Session 核对真实来源与已冻结计划。无 Post 计划的补偿额度为 1 KiB。四项无用工具 API 已删除 | R02 组收尾和 R06 清理结果 |
| Hook 面板刷新（G13、G14、G18） | 原匹配范围依赖字符串，声明消失可能留下确认。外部解析归扩展，领域持有结构化作用域，Plan 指令归上下文。[面板安装视图](../../internal/tui/hook_declarations.go)按声明身份重定位并撤销失效确认 | 根模型分派和仲裁焦点，面板更新局部选择，宿主停止接纳、撤销并等待命令，退役后旧结果不得改写新实例 | [G26](#g26-独立实施) 已修复 R05。面板负责浏览期状态，根只组合真实操作与切换条件 |

### 故障、依赖与成本

- **提交与恢复。** [writer](../../internal/session/writer.go) 接纳前取消不写入，接纳后等待确定结果。Sync 不确定即封锁后续写入。进程中断后按 Ready、Started、Result、Post 和原生配对事实补缺，再次重开不重复副作用。[会话交接](../../internal/app/picker_owner.go)接受前可撤销候选并归还许可，接受后由原 owner 完成退役，失败时清理仍持有的资源。双协议连续与恢复请求字节、原生顺序、请求和原生指纹、用量状态以及权限、保密和严格解码回归通过。
- **R01 已复现。** G09 的 SSE 禁止重定向、建立预算与真实读取关闭有效，G11 的装配和退役所有权保留。另以 macOS 原生 CLI、隔离目录、本地 SSE 和真实管道验证单次入口。下游不消费但保持连接，SIGTERM 后 6.2 秒，`--json` 已有 `turn_failed`、`--print` 已有 `turn_completed`，两者仍存活并持有 lease，恢复消费才退出。stdin 已被读取但写端不关闭时取消后 5.5 秒仍存活，尚无会话或网络请求。上述时间是观察值。现有[断管用例](../../internal/app/headless_e2e_test.go)只让写入返回错误。
- **结构。** 相比 `1025697`，业务 Go 文件 588→626，至少 500 行的文件 16→11，最大文件 1,455→741 行。`replay` 357→31 行，`activeReplayTurn` 24→19 个字段，`runTurn` 248→29 行。Runtime 字段 56→51、方法 205→121，Model 字段 82→50、方法 264→205，后者仍横跨 51 个文件。近 12 次第一父提交中 `tui/model.go` 10→5 次、`app/session_service.go` 8→6 次、`session/replay.go` 7→3 次、`runtime/runtime.go` 6→4 次、`runtime/agent_loop.go` 5→3 次。两段工作负载不同，待功能开发后再观察。
- **依赖与成本。** G04 主要门禁通过。darwin/arm64、linux/amd64、windows/amd64 的 CLI 均可达 29 个生产包、114 条内部直接依赖边，未见中间层反向依赖宿主。G12、G17 沿用[第六阶段实测](#第六阶段历史与事件成本)，256 组前缀下两家采样分配分别下降 91.1% 和 90.4%，四条日常路径归档复制与逐条重验为零。标准未改写正文复用构造值，改写后严格解析。此次未重跑基准。
- **复审验证。** macOS arm64 的 `make verify` 57.997 秒，普通 785、重点 race 72 项通过，归档点名的 271 个测试名称均有通过记录。`make smoke` 37.694 秒，56 个 PTY 恢复终端，另 5 个插件场景通过。全量 race、46 个联合用例和两种 DeepSeek 兼容端点沿用[第七阶段验收](../../openspec/changes/archive/2026-12-19-remove-unused-tool-apis/verification.md#实现复核与最终联合回归)。本轮未访问官方托管模型，未做 Linux、Windows 原生验收。

## 复审后的治理计划

已优先复现 G20。隔离首版超出比例门 6 行测试，按预案先独立验收 [G21](../../openspec/changes/archive/2026-12-19-reduce-redundant-test-cost/verification.md)，首轮净减 66 行测试。实现复审补齐缓存策略、压缩和恢复投影检查，独立净减 103 行，余量从 92 增至 401。[G20](../../openspec/changes/archive/2026-12-19-cancel-single-headless-io/verification.md) 随后完成，R01 复现路径已修复，两项联合回归通过，已于 2026-12-19 同步[单次 Headless 输出](../../openspec/specs/headless/text-output/spec.md)与[测试执行](../../openspec/specs/engineering/test-execution/spec.md)主规格并归档。G22–G26 基于合入后的 `f8e66ef8` 分别提出，已完成联合设计复审。已按 G22、G23、G24、G25 顺序完成实施、验收和归档。G26 在此基础上独立完成实施、复审、验收和归档。下表记录实际状态。

| 事项与来源 | 前置与职责 | 退出证据 |
|---|---|---|
| **P1 G20 / R01 已归档** [cancel-single-headless-io](../../openspec/changes/archive/2026-12-19-cancel-single-headless-io/proposal.md) · [任务 18/18](../../openspec/changes/archive/2026-12-19-cancel-single-headless-io/tasks.md) | 沿用 G09、G11。单次 CLI 持有可中止的管道 I/O，运行器串行交付，App 负责升级和最终清理 | 真实 stdin、JSON 增量和已完成文本在对端保持打开时可取消。首帧、终态和错误出口同受控，健康输出保留终态，重开无重复提交。方向错误在接纳前失败，macOS 命名 FIFO 可感知对端关闭 |
| **P2 G21 / R07 已归档** [reduce-redundant-test-cost](../../openspec/changes/archive/2026-12-19-reduce-redundant-test-cost/proposal.md) · [任务 19/19](../../openspec/changes/archive/2026-12-19-reduce-redundant-test-cost/tasks.md) | 独立精简重复测试准备。固定风险、消费者与实际成本，保护 G20 及现有并发、恢复、原生协议和权限回归 | 同基线业务行数不变，测试净减少，独立断言仍命中，脚本、fixture、测试发现及 race 口径不变，交付快照通过质量门 |
| **P2 G22 / R03 已归档** [enforce-thread-invocation-identity](../../openspec/changes/archive/2026-12-20-enforce-thread-invocation-identity/proposal.md) · [设计](../../openspec/changes/archive/2026-12-20-enforce-thread-invocation-identity/design.md) · [任务 12/12](../../openspec/changes/archive/2026-12-20-enforce-thread-invocation-identity/tasks.md) | 承接 G01、G05、G07。保留同轮 ProviderCallID，从完整回放的 Ready 身份和本次激活已提交的增量判重。尚未观察到随机碰撞 | 跨轮、压缩、恢复及继承前缀的重复本地 ID 在整批提交前被拒绝，不重抽。未接纳候选可重用，合法跨轮 Provider ID 不受影响 |
| **P2 G23 / R02 已归档** [centralize-runtime-failure-decisions](../../openspec/changes/archive/2026-12-20-centralize-runtime-failure-decisions/proposal.md) · [设计](../../openspec/changes/archive/2026-12-20-centralize-runtime-failure-decisions/design.md) · [任务 14/14](../../openspec/changes/archive/2026-12-20-centralize-runtime-failure-decisions/tasks.md) | 在 G22 后收敛 G03、G06、G07 的失败判断。区分执行封锁、writer 健康、调用安装及组配对，由回合消费一次终态决定 | 故障覆盖结果、Post、原生配对和终态间隙。附加错误不能继承记账许可，不重复追加、执行或通知 |
| **P2 G24 / R04 已归档** [encapsulate-session-recovery-obligations](../../openspec/changes/archive/2026-12-20-encapsulate-session-recovery-obligations/proposal.md) · [设计](../../openspec/changes/archive/2026-12-20-encapsulate-session-recovery-obligations/design.md) · [任务 14/14](../../openspec/changes/archive/2026-12-20-encapsulate-session-recovery-obligations/tasks.md) | 在 G23 后对齐失败前缀，沿用 G05、G08。Session 汇总主结论和独立义务，App 按原顺序接管，分别报告可能修改、实际提交、不确定和清理结果 | 只有压缩后 SessionStart 未完成时预览仍准确。完整与元数据回放判定一致，候选取消和部分成功后再次恢复不漏报、不重做 |
| **P2 G25 / R06 已归档** [complete-resource-close-reporting](../../openspec/changes/archive/2026-12-20-complete-resource-close-reporting/proposal.md) · [设计](../../openspec/changes/archive/2026-12-20-complete-resource-close-reporting/design.md) · [任务 16/16](../../openspec/changes/archive/2026-12-20-complete-resource-close-reporting/tasks.md) | 承接 G11、G20。WSClient 汇总退役连接的关闭结果。Exec 与搜索在发布前结算数据，Store 汇总资源清理。尚无泄漏实证 | 确定性故障下每个失败有明确接收者，数据未确认不给引用，资源归还不改写业务结果。其余资源继续清理，最终报告安全可见 |
| **P2 G26 / R05 已归档** [narrow-tui-root-coordination](../../openspec/changes/archive/2026-12-20-narrow-tui-root-coordination/proposal.md) · [设计](../../openspec/changes/archive/2026-12-20-narrow-tui-root-coordination/design.md) · [任务 13/13](../../openspec/changes/archive/2026-12-20-narrow-tui-root-coordination/tasks.md) | 承接 G13、G14、G18。以 Hook 浏览器为例收回刷新、管理请求及退出状态，根模型保留焦点和跨面板协调 | 关闭后旧 Busy 不再影响交接和来源查看，真实限制仍有效。覆盖审批抢占、插件返回、迟到消息、草稿与终端恢复 |

**首批复审实测。** 起点 P=97,960、T=65,276，`2P−3T=92`。G21 独立 ΔP=0、ΔT=−103。G20 增加 388 行业务和 359 行测试。合计 P=98,348、T=65,532，余量 100，脚本仍为 4,933/4,933。回退时必须重新计算整树，单独撤回 G21 会使比例不达标。未削弱回归或调整门槛。详见[联合验收](../../openspec/changes/archive/2026-12-19-cancel-single-headless-io/verification.md#联合回归)。

### G22–G26 的实施顺序与交接

- **G22 → G23 → G24 顺序交付。** G22 在恢复和分支首次激活时都交付历史身份，验证整组拒绝、Sync 未确认、Finalize 失败、已安装后投影失败。G23 区分当前调用的必要 Post 收尾和全组配对资格，交付 Ready 未配对、结果已提交待 Post、已配对待封存和已有终态四类真实日志前缀。G24 只从日志重建义务，不能复用上一实例的失败判断。完成恢复不清空 G22 的身份。
- **G25 分两条路径验收。** WebSocket 退役可独立推进。只读批次的派发和等待由 G23 负责，G25 保留提交者对捕获器的所有权，区分发布前保存失败和独立清理失败。若需同改 `readonly_batch.go`，先落定 G23 的退出顺序。G24 负责解释交接结果，G25 交付关闭事实。接收前验证候选清理和回源，接收后验证实际来源退役失败时不挂载目标。后完成的一方补联测，不要求未激活候选执行外部请求。
- **G26 独立实施。** G24 负责让匹配的恢复取消回执保留目标修改与不确定性说明。G26 只收拢 Hook 面板状态、请求关联、交接发起与 `PickerFresh` 接收前的忙碌判断。G24 已独立验证提示，G26 复用相同交接路径联测。App 保留接管决策，Runtime 保留最终许可。
- **每项单独核算成本。** 在当时整树上用 `make test-ratio` 复测。按四项实施前的余量计算，实施后须满足 `100 + 2ΔP − 3ΔT ≥ 0`。相对起点，若业务行数不变，五项合计最多净增 33 行 Go 测试，脚本无余量。优先复用现有故障注入、真实前缀和双协议回归，不为满足比例增加无关代码。每项保留净成本、实际耗时与未覆盖环境。
- **分项记录进度。** 各项通过独立验收后再同步对应主规格。归档时同时更新本表、其他变更中的相互引用和剩余联测项。仅有提案、设计或既有代码的测试通过记录不能作为实施完成证据。

### G22–G25 联合复审

2026-12-20 在 `f8e66ef8` 基础上完成 56 项任务。每项独立运行 OpenSpec 严格校验、分支和差异检查、`make verify` 与 macOS arm64 原生 `make smoke`。四次均覆盖 73 项选定 race 和 61 个冒烟场景，每次都有 56 个终端恢复回执及 5 个插件场景。

| 变更及证据 | 普通测试 | verify / smoke（秒） | ΔP / ΔT | 整树 2P−3T |
|---|---:|---:|---:|---:|
| [G22 身份](../../openspec/changes/archive/2026-12-20-enforce-thread-invocation-identity/verification.md) | 790 | 72.799 / 35.248 | +40 / +47 | 39 |
| [G23 失败决策](../../openspec/changes/archive/2026-12-20-centralize-runtime-failure-decisions/verification.md) | 790 | 72.820 / 36.264 | +95 / +21 | 166 |
| [G24 恢复](../../openspec/changes/archive/2026-12-20-encapsulate-session-recovery-obligations/verification.md) | 791 | 74.958 / 34.527 | +83 / +63 | 143 |
| [G25 资源归还](../../openspec/changes/archive/2026-12-20-complete-resource-close-reporting/verification.md) | 793 | 71.671 / 35.934 | +87 / +102 | 11 |
| [实现复审修复](../../openspec/changes/archive/2026-12-20-complete-resource-close-reporting/verification.md#实现复审) | 795 | 73.813 / 34.771 | +129 / +80 | 29 |

**联合复审后的修复。** [首轮联合回归](../../openspec/changes/archive/2026-12-20-complete-resource-close-reporting/verification.md#联合复审)覆盖 25 项。再次使用确定性故障注入，补查启动回执与实际派发之间的故障，以及尚未移交的存储资源。

- [G22](../../openspec/changes/archive/2026-12-20-enforce-thread-invocation-identity/verification.md#实现复审) 复验完整回放、分支、跨轮和同批冲突。G23 的失败结算和 G24 的恢复补偿都没有释放已提交身份。
- [G23](../../openspec/changes/archive/2026-12-20-centralize-runtime-failure-decisions/verification.md#实现复审) 修复封锁后仍接纳新工作、同步检查启动投影失败被当作取消、只读捕获返回后跨越封锁追加结果等问题。已接纳的任务仍须派发和等待，缺少有效启动回执不得执行。
- [G24](../../openspec/changes/archive/2026-12-20-encapsulate-session-recovery-obligations/verification.md#实现复审) 修复初次启动遗漏孤儿维护已改变目录的事实。在线候选取消后仍区分目标修改和来源可用性。
- [G25](../../openspec/changes/archive/2026-12-20-complete-resource-close-reporting/verification.md#实现复审) 修复空目录或残缺预留阻塞无关申请，以及存储打开失败时丢失的回滚关闭错误。无法核实身份的目录项仍保守保留。退出、交接和工具输出各自只结算一次。

**联合结论。** 复验覆盖 8 个包的 35 项代表测试，无跳过。普通、选定 race 和原生 macOS 冒烟检查通过，56 项终端恢复和 5 项插件场景全部成功。两个兼容协议各自实测新建及重启续写，核对随机答案、工具配对和完整日志前缀。未发现仍阻断本批验收的正确性或资源所有权问题。R01 另有既往的 [Linux 原生子进程回归](../../openspec/changes/archive/2026-12-19-cancel-single-headless-io/verification.md#linux-联合复验)。本次 Linux 和 Windows 只完成 amd64 交叉构建，未运行全量 race。

**测试成本。** 四项及复审累计业务净增 434 行、测试净增 313 行，最终 P=98,782、T=65,845。复审新增两个顶层测试，其他断言扩入原用例。业务行数不变时最多再增加 9 行 Go 测试。脚本 4,933/4,933，fixture 324 件共 5,177,412 字节，均未增加。后续优先复用现有场景，先测整树余量再安排新增覆盖。不得用无关实现或弱化断言换取预算。

**2026-12-20 归档。** 四项均采用 spec-driven，56/56 项任务完成。G22 同步[会话日志](../../openspec/specs/session/jsonl-store/spec.md)和[工具循环](../../openspec/specs/tool/invocation-loop/spec.md)，G23 同步[回合执行](../../openspec/specs/runtime/chat-turn/spec.md)，G24 同步[预览](../../openspec/specs/session/preview/spec.md)和[恢复](../../openspec/specs/session/resume/spec.md)，G25 同步[连接退役](../../openspec/specs/provider/openai-websocket/spec.md)和[输出存储](../../openspec/specs/session/output-artifacts/spec.md)。共新增 7 条要求和 35 个场景，修订 1 条跨进程配额要求，保留该要求原有的 4 个场景。归档前严格校验通过 87 项，归档后 82 份主规格全部通过。该批归档仅包含 G22–G25。

**复审范围与后续决定。** G22–G25 已通过本批联合验收。G26 主线交付已核实，当时继续暂停新功能开发。以下 P3 的后续范围见 [G27–G34 治理计划](#g27g34-治理计划)，R08 并入 G30，R09 并入 G33，R10 并入 G28。

| 延后项 | 处理依据 |
|---|---|
| R08　Stop 投影 | 两家 `ProjectAssistantSample` 仍经 `Entries()` 深拷贝完整历史。先量化同步和异步 Stop 的长会话成本，保留任意历史样本语义 |
| R09　公开 API | `ParseContentDigest`、`NewInputFileMetadata`、`NewHookRunResult`、`NewAssistantSampleReference`、`ParseSessionID`、`NewSemanticAssistantMessage` 缺少实际引用。逐项区分必要的 typed constructor、应接入的校验入口和可删包装，另审仅测试使用的入口 |
| R10　门禁与文档 | 本次已校正性能起点与 PR #69 状态。后续补查 domain、protocol 直接依赖副作用入口的门禁和正负例，区分包依赖与构造器 I/O |

### G26 独立实施

2026-12-20 基于 `50ed9aaa`，通过真实按键顺序复现 R05。关闭忙碌的 Hook 浏览器后，即使后台工作已结束，Ctrl+G 和 `/resume` 仍被阻止。修复后两个入口无需重开面板，退回输入仍阻止切换。浏览期、请求和挂载代次分别由面板、管理操作和外壳核对。未改变 G24 的恢复提示、G25 的退役责任或 Runtime 许可。

[首轮分项验收](../../openspec/changes/archive/2026-12-20-narrow-tui-root-coordination/verification.md)完成 13/13 项。OpenSpec 严格校验通过 83 项。`make verify` 用时 72.758 秒，797 项普通测试、73 项选定 race 通过。原生 macOS arm64 `make smoke` 用时 35.879 秒，56 项终端恢复、5 项非终端插件场景均通过。另行复验 TUI、Runtime、App 29 项，均通过。

首轮业务 Go 净增 163 行，测试净增 93 行。整树 P=98,945、T=65,938，`2P−3T` 从 29 增至 76。脚本、固定样本与默认 race 清单未变。

**[实现复审](../../openspec/changes/archive/2026-12-20-narrow-tui-root-coordination/verification.md#实现复审)。** 补齐推理设置与反馈的独立结算、插件重载后声明与摘要的定位、未命名新根的接收。三个问题均已复现并修复。G26 累计业务 Go 净增 260 行、测试净增 140 行，整树 P=99,042、T=65,985，余量 129。脚本、固定样本和 race 清单不变。

复审后严格校验 83/83。`make verify` 通过 798 项普通测试和 73 项选定 race，耗时 69.951 秒。原生 macOS `make smoke` 通过 61/61，耗时 35.605 秒。TUI、Runtime 与 App 联合回归通过 35/35。DeepSeek 两种兼容协议各完成一个真实回合，覆盖新建、忙碌时浏览 Hook、返回草稿、查看来源及双向恢复。

**2026-12-20 归档。** G26 采用 spec-driven，13/13 项任务完成。[基础聊天](../../openspec/specs/tui/basic-chat/spec.md)新增 1 条要求、3 个场景，约束面板失效后的控制、切换和焦点恢复。[Hook 浏览器](../../openspec/specs/tui/hooks/spec.md)新增 1 条要求、4 个场景，明确刷新、操作回执、导航和管理限制。两份主规格原有条款均保留。归档前严格校验通过 83 项，归档后通过 82 份主规格，活动变更为 0。

**2026-12-20 主线补交。** [PR #71](https://github.com/cutejiuges/easycode/pull/71) 合入时的分支提交为 `50ed9aaa`。[PR #72](https://github.com/cutejiuges/easycode/pull/72) 随后合入该开发分支，`main@0c6424f0` 仍与 G25 的文件树一致。[PR #73](https://github.com/cutejiuges/easycode/pull/73) 直接以 `main` 为目标，保留 G26 原提交 `d2acc17d`。合并提交 `5cda2afd` 与补交版本 `96f716ac` 的文件树相同，已核对全部 35 个文件，包括实现、回归、两份主规格、完整归档及文档。

## P1　实施、验收与归档

2026-12-17 基于 `642f0aa` 完成 43/43 项任务并归档 G01–G04。四份主规格已同步。归档前 OpenSpec 严格校验通过 86/86 项，含 82 份主规格和 4 个活动变更。归档后活动变更为 0，主规格严格校验通过 82/82 项。

**实现复查。** G01 在异步续轮后仍拒绝回合内重复 ID。G02 将恢复后的原生历史与中断前实际请求逐项对照。G03 修复同步 Pre 检查结果已提交但活动仍显示运行中的问题。G04 在同一 JSON 元素跨次读取时响应取消，补齐命名容器、共享解码步骤和预留身份指针检查，排除普通业务词及额外元数据读取的误报。复查未新增协议、持久化字段、默认 race 或冒烟场景。

**复查验收。** 四个 change 的五段增量要求与四份主规格逐项一致。`make verify` 通过普通测试 753 项和重点 race 70 项，耗时 69.066 秒，其中架构包 4.277 秒。另选 6 项关键回归执行 race，四个包均通过。原生 macOS `make smoke` 通过 61 个场景，耗时 35.018 秒，56 个 PTY 场景均恢复终端，另有 5 个插件场景。复查较首次验收净增业务 Go 8 行、测试 Go 103 行，当前为 95,621 和 63,424 行，比例 1.5076:1，脚本仍为 4,933 行。使用本地双协议服务和故障注入，未执行全量 race、真实外部模型或其他平台原生终端验证。

同步主分支后，`/clear` 和 `/new` 仍由宿主创建独立根会话。新根没有旧回合的调用身份、配对状态或待交付反馈，恢复原线程仍按实际前缀处理。P1 测试复用 `mustStartTUIControlSession` 启动已有会话。`TestFreshSessionFirstRequestAndRecovery` 和 `TestFreshAcceptanceAndExitChooseOneRetirement` 共同核对首个请求、恢复和旧会话退役。

下表链接到各项归档内的提案、设计、任务和验收记录。各归档的 `specs/` 目录保留当次规格增量。

| 编号与归档 | 依赖与责任边界 | 验收结果与回归入口 |
|---|---|---|
| G01（9/9）[enforce-turn-provider-call-ids](../../openspec/changes/archive/2026-12-17-enforce-turn-provider-call-ids/proposal.md) · [设计](../../openspec/changes/archive/2026-12-17-enforce-turn-provider-call-ids/design.md) · [任务](../../openspec/changes/archive/2026-12-17-enforce-turn-provider-call-ids/tasks.md) · [验收](../../openspec/changes/archive/2026-12-17-enforce-turn-provider-call-ids/verification.md) | 独立。Tool 提供身份判定，Runtime 和 Session 在各自可信边界消费 | 同一回合重复 ID 导致整个采样在提交前失败。前序输出保持可恢复，跨回合不误拒，损坏原日志仍拒绝。`TestProviderCallIDScopeAcrossSamplesAndTurns` 核对整组拒绝与重开续聊 |
| G02（11/11）[fix-async-continuation-recovery](../../openspec/changes/archive/2026-12-17-fix-async-continuation-recovery/proposal.md) · [设计](../../openspec/changes/archive/2026-12-17-fix-async-continuation-recovery/design.md) · [任务](../../openspec/changes/archive/2026-12-17-fix-async-continuation-recovery/tasks.md) · [验收](../../openspec/changes/archive/2026-12-17-fix-async-continuation-recovery/verification.md) | 独立。Session 根据待完成工作分类，App 在原 lease 下收口 | 已配对工具后续轮中断仅补一次 `session_interrupted`。目录和预览接受合法前缀，新工具和 Stop 义务不被覆盖。`TestRestoreAsyncContinuationAfterTools` 覆盖残批、预览、目录及二次中断 |
| G03（12/12）[fix-uncertain-tool-turn-closure](../../openspec/changes/archive/2026-12-17-fix-uncertain-tool-turn-closure/proposal.md) · [设计](../../openspec/changes/archive/2026-12-17-fix-uncertain-tool-turn-closure/design.md) · [任务](../../openspec/changes/archive/2026-12-17-fix-uncertain-tool-turn-closure/tasks.md) · [验收](../../openspec/changes/archive/2026-12-17-fix-uncertain-tool-turn-closure/verification.md) | 依赖 G02 的已配对组边界。Runtime 控制执行与提交，Session 保留恢复原因 | 健康 writer 可完成一次正确失败收尾。不可确认时不抢写，输出前后两种前缀及再次中断得到一致归因，宿主不发双终态。`TestExecTurnDurabilityAndFinalizersFailClosedAtEveryBoundary` 与双协议恢复用例核对输出前后归因 |
| G04（11/11）[restore-architecture-guards](../../openspec/changes/archive/2026-12-17-restore-architecture-guards/proposal.md) · [设计](../../openspec/changes/archive/2026-12-17-restore-architecture-guards/design.md) · [任务](../../openspec/changes/archive/2026-12-17-restore-architecture-guards/tasks.md) · [验收](../../openspec/changes/archive/2026-12-17-restore-architecture-guards/verification.md) | 独立。架构测试、统一 codec、Catalog | 可定位的违规反例失败，合法边界通过。Catalog 流式解析保留原字节、严格条目检查、重建、取消与 I/O 错误区分。`TestContractBoundaries` 在迁移前仅命中 Catalog，迁移后通过，检测范围见[测试说明](../testing.md) |

**主规格同步结果**　G01 新增[回合内身份要求](../../openspec/specs/tool/invocation-loop/spec.md)。G02 和 G03 依次追加[续轮与配对输出恢复要求](../../openspec/specs/session/resume/spec.md)，G03 同时新增[不确定结果收尾要求](../../openspec/specs/runtime/chat-turn/spec.md)。G04 扩充[架构验证要求](../../openspec/specs/architecture/single-current-contract/spec.md)，保留原有场景。

## P2　状态所有权、资源与可扩展性

第一阶段于 2026-12-18 完成全部 28 项任务，按 G08、G05 顺序同步[回放](../../openspec/specs/session/jsonl-store/spec.md)、[目录](../../openspec/specs/session/catalog/spec.md)、[预览](../../openspec/specs/session/preview/spec.md)和[恢复](../../openspec/specs/session/resume/spec.md)主规格并归档。归档前 OpenSpec 严格校验通过 82 份规格和 2 个变更，归档后 82 份规格全部通过，活动变更为 0。

第二阶段于 2026-12-18 完成全部 34 项任务，按 G10、G06 顺序同步主规格并归档。G10 向[单一当前契约](../../openspec/specs/architecture/single-current-contract/spec.md)新增 1 条要求和 10 个场景。G06 向[回合生命周期](../../openspec/specs/runtime/chat-turn/spec.md)新增 2 条要求和 11 个场景。OpenSpec 严格校验归档前通过 82 份规格和 2 个变更，归档后通过 82 份规格，活动变更为 0。

| 交界 | G10 负责 | G06 负责 |
|---|---|---|
| `runtime.New` 与 Provider | 在当前会话证明实际能力，交接唯一绑定，校验真实工具目录 | 使用绑定，隔离操作快照、采样尝试和清理 |
| 工具与 Stop | 确认具备所需预检、配对及交付操作，拒绝不能执行的配置 | 按顺序推进调用、候选、计量、展示及终态，保持原来的提交边界 |
| 恢复与压缩 | 按 G05 决策检查必需操作，区分有效阈值和可选手动入口 | 隔离恢复证据与在线状态，保持一次结算和捕获的压缩策略 |

G10 和 G06 分别通过全仓质量门和 61 项原生冒烟。复核修正了配置错误归类、竞争宿主越权、取消后领取、恢复接管及 Stop 交付投影。macOS arm64 [复核后的联合回归](../../openspec/changes/archive/2026-12-18-isolate-runtime-turn-state/verification.md#复核后的全局自检与联合回归)通过 24 项定向 race 与 764 项全量 race。双协议本地服务核对了重开后的请求字节、原生顺序和缓存指纹。使用 DeepSeek 两个[真实兼容端点](../../openspec/changes/archive/2026-12-18-isolate-runtime-turn-state/verification.md#真实服务端到端验收)验证了工具读取、跨轮中断、Stop 续轮和两类中断前缀恢复。

**第二阶段验证成本**　相对 `1cd420e`，业务 Go 净增 482 行，测试 Go 净增 322 行，最终为 96342/64225，`2P - 3T = 9`。脚本仍为 4933 行，固定样本与默认 race 清单均未增加。

[第三阶段](#第三阶段工具组治理)的 G07 已接管组内调度、提交与票据生命周期。回合账本和跨组调用身份继续由 G06 的回合持有。

**结构复核**　相对 G10 完成时，Runtime 接收者从 207 个方法、50 个生产文件降到 122 个方法、34 个文件。回合接纳入口从 248 行缩到 29 行。采样、工具、控制及恢复各自持有明确的操作状态。后续治理继续看调用方需要哪些事实、谁负责提交与清理。

### G05　`refactor-session-replay-obligations`

**已归档，实施 15/15**　[提案](../../openspec/changes/archive/2026-12-18-refactor-session-replay-obligations/proposal.md) · [设计](../../openspec/changes/archive/2026-12-18-refactor-session-replay-obligations/design.md) · [恢复规格](../../openspec/changes/archive/2026-12-18-refactor-session-replay-obligations/specs/session/resume/spec.md) · [任务](../../openspec/changes/archive/2026-12-18-refactor-session-replay-obligations/tasks.md) · [验收](../../openspec/changes/archive/2026-12-18-refactor-session-replay-obligations/verification.md)

**前置**　G01、G03，后者包含 G02。核对 `session/jsonl-store`、`session/resume`、`session/preview`。

- 在 `internal/session/replay.go` 先分开批次语法、活动回合迁移、投影收集与 EOF 计划生成。让一个明确状态描述当前回合的下一步，保留可并存的独立 Hook、压缩与启动义务。历史事实只用于检查历史。
- 逐步移除能从当前位置推导的重复标志。先处理工具配对与续轮，再处理 Stop 和输入关联。以一个带类型的回合恢复决定替换三个可独立赋值的字段，同时迁移恢复、预览与回退调用点。完整回放和元数据回放继续消费相同的验证序列。跨层只共享纯业务不变量，Session 独立验证磁盘来源。
- **验收**　复用 `replay_test.go`、`session_start_test.go` 和 App 的实际前缀恢复用例。对同一批次边界比较合法性、计划种类、已提交原生顺序、usage 和下一请求。损坏前缀仍在 repair 前失败。所有者不增加写入或模型调用。

**G05 实施记录**　`replay.go` 编排切批、收集和结束校验。相对 `1025697`，`replay` 从 357 行收敛到 31 行，`activeReplayTurn` 从 24 个字段变为 19 个，一份位置值替换六个分散字段。`replay_batch.go` 处理线程与受保护前缀，`replay_tail.go` 核对尾批的完整输入与前导记录，`replay_turn.go` 持有五种活动位置及主结论分类，`replay_tool.go` 接纳工具事实，`tool_recovery.go` 校验工具计划。只读预览与回退共享主结论，各自保留额外限制。手动压缩无活动回合时的激活检查、Stop 纠正检查关闭失败、同一实例跨回合的异步结算均已在实际 App 恢复路径验证。未增加 writer、记录类型、Hook 执行或模型请求。

**G05 实现复查**　修复残批缺少激活计划关联、Stop 反馈与输入跨回合、无调用成功样本绕过采样上限三处漏检。只读逐行验证 130 份可完整回放的独立日志，覆盖 502 个完整边界和 227 个残批边界。两种模式结论一致，合法残批不改变已提交前缀的恢复决定。详细复现及用例见[验收记录](../../openspec/changes/archive/2026-12-18-refactor-session-replay-obligations/verification.md)。

**第一阶段复查验收**　2026-12-18，17 项定向 race 和 OpenSpec 严格校验（84/84）通过。全局检查通过，包括 `make branch-check`、`git diff --check`、`make verify`（64.284 秒，普通 758、重点 race 70，架构包 4.331 秒）和原生 macOS `make smoke`（35.739 秒，61/61，56 个终端场景均恢复）。Linux 和 Windows amd64 仅交叉编译相关测试二进制。未执行其他平台原生验收、全量 race 或真实外部模型验证。

**验证成本**　本次复查相对首轮结果业务 Go 净增 21 行，测试 Go 净增 16 行。第一阶段相对 `1025697` 合计净增 239 和 479 行，第一阶段末为 95860/63903，比例 1.5001∶1。在业务代码行数不变时还可增加 3 行测试。脚本 4933/4933，固定样本仍为 324 个、5177412 字节。未扩大默认 race 清单和冒烟场景。

### G06　`isolate-runtime-turn-state`

**已归档，实施 17/17**　[验收](../../openspec/changes/archive/2026-12-18-isolate-runtime-turn-state/verification.md) · [提案](../../openspec/changes/archive/2026-12-18-isolate-runtime-turn-state/proposal.md) · [设计](../../openspec/changes/archive/2026-12-18-isolate-runtime-turn-state/design.md) · [增量规格](../../openspec/changes/archive/2026-12-18-isolate-runtime-turn-state/specs/runtime/chat-turn/spec.md) · [任务](../../openspec/changes/archive/2026-12-18-isolate-runtime-turn-state/tasks.md)

**前置**　G01、G03。核对 `runtime/chat-turn`、`runtime/input-control`、`runtime/conversational-input`。

- 按生命周期列明 `Runtime`、`Config`、`agentLoopRunState` 各状态的创建、读写与清理责任。会话依赖、持久授权和资源留在会话层。把回合身份、当前配置快照、采样计量、预算、展示和失败出口收敛到本次操作。
- 从 `runTurn` 分离采样准备、接纳和收尾。`agent_loop.go` 按控制命令、活动操作、排队输入组织处理，保留单一事件消费循环和统一命令接纳顺序。不给每个分支新增一层接口或 goroutine。
- **验收**　用 `runtime_test.go`、`agent_loop_test.go` 和既有取消用例证明连续回合状态不串用，追加和中断仍绑定正确身份，每个样本唯一 finalize 或 discard，终态只发布一次，调用方取消不撤销已接纳输入。

### G07　`isolate-tool-group-commit`

**已归档，实施 20/20**　[提案](../../openspec/changes/archive/2026-12-19-isolate-tool-group-commit/proposal.md) · [设计](../../openspec/changes/archive/2026-12-19-isolate-tool-group-commit/design.md) · [增量规格](../../openspec/changes/archive/2026-12-19-isolate-tool-group-commit/specs/tool/invocation-loop/spec.md) · [任务](../../openspec/changes/archive/2026-12-19-isolate-tool-group-commit/tasks.md) · [验收](../../openspec/changes/archive/2026-12-19-isolate-tool-group-commit/verification.md)

**前置**　G05、G06、G10。核对 `tool/invocation-loop`、`tool/approval`、`runtime/chat-turn`。

- 让一个工具组持有冻结的调用顺序、执行准入、预算票据、结果、同步检查状态和待提交输出。复用现有独占执行策略与并行只读屏障，工作协程只返回固定位置的结果。
- 把可提交条件和失败原因集中到组完成边界。会话仍只有一个 writer，工具组不自行启动下一采样。保留原生配对与安全收口的决定顺序。
- **验收**　复用乱序完成、审批拒绝、started 前后取消、输出失败和 G01–G03 的关键路径，比较 journal 业务顺序、候选与执行次数、原生顺序及恢复行为。禁止产生第二个提交者。

### G08　`propagate-replay-cancellation`

**已归档，实施 13/13**　[提案](../../openspec/changes/archive/2026-12-18-propagate-replay-cancellation/proposal.md) · [设计](../../openspec/changes/archive/2026-12-18-propagate-replay-cancellation/design.md) · [回放规格](../../openspec/changes/archive/2026-12-18-propagate-replay-cancellation/specs/session/jsonl-store/spec.md) · [目录规格](../../openspec/changes/archive/2026-12-18-propagate-replay-cancellation/specs/session/catalog/spec.md) · [预览规格](../../openspec/changes/archive/2026-12-18-propagate-replay-cancellation/specs/session/preview/spec.md) · [任务](../../openspec/changes/archive/2026-12-18-propagate-replay-cancellation/tasks.md) · [验收](../../openspec/changes/archive/2026-12-18-propagate-replay-cancellation/verification.md)

**前置**　无新增技术依赖。在 G05 调整回放主体前固定入口与取消检查。增量覆盖 `session/jsonl-store`、`session/catalog`、`session/preview`，同步核对 `session/resume` 的既有取消与修复边界。

- 从 `catalog/reconcile.go` 和 `app/session_preview.go` 传递调用者 Context，复用现有按批次取消的回放能力。完整与元数据入口显式接收 Context，补齐尾部校验、跨工具样本投影和成功返回边界。
- 保留锁和 lease 的原有获取顺序。区分读取取消、损坏和已接纳的持久化动作，取消不能触发误判或部分目录发布。
- **验收**　在确定的批次边界取消，证明不再处理后续批次，预览不写 journal，旧 Catalog 快照保持，清理完成后另一持有者可取得租约。复用 `session_preview_test.go` 和 Catalog 现有发布、锁用例。

**G08 实施记录**　已统一完整与元数据回放入口，补齐尾部、工具样本和成功交付前的检查。目录清理失败可追踪至选择器。预览区分自有与借用仓库。分支回放中的真实损坏不受迟到取消影响，单独取消也不会停用源 writer。

**G08 实现复查**　修复列表和预览读取成功后，关闭失败掩盖清理期间取消的问题。目录测试已定位到语义批次间取消。首轮与复查的验收范围、故障对照和耗时见[验收记录](../../openspec/changes/archive/2026-12-18-propagate-replay-cancellation/verification.md)。

### G09　`bound-stream-opening-and-close`

**已归档，实施 17/17**　[验收](../../openspec/changes/archive/2026-12-19-bound-stream-opening-and-close/verification.md) ·　[提案](../../openspec/changes/archive/2026-12-19-bound-stream-opening-and-close/proposal.md) · [设计](../../openspec/changes/archive/2026-12-19-bound-stream-opening-and-close/design.md) · [增量规格](../../openspec/changes/archive/2026-12-19-bound-stream-opening-and-close/specs/provider/http-stream-transport/spec.md) · [任务](../../openspec/changes/archive/2026-12-19-bound-stream-opening-and-close/tasks.md)

**前置**　可独立推进。核对 `provider/http-stream-transport` 和 `provider/stream-lifecycle`。

- 在 `internal/provider/transport` 明确请求建立、等待响应头、压缩解码初始化、SSE 活动和关闭五个阶段。前三阶段共享一次五分钟的建立预算，保留更早的调用方期限。交接后停止建立计时，不给正常长流附加固定总期限。
- 明确停止请求、实际 body 关闭、活跃登记归零、空闲连接释放与最终完成信号。结合固定 Resty 版本验证实际连接池释放。关闭等待不得阻塞负责取消或注销的同一个执行者。
- **验收**　[建立与活动计时](../../internal/provider/transport/client_test.go)覆盖无响应头、gzip 初始化停滞和禁止跳转。[关闭回归](../../internal/provider/transport/close_test.go)覆盖阻塞读取、响应体关闭错误及多个关闭者。HTTP/1.1 同一连接已观察到从空闲转为关闭。

### G10　`validate-provider-operation-bindings`

**已归档，实施 17/17**　[验收](../../openspec/changes/archive/2026-12-18-validate-provider-operation-bindings/verification.md) · [提案](../../openspec/changes/archive/2026-12-18-validate-provider-operation-bindings/proposal.md) · [设计](../../openspec/changes/archive/2026-12-18-validate-provider-operation-bindings/design.md) · [增量规格](../../openspec/changes/archive/2026-12-18-validate-provider-operation-bindings/specs/architecture/single-current-contract/spec.md) · [任务](../../openspec/changes/archive/2026-12-18-validate-provider-operation-bindings/tasks.md)

**前置**　可独立于 G06 推进，恢复沿用已合入的 G05 结论。核对 `architecture/single-current-contract`、`provider/stream-lifecycle` 和 `tool/invocation-loop`。

- 对照 `runtime/provider_operations.go` 的十处绑定，按已声明能力和实际启用路径列出必须满足的编码、准备、预检、提交与恢复操作。保留真正可选的策略，避免把所有能力并成一个大接口。
- 在 App 形成可执行配置和 Runtime 接纳相应能力前验证完整性。无法形成配对输出的工具能力必须在执行前被阻止。保留协议无关的测试替身，不强迫其提供未启用能力。
- **验收**　两家正式装配保持同一请求与声明指纹，缺少必需策略的受控配置在首次相关副作用前明确失败，未启用能力不误拒。复用 Provider 策略分派检查，禁止在共享流程重新按厂商分支。

### G11　`separate-chat-resource-lifecycles`

**已归档，实施 26/26**　[验收](../../openspec/changes/archive/2026-12-19-separate-chat-resource-lifecycles/verification.md) ·　[提案](../../openspec/changes/archive/2026-12-19-separate-chat-resource-lifecycles/proposal.md) · [设计](../../openspec/changes/archive/2026-12-19-separate-chat-resource-lifecycles/design.md) · [增量规格](../../openspec/changes/archive/2026-12-19-separate-chat-resource-lifecycles/specs/runtime/input-control/spec.md) · [任务](../../openspec/changes/archive/2026-12-19-separate-chat-resource-lifecycles/tasks.md)

**前置**　G09、已归档的 G10。核对 `runtime/input-control`、`session/resume`、`session/branch`、`session/fresh-session` 和 headless 两类输出契约。

- 原 `openChatResourcesWithSnapshot` 已移除。[装配入口](../../internal/app/chat_assembly.go)分开[依赖绑定](../../internal/app/chat_binding.go)、根会话创建或恢复、资源启动、成功接管与[失败回滚](../../internal/app/chat_cleanup.go)。`session_service.go` 继续负责租约、元数据和恢复证据，`picker_owner.go` 明确候选、源和交接接受点。
- 对每个真实资源说明取得、转交、取消、最终关闭及升级路径。区分终端共享与会话私有资源，区分目标发布和宿主接管。单次输出与流式输出在运行器返回前也能触发升级，普通 EOF 和单回合中断不触发整会话退役。
- **验收**　复用 `file_shutdown_test.go`、`picker_handoff_test.go` 和 `session_service_test.go`，在启动失败、接管前取消及超时后最终清理处核对关闭次数、源会话可用性与 writer lease 释放顺序。

### G12　`limit-active-native-history-copies`

**已归档，实施 18/18**　[验收](../../openspec/changes/archive/2026-12-19-limit-active-native-history-copies/verification.md) ·　[提案](../../openspec/changes/archive/2026-12-19-limit-active-native-history-copies/proposal.md) · [设计](../../openspec/changes/archive/2026-12-19-limit-active-native-history-copies/design.md) · [任务](../../openspec/changes/archive/2026-12-19-limit-active-native-history-copies/tasks.md)

**前置**　可独立测量和设计。核对 `provider/native-history-persistence`、`provider/prompt-caching`、`context/planning` 与 `context/compaction`。

- 基准固定摘要和有效后缀，只扩大已归档前缀。分别测普通请求、准备工具输出和窗口规划的复制量、分配及耗时。定位 `native_history.go`、两家 `samplingHistory`、候选准备和 `context/planning.go` 的实际成本。
- 保留一次捕获的 checkpoint、revision 和活动条目，明确跨 checkpoint 的上一合法位置及配对证明。只在已验证的前缀上减少重复复制和扫描，在线恢复与离线预览继续严格验证全部原生事实。完整历史和按序号查询保持原有可见范围。
- **验收**　固定活动窗口时，普通采样、候选准备、工具预检及整组准备不复制或逐条重验归档条目。已有活动窗口投影与规划作为不退化对照。复用两家 `compaction_test.go`、`restore_test.go` 和缓存对照，要求规范请求、opaque 内容、原生顺序、估算口径、usage 和 fingerprint 一致。不得直接丢掉前缀验证。

### G13　`move-ui-operation-contexts-to-host`

**已归档，实施 24/24**　[验收](../../openspec/changes/archive/2026-12-19-move-ui-operation-contexts-to-host/verification.md) · [提案](../../openspec/changes/archive/2026-12-19-move-ui-operation-contexts-to-host/proposal.md) · [设计](../../openspec/changes/archive/2026-12-19-move-ui-operation-contexts-to-host/design.md) · [任务](../../openspec/changes/archive/2026-12-19-move-ui-operation-contexts-to-host/tasks.md)

**前置**　可独立推进，沿用已归档 G11 的宿主装配与关闭边界。核对 `runtime/chat-turn`、`runtime/input-control`、`tui/basic-chat` 和 `tui/tool-transcript`。

- [交互宿主](../../internal/app/chat_operations.go)在命令执行时登记短操作，退役时关闭入口，取消并等待在途调用。聊天模型已移除 `submitContext`，通过[操作句柄](../../internal/tui/operation.go)绑定撤销。接纳前后分别按草稿和真实请求身份结算。
- **验收**　复用 `composer_model_test.go` 和 `transcript_state_test.go`。验证缺失必需 Context 时无副作用，接纳前取消返回草稿，接纳后取消不撤回排队输入，回合与手动压缩终态撤销尚未发出的停止命令，切换会话前的迟到查询不污染新会话。

### G14　`separate-tui-interaction-models`

**已归档，实施 29/29**　[验收](../../openspec/changes/archive/2026-12-19-separate-tui-interaction-models/verification.md) · [提案](../../openspec/changes/archive/2026-12-19-separate-tui-interaction-models/proposal.md) · [设计](../../openspec/changes/archive/2026-12-19-separate-tui-interaction-models/design.md) · [任务](../../openspec/changes/archive/2026-12-19-separate-tui-interaction-models/tasks.md)

**前置**　已归档的 G13。核对 `tui/basic-chat`、`tui/tool-transcript`、`tui/input-completion` 和 `tui/interactive-help`。

- [转录子模型](../../internal/tui/transcript_state.go)管理主线、详情、视口和[共享四页预算](../../internal/tui/transcript_pages.go)。同游标内容变化会使对应缓存和在途读取失效。从 G13 验收到 G14 复核完成，根模型从 83 个字段、269 个方法收敛到 50 个字段、205 个方法。
- 编辑、候选、审批、问卷和面板各自处理局部变化。[根模型](../../internal/tui/model.go)保留唯一控制订阅、焦点仲裁、草稿结算、会话切换和定向停止。正文的控制项交接、解码与验证成本见 G17 验收。
- **验收**　复用 `model_test.go`、`help_view_test.go`、`transcript_browser_test.go` 和原生冒烟。检查审批抢占、Esc 与 Ctrl+C、草稿、迟到结果、窄屏和终端恢复。独立面板内部改动无需触碰工具或 Session 实现。

## P3　收敛重复规则和低价值抽象

### G15　`separate-tool-result-validation`

**已归档，实施 15/15**　[提案](../../openspec/changes/archive/2026-12-19-separate-tool-result-validation/proposal.md) · [设计](../../openspec/changes/archive/2026-12-19-separate-tool-result-validation/design.md) · [增量规格](../../openspec/changes/archive/2026-12-19-separate-tool-result-validation/specs/session/jsonl-store/spec.md) · [任务](../../openspec/changes/archive/2026-12-19-separate-tool-result-validation/tasks.md) · [验收](../../openspec/changes/archive/2026-12-19-separate-tool-result-validation/verification.md)

**前置**　G05、G07。核对 `session/jsonl-store` 与 `tool/invocation-loop`。

- `session/tool_result_payload.go` 分开结果自身结构、内部语义与真实 ready 调用的关联。在读取完整行时即可验证独立约束，取得真实调用和改参证据后再检查关联。移除 `payload-validation` 和虚构工具输入，核对 Task、Question 的专用分支。
- **验收**　合法工具结果及其持久化字节保持一致。非法 metadata、状态冲突、入参改写错配及残批中的非法完整行仍在原安全边界拒绝。不得将严格验证推迟到副作用之后。

### G16　`centralize-tool-result-limits`

**已归档，实施 14/14**　[提案](../../openspec/changes/archive/2026-12-19-centralize-tool-result-limits/proposal.md) · [设计](../../openspec/changes/archive/2026-12-19-centralize-tool-result-limits/design.md) · [增量规格](../../openspec/changes/archive/2026-12-19-centralize-tool-result-limits/specs/tool/result-budget/spec.md) · [任务](../../openspec/changes/archive/2026-12-19-centralize-tool-result-limits/tasks.md) · [验收](../../openspec/changes/archive/2026-12-19-centralize-tool-result-limits/verification.md)

**前置**　G07。核对 `tool/result-budget`、`tool/task-progress` 和 `tool/user-question`。

- 在 Tool 层统一静态结果上限，保留动态样本和回合预留、实际扣费、检查反馈与恢复各自的职责。`tool/result_budget.go` 统一初始额度与动态分配，`runtime/result_budget.go` 只接纳该组真实调用的在线额度。已存结果与补偿结果分别处理。
- **验收**　扩展 `result_budget_test.go` 的代表性边界。检查 Skill、Question、Task 与搜索结果的上限、冻结预览、截断、artifact、调用顺序与预算耗尽。恢复保持原有实际收费和已保存正文。

### G17　`reduce-stream-event-decoding`

**已归档，实施 16/16**　[验收](../../openspec/changes/archive/2026-12-19-reduce-stream-event-decoding/verification.md) ·　[提案](../../openspec/changes/archive/2026-12-19-reduce-stream-event-decoding/proposal.md) · [设计](../../openspec/changes/archive/2026-12-19-reduce-stream-event-decoding/design.md) · [任务](../../openspec/changes/archive/2026-12-19-reduce-stream-event-decoding/tasks.md)

**前置**　已归档的 G04、G06、G14。核对 `runtime/chat-turn`、`provider/stream-lifecycle`、`provider/reasoning-display`、`headless/stream-control`、`headless/text-output` 与 `tui/basic-chat`。

- 沿 `protocol/payload.go`、`provider/provider.go`、`runtime/sample_stream.go`、`protocol/control.go` 和 TUI 消费点统计同一文本增量的编解码与分配。以同一分包的短增量、长回复和取消作为对照。
- 仅标准正文及其完全相同的编码可复用强类型值。独立或变更后的载荷仍严格解码，各层保留身份、时序、归属和终态校验。禁止在仍可修改的原始字节旁缓存未经绑定的已验证标记。
- **验收**　相同输入下解码次数与分配下降，既有非法事件仍被拒绝，headless 外部 JSONL、TUI 展示、推理隐藏和取消顺序保持。分别对照原始实现、仅隔离字节和隔离加复用三个阶段。收益不足时记录依据，单独处理交接隔离。

### G18　`clarify-domain-policy-ownership`

**已归档，实施 14/14，[独立验收与实现复核通过](../../openspec/changes/archive/2026-12-19-clarify-domain-policy-ownership/verification.md)**　[提案](../../openspec/changes/archive/2026-12-19-clarify-domain-policy-ownership/proposal.md) · [设计](../../openspec/changes/archive/2026-12-19-clarify-domain-policy-ownership/design.md) · [增量规格](../../openspec/changes/archive/2026-12-19-clarify-domain-policy-ownership/specs/architecture/single-current-contract/spec.md) · [任务](../../openspec/changes/archive/2026-12-19-clarify-domain-policy-ownership/tasks.md)

**前置**　G04。核对 `runtime/plan-mode`、`extension/command-hooks` 与 `provider/prompt-caching`。

- 逐项核对 `domain/hooks.go` 及其关联文件的真实消费者。跨包所需的纯值、身份与封闭不变量保留在领域边界。仅由触发、执行或展示入口消费的规则回到对应所有者。
- Plan 固定指令由现有 `internal/context` 提供，Provider 公共采样来源根据冻结模式派生原文。领域层保留模式值与校验。
- **验收**　导入图无环且下层不依赖上层，命令 Hook 严格解码和实际调用范围不变。Plan 指令逐字节相同，两家请求、工具声明、缓存 fingerprint 与恢复对照不变。禁止再建无业务边界的共享包。

### G19　`remove-unused-tool-apis`

**已归档，实施 12/12，[独立验收、实现复核与联合回归通过](../../openspec/changes/archive/2026-12-19-remove-unused-tool-apis/verification.md)**　[提案](../../openspec/changes/archive/2026-12-19-remove-unused-tool-apis/proposal.md) · [设计](../../openspec/changes/archive/2026-12-19-remove-unused-tool-apis/design.md) · [增量规格](../../openspec/changes/archive/2026-12-19-remove-unused-tool-apis/specs/tool/invocation-loop/spec.md) · [任务](../../openspec/changes/archive/2026-12-19-remove-unused-tool-apis/tasks.md)

**前置**　G10 明确能力与策略的实际绑定。核对 `tool/invocation-loop` 与 `runtime/plan-mode`。

- 在全部平台文件、接口实现、装配点、文档和测试中复核 `ReadOnlyPolicy`、`ParseCapabilityID`、`CapabilityMismatchError`。删除没有生产职责的入口，修正过期权限说明。`task_test.go` 改用当前策略与 Plan 准入断言，分别核对 Runtime 的样本拒绝、已就绪任务的结果提交及 Session 回放。
- **验收**　无遗留引用，Plan 可用能力、默认权限、任务工具授权和拒绝路径不变。不得以删除断言、恢复旧策略或增加未使用的替代接口通过质量门。

## Review 覆盖索引

| 原始发现 | 负责 change | 关键证据 |
|---|---|---|
| 同轮 ID 复用、工具后异步续轮、poisoned 收尾分叉 | G01、G02、G03 | 双协议受控复现、确定性故障注入、再次恢复 |
| 质量门退化、统一 JSON 入口、占位和版本规则 | G04 | 规则正负例、真实 Catalog、统一验证执行集合 |
| 上帝对象、大文件和修改集中 | G05–G07、G11、G14、G18 | 按回合、工具组、资源和交互状态分配写入权及清理责任 |
| Context 长期保存、预览及 Catalog 取消丢失 | G08、G13 | 取消屏障、lease 释放、宿主接纳语义 |
| SSE 建立及关闭边界、可选策略晚失败 | G09、G10 | 真实读取、连接释放、缺失能力在副作用前拒绝 |
| 归档历史复制、进程内事件反复解码 | G12、G17 | 受控规模与分包的前后测量、原生及外部协议对照 |
| 虚构调用、额度规则重复、领域策略归属、未使用 API | G15、G16、G18、G19 | 残批严格校验、预算口径、缓存字节和生产调用方 |
| 测试数量与真实风险错位 | 每个 change | 首选扩展已有业务用例，说明独立风险、净成本、耗时和未覆盖环境 |

## 每项交付的共同约束

1. **提案与评审。** 提案依托当前主规格和源码。候选项进入正式设计前重新检查 active changes、前置结果及测试余量。涉及同一 requirement 时先同步前项再核对后项。发现行为变化、协议扩大或假设不成立时先修订 artifacts。未经后续明确请求，不启动 apply。
2. **实施与回退。** 每个 change 可独立审核、验证、回退。修复先证明原故障，结构调整先固定原有行为。禁止双写、兼容 reader、版本门禁、恢复时重写日志和长期双路径。依赖变更若已交付，按逆依赖顺序评估撤回。
3. **验证。** 保留 `make verify`、原生 macOS `make smoke`、现行架构与严格 OpenSpec 校验，执行已有分支和提交钩子。按[当前测试规则](../testing.md)维持 `5P >= 6T`，优先复用现有 Go 用例。当前脚本行数预算无余量，确需增长时按仓库约束先说明风险、净成本和时长。故障注入使用明确屏障，不靠 sleep。涉及 Provider、历史或缓存时补充必要 golden 和恢复等价性证据。
4. **关闭。** 记录实际覆盖、未验证平台及剩余风险。核对主规格、总体架构、Roadmap、踩坑记录、测试路径与实际记录名。完成验收后同步规格再归档，并更新本页状态和链接。日志、原始会话、性能剖析及临时输出不进入归档。
