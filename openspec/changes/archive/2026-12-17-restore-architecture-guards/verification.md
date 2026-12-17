# 阶段验收

2026-12-17 在 macOS arm64、Go 1.24.13 上验证。

- 在 `5812471` 和更新后的 `642f0aa` 上，`TestContractBoundaries` 迁移前均只报告 `internal/session/catalog/storage.go` 的 `encoding/json.NewDecoder`。迁移后真实扫描和 `TestContractBoundaryExamples` 通过。最终架构包耗时 4.287 秒。导入图合并各平台，跨包间接别名、动态路由和无标记占位仍需评审。
- `TestReadArrayDistinguishesFramingAndInputErrors`、`TestCatalogSnapshotReadFailureReleasesStore` 和既有快照用例确认正常截断可重建，底层读错和取消向上返回且释放资源。尾随值、重复线程及逆序均不发布部分结果。`TestCodecIndependentOfThirdPartyGlobals` 继续通过。
- 同步主分支后，首次原生烟测在退出分支详情后立即输入 `/resume` 时超时。临时 PTY 对照在同一次写入中复现。等待窄屏返回提示后通过，用时 0.45 秒。脚本净增 0 行，无额外等待时长配置，选择器原有 10 个场景全部完成并恢复终端，用时 2.590 秒。
- 最终清单包含 G01–G03、主分支新建会话和退役交接回归。较 G03 结束时排除主分支带来的 560 行测试，G04 增加 692 行，复用新会话启动辅助函数减少 12 行。

- 当前 change 及全量 OpenSpec 严格校验通过。`make verify` 通过，普通 753 项、重点 race 70 项，测试报告耗时 57.189 秒。
- `make smoke` 原生 macOS 61 个场景通过，包含终端恢复，耗时 35.414 秒。
- 本阶段测试 Go 净增 680 行。全仓业务与测试行数比 1.5100:1，脚本 4933 行，预算未变。无新增默认 race 或 smoke 场景。

采用本地测试服务和故障注入，未验证真实外部模型服务或其他平台的原生终端。

## 实现复查（2026-12-17）

用分片读取在单个元素中途取消，修复前观察到第二次读及 `io.ErrUnexpectedEOF`。现在每次读取前检查取消，保留已观察到的源错误，故障注入和定向 race 均通过。架构反例补齐本包命名动态容器、共享头部后选择不同解码器、通过指针访问预留字段三处漏报，并排除 `Conversion` 及内容修订仅多读元数据两处误报。全仓复查时架构包耗时 4.277 秒。四项联合验收的执行集合、规模与原生终端结果见[治理路线图](../../../../docs/roadmap/architecture-governance.md)。
