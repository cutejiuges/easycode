## 1. 明确检查输入和规则

- [x] 1.1 对照现行 `architecture/single-current-contract`、AGENTS.md 与 `internal/architecture` 记录保留检查及新增规则的映射。确认现有源码扫描覆盖跨平台生产文件，沿用既有排除。区分自动检查、行为验证及人工审查的范围。
- [x] 1.2 在现有架构包使用精简内存源码正反例，覆盖导入别名与局部遮蔽、点导入、函数引用、嵌套动态值、本包别名、类型形参和异平台文件。确认每个反例报出预期规则、相对路径和符号或导入，解析失败不能算命中。

## 2. 恢复质量门

- [x] 2.1 在同一生产源码扫描结果上检查核心导出构造器、接口、record draft、JSON 入口和可变第三方默认 codec。证明原 `catalog/storage.go` 触发 `json.NewDecoder` 诊断，合法 RawMessage、固定配置与现有 Provider 泛型通过。
- [x] 2.2 增加当前唯一契约和旧构造回流检查，验证受管字段或标签中的版本门禁、直接历史分派、两个旧的 `WithDiscard` 入口及失去任一完成回调的当前构造被拒绝。核对合并声明、可变参数、headless 版本、内容 revision 和原生 opaque 数据通过。
- [x] 2.3 对照五处占位的路径、声明和文件注释。验证阶段或退出条件缺失、清单外阶段占位、Runtime/App 经导入图接入或直接使用可定位预留身份会失败。空值校验和 `transcript_projection.go` 的真实同名字段通过。

## 3. 归位快照数组解析

- [x] 3.1 在 `internal/codec` 形成最小同步流式入口，验证按条交付、空数组与空文件、定界、截断、尾随值及回调拒绝。复用 `array_test.go` 核对原计数上限和超限前停止语义不变。
- [x] 3.2 用可控 Reader 区分正常 EOF 下截断和源端 `io.ErrUnexpectedEOF`，覆盖末段字节伴随 EOF、伴随非 EOF 错误和条目间取消。核对错误链，不以缓冲区的合法内容吞掉已观察的读错。
- [x] 3.3 将 Catalog 迁至该入口，移除按裸 `io` 或 `json` 错误推断损坏的逻辑。保留严格字段、唯一性和排序。复用 `list_integration_test.go` 与 `storage_test.go` 验证坏快照在后续协调重建，取消和读错清理资源且不安装部分条目，合法读写字节不变。
- [x] 3.4 对真实源码运行架构检查，确认 Catalog 诊断消失、对应负例仍失败，`internal/codec/global_isolation_test.go` 继续证明第三方默认配置无法改变规范字节。

## 4. 验收与交付

- [x] 4.1 在 `docs/testing.md` 与治理路线图同步可执行规则、检测限制及测试入口。核对新增测试净行数、架构测试耗时和统一执行清单，无新脚本预算、CI job 或默认 race 扩张。
- [x] 4.2 在实现分支运行 `openspec validate restore-architecture-guards --strict`、`make verify` 和原生 macOS `make smoke`，核对执行集合、耗时、测试规模及终端恢复。同步主分支后，复核分支详情退出与恢复命令同批到达的 PTY 故障，保留场景、超时和终端恢复断言。将简短验收结论和未覆盖风险写入 change，原始输出留在忽略目录。
