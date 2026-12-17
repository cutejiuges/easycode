## MODIFIED Requirements

### Requirement: Architecture verification covers contract escape paths

质量门 SHALL 检查所有核心边界（包括 Tool）的无约束动态类型泄漏、业务包绕过统一 JSON 入口、canonical 路径读取可替换全局 codec，以及本次移除的旧构造入口回流。构造器副作用检查 MUST 覆盖生产包而不只覆盖协议包，并以确定性生命周期测试补足静态分析不能证明的边界。

统一质量门 MUST 扫描 `cmd` 和 `internal` 下现有生产源码集合，含当前宿主未编译的平台文件。检测核心导出签名、接口与 record draft 的无约束动态类型，业务包直接引用 JSON 编解码入口、canonical 依赖可替换默认配置、内部持久化格式标记、旧构造入口及可静态识别的版本分派。诊断 SHALL 包含规则、仓库相对路径和对应符号或导入。临时占位能力受已批准的精确范围、阶段与退出条件约束，禁止 Runtime 或 App 接入。

codec SHALL 按条提供 JSON 数组分帧，验证定界及尾部 EOF，区分无效语法与底层读取故障并传播取消和接收方错误。Catalog MUST 保留严格条目校验及快照安装权。仅在整个数组成功后安装，不得因流式回调发布部分条目。

#### Scenario: Reject a contract violation fixture
- **WHEN** 负例暴露 Tool any 参数、在业务包直接解码 JSON、读取可变全局 codec 或重新引入已删除的简化构造入口
- **THEN** 架构检查失败，并定位到对应违规边界

#### Scenario: Keep legitimate boundary markers
- **WHEN** 代码使用外部 headless version、内容 revision 或 Provider opaque envelope
- **THEN** 架构检查不会把这些合法边界误判为多版本兼容实现

#### Scenario: Inspect real signatures and import bindings
- **WHEN** 核心导出参数、返回值、接口方法或 draft 经嵌套容器或本包别名暴露 `any` 或空接口，或业务代码以导入别名、函数引用、受管 API 的点导入绕开 JSON 入口
- **THEN** 质量门 MUST 定位违规。单独使用泛型形参约束、受控 `json.RawMessage`、固定 Sonic 配置或不属于受管包的同名方法不会触发误报

#### Scenario: Protect both prepared completion paths
- **WHEN** Provider 恢复旧的 `NewPreparedSampleWithDiscard` 或 `NewPreparedToolOutputsWithDiscard` 入口，或当前两个构造器之一失去显式 finalize 或 discard 回调
- **THEN** 静态检查 SHALL 拒绝该声明。合法的合并参数声明和样本的可变 ready 参数通过检查，回调实际执行语义继续由行为测试验证

#### Scenario: Preserve streaming catalog semantics behind the shared codec
- **WHEN** 读取合法快照、条目结构错误的快照、尾随额外值，或读取过程中发生取消或底层 I/O 错误
- **THEN** 流式 JSON 分帧 SHALL 由统一入口提供。合法快照保持原有顺序与内容，非法内容沿用重建流程，取消或 I/O 故障须向调用方返回，禁止发布部分结果或吞掉真实读取错误

#### Scenario: Distinguish truncation from an underlying read failure
- **WHEN** 正常 EOF 到达时数组尚未结束，或读取源自身报告非 EOF 故障，包含 `io.ErrUnexpectedEOF` 或返回部分字节同时报错
- **THEN** 仅正常读到的残缺内容可判为快照无效，保持已有锁等待协调重建。观察到的真实读取故障或取消 MUST 返回并清理资源，不得被已缓冲的合法字节或内容错误掩盖。完整空数组有效，空文件无效

#### Scenario: Reject a leaked placeholder or an internal version gate
- **WHEN** 生产代码在清单外新增阶段占位标记、移除既有占位的阶段或退出条件、Runtime 或 App 通过导入依赖接入占位包或直接使用可识别的预留身份，或在 Session、native、checkpoint、Catalog 契约中引入可识别的内部格式标记或版本分派
- **THEN** 统一验证 MUST 失败并定位到对应边界。清单内未接入的声明、拒绝非空预留值的检查、真实业务同名字段、外部版本、内容修订与原生 opaque 数据必须通过
