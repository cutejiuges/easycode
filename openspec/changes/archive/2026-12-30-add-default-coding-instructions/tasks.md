## 1. 固定主代理指令与上下文身份

- [x] 1.1 在 `internal/context/work_mode.go` 使用[设计中的唯一正文](design.md)，显式区分 Default 与 Plan，保留子角色优先。扩充 `TestPlanModeStableSourcesAndCatalog`，以独立固定的 1,024 字节和 SHA-256 核对默认指令，保留 Plan 原摘要和两个子角色原文，非法模式不能取得默认指令。
- [x] 1.2 调整 `ProviderProfile.canonical`，删除合法普通请求已不可达的空指令分支。核对 `planning_instructions_digest` 与 profile revision 分别来自原文与规范 profile，切回 Default 可复现。审阅 `file_cache_sources.golden.json`，只允许 profile 和相关组合指纹变化。
- [x] 1.3 复用 `internal/context/planning_test.go` 的边界和导入用例。用其他已知来源之和加独立期望 256 验证普通总量，Plan 仍为 316。验证普通有效上限相等可通过、超一 token 拒绝，以及自动阈值相等时具备触发资格。运行 `go test ./internal/context/...`。

## 2. 按用途选择请求来源

- [x] 2.1 在两家 `user_input.go` 的窗口规划与 `provider.ReadSamplingSources` 贯穿已有 `domain.RequestPurpose`。核对普通采样、候选、导入预检都选择 `RequestSample`，两家 `planCompactionRequest` 直接选择 `RequestSummary`。检查不再事后改用途，未知用途在发送前拒绝，无第二份可配置正文。
- [x] 2.2 在 `NewCompactionInput` 的原有校验点排除子角色和动态后缀，复用已有目录样本证明合法的普通子代理或 MCP 输入不能被当作摘要来源。验证手动、自动、PreCompact 复检与分支生成保持专用提示、完整内置目录、工具禁用和输出上限，顶层指令键在属性和正文中均缺失，探测仍独立。
- [x] 2.3 在 `internal/provider/openai/user_input.go` 的 `compileSamplingWindow` 复用 `preflightFull` 与当前回退状态。参照 `TestSummaryPreflightChecksWebSocketEnvelope` 的填充方法，验证完整 WS 恰满通过，HTTP 恰满但 WS 超限时拒绝，纯 HTTP 和已固定回退 HTTP 分别按适用上限处理。保留原摘要边界断言。
- [x] 2.4 核对 `PreparedUserInputs.CheckRequest` 失败发生在该批次提交前，候选可丢弃，无该输入追加、拨号、游标更新或隐式 HTTP 重试。复用现有 SessionStart、Stop 与异步上下文的限额处理，确认保留可识别的大小错误和已提交事实。对比普通与临界大小的预检成本，记录独立风险、耗时和分配，不向默认质量门引入重复的大输入矩阵。

## 3. 核对两家协议的实际编码与固定样本

- [x] 3.1 调整两家 `input_fixture_test.go`、`request_test.go`、`cache_test.go` 中跳过指令选择的普通请求入口，复用生产采样计划。保持固定期望独立，补齐 WS 期望结构的顶层字段。以结构化字段与原生顺序检查项目、技能、同文用户内容和工具结果，不按全文计数判断注入次数。
- [x] 3.2 核对 Messages 关闭缓存、5m 与 1h 的 `system` 原文一致，既有消息、工具断点及推理字段保持。复用 `TestProviderRequestErrorIsSanitizedAndNotRetried` 确认服务拒绝不删字段重发。
- [x] 3.3 核对 Responses 的 HTTP、完整与增量 create 均含原样 `instructions`。复用 `TestWebSocketDurableIncrementalAndReset` 的模式与目录切换序列，以及摘要独立连接、握手回退和发送后失败用例，验证完整逻辑指纹、后缀、游标、重置原因、thread key 和单次发送。
- [x] 3.4 按[样本审计表](design.md)逐条复核普通请求对象。基线为 Messages 55 条、Responses 50 条。去掉新增顶层键后其余规范字节相同，54 条摘要编码、2 条 Plan 请求与原生及 Session 现行 fixture 全部保持。不要把人工派生的摘要增量编码用作实际连接证据。
- [x] 3.5 单独审阅两份 `runtime_effort_requests.golden.jsonl`，核对 40 条普通记录仅改变 `request` 和 `properties`，`native`、名称、顺序不变，40 条摘要记录整行不变。关闭样本更新开关后运行 `go test ./internal/provider/...`，含 `TestRuntimeEffortRequestPolicyGolden`。

## 4. 验证用户可见行为、恢复与隔离

- [x] 4.1 复用 `internal/app/plan_mode_test.go` 和既有无头入口测试，核对实际指令与目录，保留显式技能、问卷和审批断言。验证 `--print` 聚合整轮文本且失败丢弃，`--json` 与流式输入的事件序列不变。严格格式下的模型表现另行记录。
- [x] 4.2 通过 `TestPlanModeHostDiagnostics`、`TestPlanModeCompactionAndRestore` 和 `TestMCPBoundaries` 等核对模式、推理设置与动态声明各自的生命周期。核对待发送目录可收缩、普通成功基线不因查询或失败推进，工具、追加输入和 Stop 续采样仍用同一指令。批准新回合不授予工具权限。
- [x] 4.3 复用 `internal/app/agent_test.go` 与子线程恢复链路，核对 Explore 和 Review 保留原有角色摘要、只读工具及独立上下文。父回合在委派前后使用同一默认正文。检查未触及 F14b 的停止、调度和 UI 控制。
- [x] 4.4 运行现有缓存恢复、手动与自动压缩、跨协议摘要分支集成用例。核对同一线程及实际来源下连续与恢复的完整规范请求、原生项顺序和指纹等价，恢复不重放工具。区分源摘要、目标最短输入预检和真实首轮，检查目标拒绝时无目标对话发送。
- [x] 4.5 原位调整 `scripts/plan-mode-smoke.py` 的判别条件，分别核对 Default 与 Plan 的稳定前缀，保留原目录和历史配对断言。用 `make test-ratio` 和差异检查确认脚本净增为零且业务与测试比例符合规约，由最后的 `make smoke` 验证完整交接和终端恢复。
- [x] 4.6 按设计在获准端点用相同合成项目对照原构建与候选构建。核对只读审阅、纯 JSON、修复验证、既有修改保留和拒绝后无绕行或虚报。逐项记录协议、实际模型、行为偏差与未测限制。出现偏差先定位再复验，不以模拟结果代替服务观测。

## 5. 文档与质量门

- [x] 5.1 同步总体架构、能力清单、近期实施计划和使用指南，核对产品路线图与踩坑记录。检查当前文档已说明默认指令、整轮文本聚合、成本、摘要例外和 WS 临界拒绝，不改 F14b 状态。
- [x] 5.2 核对最新主规格及 `fix-responses-patch-creation` 的同名 Responses 条款，列明同步时保留的指令、工具数量、strict 语义与完整帧预检。审查依赖方向、单一来源、无兼容分支、无重复副作用和敏感内容泄漏，不覆盖其他变更。
- [x] 5.3 执行 `make branch-check`、`make verify`、原生 macOS `make smoke` 和 `openspec validate --all --strict`。在本变更 `verification.md` 留下简短结论，含实际场景与终端恢复、必要新增测试的风险和耗时、端点覆盖与限制。原始请求、日志和凭据不进入变更。
