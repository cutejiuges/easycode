# G21 验收

## 首轮独立快照

起点 `9985f2f2`。G20 在仓外快照先复现并试做，首版 ΔP=+321、ΔT=+250，余量为 −16，独立超出 6 行测试。G21 验收树只改两家测试、测试支持与文档，未计入 G20 的生产代码、用例和 race 项。

| 核对项 | 原树 | G21 |
|---|---:|---:|
| OpenAI / Anthropic / testsupport 测试行 | 4,988 / 4,451 / 2,274 | 4,925 / 4,385 / 2,337 |
| P / T | 97,960 / 65,276 | 97,960 / 65,210 |
| 2P−3T | 92 | 290 |
| 普通 / 重点 race / 总秒数 | 40.386 / 18.061 / 58.624 | 40.986 / 19.436 / 60.600 |

[D1](design.md) 净减 40 行，计入先检查设置和目录、7+1 处摘要准备、循环内按实例关闭。D2 净减 26 行，计入每个故障副本及构造检查。合计 −66。脚本 4,933/4,933，固定样本 324 个、5,177,412 字节，发现、race、钩子与 CI 不变。macOS arm64，Go 1.24.13，10 核、32 GiB，jobs/parallel/shards=6/2/16，build/heavy=4/2，关闭测试结果缓存。耗时仅作记录。

## 首轮验证与交接

- [采样装配](specs/engineering/test-execution/spec.md)核对原有 34+9 处默认和 5 处定制入口，保留选中设置、项目指令、Plan 两处错配与摘要拒绝。两家 SessionStart 分别用仓外 overlay 注入无效推理及受限目录，均在预期阶段失败。OpenAI 摘要取消用例另以无效 effort 确认在创建实例前失败。
- 两家 Exec、ReadArtifact、Pre、Post 从独立 live 恢复。Pre 保留线程身份，Steering 保留原预览和提交。仅有效 records 进入两次压缩。还原 Responses Post 正文和 Messages Pre Ready 后，原拒绝断言均报错。全部临时变体已移除。
- `make branch-check`、`git diff --check`、`make test-ratio`、`make verify` 和严格 OpenSpec 84/84 通过。对照[测试契约](../../../specs/engineering/test-execution/spec.md)，发现、选中和排除清单一致，普通 785、重点 race 72。按阶段、包、完整名称及结果比较，普通 2,142 和 race 137 条均通过，与起点零差异，含 37 个 seed 及两家压缩取消。原生 `make smoke` 61/61，37.575 秒，56 项确认终端恢复，另 5 项为插件非 PTY 场景。未在其他平台原生运行。
- [G20](../2026-12-19-cancel-single-headless-io/design.md) 接手余量 290。G21 独立快照仍存在 R01。后续[联合回归](../2026-12-19-cancel-single-headless-io/verification.md#联合回归)已在修复后核实真实信号、交付后的报告、主动释放租约与双协议续写。

## 实现复审

复审以同一提交为起点。独立快照只叠加本项的 Provider 测试和支持代码，未计入 G20。按原配置复查，耗时仅作记录。

- 显式缓存策略无效时两家原用例仍通过。改为在构造处失败，保留省略配置的正常对照。对两家 Post 恢复注入投影错误，原先空结果彼此相等，修复后 Patch、Write 和 Exec 合计六个分支均在投影处失败。两次压缩均检查 transcript 和下一序号。采样、目录、显式摘要与 Pre、Post 变体也已重新命中预期断言。
- D1 复审再减 33 行，累计 −73。D2 再减 4 行，累计 −30。OpenAI、Anthropic 和 testsupport 分别为 4,860、4,321、2,429 行。相对起点 `−128 − 130 + 155 = −103`。独立 P=97,960、T=65,173，余量 401。脚本、固定样本、测试选择及 race 策略不变。
- 独立 `make verify` 83.348 秒，普通 51.723 秒、重点 race 31.436 秒。785 / 72 个入口和 2,279 条实际结果均与原树一致，保留 37 个 seed 与两家压缩取消。macOS 原生 `make smoke` 61/61，41.431 秒，56 项终端恢复。未据此推断执行速度提升。
- 本项独立交接余量 401。G20 叠加后的实际结果、成本与真实服务边界见[复审后的联合回归](../2026-12-19-cancel-single-headless-io/verification.md#联合回归)。

## 归档

2026-12-19 已完成 19/19 项任务并归档。[测试执行](../../../specs/engineering/test-execution/spec.md)新增 2 条需求和 6 个场景，保留全部 22 个原有场景。

归档后在 [Linux 联合复验](../2026-12-19-cancel-single-headless-io/verification.md#linux-联合复验)中核对了双 Provider 压缩取消、恢复对照及 App 联合用例。独立快照的行数与执行集合仍使用同平台的 macOS 对照。
