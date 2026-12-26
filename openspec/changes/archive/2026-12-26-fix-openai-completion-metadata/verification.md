# OpenAI Responses 完成元数据修复验收

2026-12-26，macOS arm64，Go 1.24.13。在含 F07 的工作树上复验。以下数据采自同步主规格与归档前。

## 回归与复审

- 修复前 [HTTP](../../../../internal/provider/openai/integration_test.go)、[WebSocket](../../../../internal/provider/openai/websocket_test.go)、[计划投影](../../../../internal/provider/openai/plan_mode_test.go) 及[归并失败表](../../../../internal/provider/openai/usage_validation_regression_test.go)共 9 个反例误接纳。修复后各自通过。保留原有重复成员、合法缺省、明确成功、恢复请求与缓存指纹对照。
- 同一 CLI 在本地服务发送完整 Patch 和矛盾完成帧时，修复前弹出审批，修复后显示草稿和等待，随后只记录一次失败。无成功样本、用量、工具就绪、Hook 或执行，文件保持原样。下一次显式请求没有携带失败输出。仅替换为合法终态可正常进入审批。WS 失败连接退役，未降级重发，下一次显式请求使用完整输入。
- 复审发现类型解码错误会夹带相邻正文，两个 HTTP 回归在修复前失败。事件信封与响应元数据均改用固定错误。额外核对 14 组字段边界和 3 类错误回显，另用 CLI JSON 验证 4 类协议错误及真正的 failed、incomplete。每次请求仅一次，未见合成错误正文进入输出或会话。实际 App 压缩核对错误对象、拒答和合法对照，只有成功样本写入检查点和可信用量。
- 使用 DeepSeek `deepseek-flash` 的 Responses、Messages 兼容接口和隔离的合成数据，两家均通过草稿、单次批准、默认拒绝、冷启动恢复、生成中取消、终端恢复及 stream-json 非交互拒绝。未发现凭据进入被检输出和会话。矛盾帧只在本地注入，未对官方托管模型或 Linux、Windows 原生终端验收。

## 成本与质量门

- 相对 F07 实施完成时，业务 Go 净减 25 行，测试 Go 净增 51 行，未新增测试入口、脚本或 fixture。四项扩充用例在普通测试报告中合计 0.03 s。全仓业务与测试行数比为 1.4854:1。
- `make branch-check`、`make verify` 通过。测试阶段用时 109.58 s，普通 920 项、审计 race 73 项均无失败或跳过。另跑 HTTP、WS、计划和摘要的定向 race，包耗时 1.92 s。未运行全量 race。
- `make smoke` 原生 61 项通过，用时 48.86 s。`openspec validate --all --strict` 92 项通过。核对原归并要求 20 个场景完整保留，新增 2 个冲突场景。

## 归档复核

2026-12-26 已同步 Responses 归并主规格并归档。原有 20 个场景加 2 个冲突场景均已核对，归档后严格校验 91 份主规格通过。
