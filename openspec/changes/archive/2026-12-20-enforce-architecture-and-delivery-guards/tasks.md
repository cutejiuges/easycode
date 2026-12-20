## 1. 固定门禁与预算基线

- [x] 1.1 在实施版本记录 `make test-ratio`、[架构测试](../../../../internal/architecture/architecture_test.go)耗时与生产依赖。核对脚本预算、默认 race 清单和两项 CI 入口。估算统一内部边判断和合并示例准备可节省的空间。超预算先修订精简方案，不预支 G27 或转嫁给 G34。
- [x] 1.2 按[设计 D1–D3](design.md)用已有文件解析设施固定子包反向依赖、外部入口及同名平台候选负例。先确认旧版的漏检或不稳定路径，并记录合法对照、规则名称和期望定位。

## 2. 收紧既有架构检查

- [x] 2.1 让 TestDependencyDirections 从逐文件真实导入按包段判定两端，保留模块内图、catalog、共享进程与文件限制及测试支持禁入。收敛 [Provider 流程](../../../../internal/architecture/provider_flow_test.go)重复导入判断，验证同一 transport 在 Provider 合法、在 Runtime 违规。保留共享流程家族与类型断言限制，覆盖 TUI 捷径、合法装配和相似前缀。
- [x] 2.2 复用[逐文件导入检查](../../../../internal/architecture/contract_boundaries_test.go)及 TestContractBoundaryExamples 验证核心层资源导入和混合包的真实副作用入口。核对别名、点导入、空白导入、默认包名与版本后缀、局部遮蔽、路径词法计算及受管 JSON 对照，诊断包含规则、文件和真实符号。
- [x] 2.3 按 D3 将 [构造路径](../../../../internal/architecture/current_contract_test.go) 限于可共同构建的文件。覆盖文件名后缀、显式约束、回退文件和未覆盖诊断。核对独立类型文件、具名接收者、相反装载次序及递归终止。验证 `os.OpenRoot`、明确类型的 `Client.Do`、`Cmd.Run` 和隐藏协程可定位，同名遮蔽、互斥路径、纯构造及显式 Open 不误报。
- [x] 2.4 运行 `go test -json -count=1 ./internal/architecture`。检查 TestProductionPackageVariables、TestAllConstructorsHaveExplicitLifecycle、TestContractBoundaries、TestProviderFlowDependsOnBoundStrategies 等原断言均保留。对照三平台生产图与静态回退覆盖，比较同机同入口构造检查和架构包耗时。消除重复遍历造成的成倍退化，说明差异与静态限制。

## 3. 目标分支与保护审计

- [x] 3.1 对照[本地钩子](../../../../.githooks/pre-commit)、[分支策略](../../../../scripts/check-branch-name.sh)和[远端工作流](../../../../.github/workflows/verify.yml)，在[测试说明](../../../../docs/testing.md)写明PR、目标、实际受测基线、head、工作流、run 和 job 的核对方法及证据不足时的处理。验证合法分支与非法分支仍由同一校验器判断，本地顺序与远端作业无扩张。
- [x] 3.2 更新 [PR 模板](../../../../.github/pull_request_template.md)，每个标题、说明和条目遵循仓库双语约束。区分当前提交验收、实际目标以及合入后复核，不要求在开放 PR 提前确认主线状态。核对改目标未刷新检查、旧 head 成功、回写后重验和手动诊断均不能误报交付。
- [x] 3.3 按 D4 只读重放 #71、#72、#73 的目标、时序、集成提交与 35 个路径，核对同一 `d2acc17d` 两次运行及 PR 关联缺失时的判据。用本地差异验证压缩合并、改名删除、模式变更和后续覆盖，不创建试验 PR 或重跑历史 CI。
- [x] 3.4 只读审计生效 ruleset 和分支保护，分别记录必需检查及来源、审批、直接更新与绕过情况。对权限不足标记未知。列出单人维护的授权、实施、回读和恢复步骤；未经单独授权不改远端，未满足项保持显式未解决。

## 4. 验收与交接

- [x] 4.1 以 [G27](../../../../docs/roadmap/architecture-governance.md#g27g34-治理计划) 实际的 domain、tool 依赖与显式资源操作核对新门禁。后完成的一项在包含双方的同一版本复核 `make verify` 中的架构检查和 Darwin 或 Linux 上 TestQuotaCoordinatesRealProcessAndCrash 的普通与 race 结果。只引用 G27 的计量与恢复证据，不往架构检查加入存储断言。独立实施先记录本项版本与结论。
- [x] 4.2 运行 `openspec validate --all --strict`、`make verify`、原生 macOS `make smoke`，记录净行数、耗时与未执行项。确认 `2P ≥ 3T`、测试脚本预算、关键 race 和终端恢复证据均保留，不额外重复同版矩阵，提交仍走完整钩子。
- [x] 4.3 同步[路线图](../../../../docs/roadmap/architecture-governance.md)、[踩坑记录](../../../../docs/roadmap/pitfall-log.md)与简短验收结论。分列仓内门禁、各 PR 的检查证据、主线内容与远端强制状态，外部缺口注明责任人与复查条件，自身 PR 合入后另按实际进度回写，不能以本次设计或验收解除暂停。
