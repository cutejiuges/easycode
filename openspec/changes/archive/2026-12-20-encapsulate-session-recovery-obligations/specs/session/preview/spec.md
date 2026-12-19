## ADDED Requirements

### Requirement: Preview includes independently unfinished recovery facts

只读预览 SHALL 在已验证前缀存在待修复尾部、主回合恢复义务或任何尚需独立收尾的已持久化事实时标记未完成。仅剩已结束或未启动的可选工作、普通历史失败、无须写入的内存反馈时 MUST NOT 因这些事实标记未完成。该标记不得赋予修复或切换权限。

#### Scenario: Preview a checkpoint with unfinished activation

- **WHEN** 手动压缩提交后只有压缩来源的 SessionStart 计划尚待收尾，当前没有活动回合
- **THEN** 成功的只读预览标记未完成，不生成占位正文，不结算检查，不修改字节。真实恢复收尾后再次预览不再因该计划标记未完成

#### Scenario: Reject invalid history instead of labeling it incomplete

- **WHEN** 前缀本身不符合回放语法或读取被取消
- **THEN** 保持失败或取消结果，释放借用的资源，不用未完成标记代替合法性校验，也不向界面交付部分成功结果

#### Scenario: Distinguish an undelivered decision from idle history

- **WHEN** 已持久化的 Stop 决定仍有交付或回合收尾义务，或只剩已启动但尚未结算的独立异步运行
- **THEN** 预览标记未完成，不触发交付或结算。完成真实恢复后，先前的失败记录或已经结算的运行不再使其显示未完成
- **WHEN** 历史上某个分支切点仍有运行，当前来源末尾已经完整收尾
- **THEN** 预览按当前尾部判断。历史切点仍受其自身的可用性约束，预览完成不能解除该约束
