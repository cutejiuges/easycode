## ADDED Requirements

### Requirement: Foreground delegation keeps the parent output contract

一次性 headless 和 stream-json SHALL 允许普通父模型调用前台子任务，保持外部 v1 既定结构、父级事件顺序、最终答案、用量口径、退出码与中断语义。不得对外发布私有进度、子事件、子答复流、子历史、Hook 输入或诊断正文。子用量独立归属，非交互宿主不运行两种子观察命令。

#### Scenario: Complete one delegated request
- **WHEN** 子进行多次读取，父依据结论完成回答
- **THEN** 一次性输出只出现既定父回答。stream-json 仅含既有公开父级信息，不引入子线程事件或重复统计父 usage

#### Scenario: Cancel while waiting
- **WHEN** 非交互宿主在子流活动时收到中断
- **THEN** 停止子操作并按原退出和关闭约定交还资源。不得打印半截子回答或伪造父成功

#### Scenario: Keep private worker traffic internal
- **WHEN** 子流输出与父回答使用不同的可识别测试文字，且子执行期间产生独立的采样、工具进度和结束信号
- **THEN** 两类非交互输出均不能泄露子内部事件、子用量或子流文字。不因丢弃内部进度而误判父已结束。父正常引用其取得的委派结论仍按父回答处理
