## ADDED Requirements

### Requirement: Cancelled metadata replay aborts reconciliation before publication

目录协调 SHALL 将本次操作的取消和截止时间传递至每份日志的元数据回放。若在回放中观察到取消或超时，协调 MUST 释放当前日志租约，停止处理其余线程，不将该线程计作损坏或忙碌，不发布本轮构建的任何部分结果。首次发布前取消不得安装内存快照或写出新快照文件，原有无效文件不得被覆盖。已有快照在本次发布前取消时保持内存与磁盘内容不变。

协调 MUST 向调用方保留可识别的取消或超时。取得日志租约后，关闭失败必须能独立识别，即使它与取消同时发生。宿主不得把这种失败作为安全取消或可直接重试的普通刷新失败。Catalog 的锁由取得它的所有者按既有生命周期释放。已经发生的快照替换及目录同步失败仍按原发布契约处理。

#### Scenario: Cancel with a previously validated row in memory

- **WHEN** 已有可查询快照，本轮已准备新行，在另一份日志的元数据回放批次间取消，后面还有待处理日志
- **THEN** 不开始下一份日志，已准备的行不可见，旧条目及快照字节不变，成功清理后可重新取得该日志租约。调用者收到取消，不返回一次成功的部分协调报告

#### Scenario: Timeout during initial reconciliation

- **WHEN** 尚未安装快照，回放某份日志时已到截止时间
- **THEN** 不发布初始快照，不写入或修复日志。返回超时错误，不得将空的候选集合当作已完成的刷新

#### Scenario: Do not hide failure to close a journal during discovery

- **WHEN** 选择器协调期间持有的日志租约关闭失败，包括回放同时观察到取消或截止时间到期的情形
- **THEN** 不能查询或安装本轮候选。调用方可分别识别租约清理失败和已发生的取消或超时。选择器按已有致命清理失败流程退出，不因请求已过期而丢弃清理失败
- **THEN** 若仅取消且清理成功，不标记为致命清理失败，旧显示状态不得冒充已完成的新刷新

#### Scenario: Preserve busy and invalid handling without cancellation

- **WHEN** 未发生取消，枚举到真实占用或已确认损坏的日志
- **THEN** 已索引的占用项保留原投影，未索引占用继续报告发现不完整，损坏项沿用既有排除规则
