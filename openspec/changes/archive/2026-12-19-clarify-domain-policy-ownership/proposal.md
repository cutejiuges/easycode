## Why

领域层同时保存 Hook 身份、配置别名、面向模型和终端的文案，还持有普通 Plan 请求的完整指令。浏览器还用标签识别筛选行，工具阻断与崩溃补偿共用文本生成路径，移动指令也可能让请求与上下文估算、缓存指纹分叉。

## What Changes

- 明确 Hook 配置输入与规范事实的边界。用户、项目和插件共用声明入口解析工具别名，领域层只接收已规范化的能力集合，继续约束事件与范围、身份、匹配和执行证据。分开验证进程内信任载荷、工具日志引用以及压缩和会话来源的持久化 matcher。
- Runtime 在在线阻断与未完成计划的恢复补偿中共用安全摘要，已提交结果沿用冻结字节。TUI 按有类型的范围分组和刷新，文案只影响展示。
- 让上下文规划和普通请求编译共享唯一的模式指令来源。按相同的完整请求比较连续与恢复路径，分开检查增量传输和压缩摘要。明确 Plan 续轮与批准方案后转入默认模式的区别。
- **BREAKING** 同步替换内部声明解析、范围展示和 `WorkMode.Instructions` 等入口，收敛重复的压缩范围解析别名。外部配置、Provider wire、Session 和用户界面维持当前行为。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `architecture/single-current-contract` 约束配置别名与 Hook 事实的分界、反馈归属，以及估算、缓存和两家普通请求取得同一份模式指令的依赖方向。

## Impact

- 路线图 G18 依赖已归档的 G04。涉及 `internal/domain`、`extension/hook`、`runtime`、`tui`、`context`、`provider` 及直接使用旧入口的测试。预期只增加 Provider 公共采样入口到现有上下文包的单向依赖。
- 对照 [命令 Hook](../../../specs/extension/command-hooks/spec.md)、[Plan 模式](../../../specs/runtime/plan-mode/spec.md)和[提示缓存](../../../specs/provider/prompt-caching/spec.md)。不引入新包、通用策略框架、兼容读写或格式变更。
- 与 G19 可独立评审、验收和回退。G18 不改工具目录、准入规则或 G19 的任务测试。两项使用第七阶段开始前的同一组固定请求作为对照，分别核算测试规模。
