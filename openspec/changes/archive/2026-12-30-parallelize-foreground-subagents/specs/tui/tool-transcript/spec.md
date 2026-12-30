## MODIFIED Requirements

### Requirement: Foreground work occupies one expandable parent row

每个父调用 SHALL 保留独立工具行、折叠和阅读锚点。当前帧两项相邻委派都已准入且尚未交付时提供紧凑的双项提示，空间不足时优先逐项状态。禁止仅凭相邻 ready 或历史位置推断并发。两家均按统一方式显示各自的角色与简述，运行中原位更新读取、查找、搜索的有界汇总和耗时，终态区分成功、受限、失败、取消及不确定。从父调用即能显示角色与简述。父 started 仅表明准备中，运行阶段按匹配当前调用的进度更新。最终按可核验事实展示工具次数、耗时、归一化用量和截断状态，用量按已提交样本聚合，三项输入与输出均有值或明确不适用时才合计，禁止再次计入 reasoning，未知保持未知。Ctrl+O 通过现有详情导航查看原任务、计数与同一冻结预览。不得把子输出流、逐项子工具行、文件内容、子推理、内部产物或日志路径加入主线。

#### Scenario: Keep a compact row on a narrow terminal
- **WHEN** 子操作短时间产生多次进度，用户滚动、调整窗口并展开工具详情
- **THEN** 同一父行更新，文字安全换行，焦点与滚动定位遵循现有规则。禁止逐帧追加、阻塞渲染或从 render 读取磁盘

#### Scenario: Restore a completed delegation
- **WHEN** 父结果已确认后迟到旧进度，用户恢复并再次进入 Ctrl+O
- **THEN** 历史仅取父已冻结的任务与证据，不受迟到消息影响，不重算耗时、查子日志或恢复运行态

#### Scenario: Keep existing controls
- **WHEN** 前台等待时用户提交输入、执行中断或尝试命令后台快捷键
- **THEN** 输入与中断归父回合，不显示虚构的后台、进程、任务或接管入口，不改变 Ctrl+B、/ps 或 /tasks 的现有用途

#### Scenario: Keep the terminal row when progress is lost
- **WHEN** 任务简述包含较长中文，子进度被全部丢弃，结果正文超过主线预览限制
- **THEN** 主线安全截短简述并从已确认结果显示终态，不因缺进度停留在准备中。Ctrl+O 从父历史按调用查看完整任务及冻结预览。无统计凭据时明确不可用，不捏造数字

#### Scenario: Follow an early second completion
- **WHEN** 前项还在搜索，后项收到 awaiting_delivery，用户正阅读后项详情
- **THEN** 后项显示等待交付，未确认的父结果页不提前显示成功、错误或正文。前项随后结束时撤下等待前项的提示，保留后项选择、草稿和滚动位置。后项交付后原位更新为其真实结果

#### Scenario: Preserve individual controls
- **WHEN** 两项简述相同且快速交错更新，用户在窄屏或无色模式通过 Ctrl+Y 切换一项并用 Ctrl+O 查看另一项
- **THEN** 展开状态、统计和任务各自绑定原调用。错误子身份、过时或迟到消息不能改变另一行。历史重开后保留两项终态，不显示活动批次提示

#### Scenario: Ignore repeats and expired waiting updates
- **WHEN** 等待交付快照以同一序号重复到达，或前项已经交付才收到等待快照
- **THEN** 同序号不重复计数、不改变耗时与阅读位置，不显示已失效的等待。若持续拥塞使等待快照全部丢失，仍按可靠父结果正常更新各行
