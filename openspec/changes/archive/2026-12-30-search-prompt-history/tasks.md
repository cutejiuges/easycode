## 1. 检索、输入来源与草稿

- [x] 1.1 从 `internal/tui/session_picker.go` 抽取共用的查询追加校验与末尾字素删除，保留各自的按键和错误状态。沿用 `TestPickerTextAndNarrowConfirmation`、`TestPickerRefreshUsesFinalIntentAndConfirmsOldSnapshot` 核对选择器仍按原条件请求页面。搜索覆盖多字符、独立空格、CRLF 和 Tab、组合字素、空退格、恰好 256 码点及超限整次拒绝。
- [x] 1.2 在 `editorState` 组合搜索状态。复用 `composerHistory` 的只读窗口和写时复制，首次有效查询才按原文字节去重和折叠 ASCII。用恢复历史混入同文、大小写差异、多行尾部命中和非用户消息，验证最近优先、边界不循环、空查询及无匹配不可接受，普通召回次序和旧 Model 快照不变。
- [x] 1.3 将首词意图的窄范围筛选移到普通召回取用处。区分恢复种子、已接纳对话、已提交实施正文和本地命令。仅凭对应输入身份确认本进程默认对话的技能或字面意图。扩充 `composer_history_test.go`，覆盖同文不同来源、较早提交迟到、接纳失败恢复、淘汰后迟到和打开期间追加，确认旧结果不覆盖最近事实。
- [x] 1.4 在实际替换前决定同文保护，复用 `composer.replace`、首词编辑规则及候选抑制。验证取消后仍可越过最新项找回原稿和光标，期间新增 Plan 提交即使淘汰旧项也不丢稿。验证接受完整多行文本并定位末尾，字面 `/compact @src/x`、历史 `/model` 技能、真实 `/effort help` 及同文 `/rewind` 草稿各按原意图处理。区分只改参数、改首词、普通续行与原样确认。

## 2. 焦点、显示与终端确认

- [x] 2.1 在 `chat_focus.go`、`chat_keys.go` 和 `chat_composer.go` 统一判断 Ctrl+R 的实际动作，保留原取回路径。沿用 `TestPromptSubmitHookReviewAndReturnedInput` 和接纳等待场景核对队首优先、合并超限、仅排队或队列已满、待取回、请求已接纳但未启动及已有活动回合。检查速查只收起一次，搜索内 Ctrl+D、Ctrl+B、Ctrl+O、Shift+Tab、Alt 组合键和粘贴均不穿透。
- [x] 2.2 接入审批、Hook 信任、问卷、Plan、回合及压缩结算和挂载退役。沿用现有阻塞交互辅助交错注入覆盖、返还、流式更新、解除、换绑及控制流关闭。验证恢复原选择、Plan 不抢焦点、旧挂载失效。核对 Ctrl+C 空闲仅关闭，活动和自动压缩按回合、独立压缩按压缩身份各定向停止一次，清理前不能重入。
- [x] 2.3 沿 `chatKey.local` 处理搜索，撤销旧文件候选，隔离已接纳的 `/context`、`/cache` 面板和 effort 局部反馈。复用 `file_completion_focus_test.go` 与 `TestHelpKeepsTranscriptReadsAndScrollIndependent` 的观察方法，确认旧文件结果不改稿、有效设置仍结算、搜索按键不增加目录发现或正文补读、背景阅读锚点和新消息保留。
- [x] 2.4 实现共用的列表、预览、插入点和可操作性布局。核对首处命中、显示顺序、控制及双向字符、无色、字素切口、超长组合序列与省略方向。验证 80×24、28×10 可用，缩至 1×1 不能盲选，恢复时仍为同一项。复用 `completion_terminal_test.go` 的输入解码路径验证分片粘贴只改查询。
- [x] 2.5 将搜索显示代次接入 `terminalGeometry`、`StartupModel.Update` 和现有整帧回执。沿用 `snapshot_test.go` 的真实外壳、可控写入和 `shortTerminal`，验证同宽改词或改选、旧帧、合帧、同尺寸重测、失焦、短写、审批后重显及无关流式刷新。当前结果显示前不能接受，回填后编辑框显示前的 Enter 或 Tab 无副作用，显示后的独立按键有效。无帧回执宿主可正常操作。
- [x] 2.6 更新 `help_view.go` 的 General 和速查，以及 `chat_space.go` 的动作提示。扩充 `help_view_test.go` 检查一列速查的 Ctrl+R 可见且依状态切换，Ctrl+D 不误导，General 保持浏览位置，完整帮助不执行。验证受保护的 `/new` 不提示创建，续行、原样确认和创建命令提示均符合真实分派。

## 3. 联合验收和文档

- [x] 3.1 在 `internal/app/completion_e2e_test.go` 的 `TestCompletionAndPluginBrowserConcurrentLifecycle/local` 复用两家协议的已有两份会话。保留原技能与补全步骤，只在恢复侧的最后续写中先搜索并确认回填 `seed`，再实际编辑成与直接侧相同的 `follow-up`。查找前至正式提交前日志字节和请求数不变，每侧续写仅提交一次。每个协议仍共五次请求，核对最后一对规范字节、原生顺序和指纹。用独立请求 ID 复查两边续写后的缓存来源、稳定、内容及原生指纹，确认查询和显示状态未进入请求。
- [x] 3.2 用隔离样本分别越过 100 项和正文合计 8 MiB，核对相邻折叠、最早淘汰和单项 4 MiB 边界。按设计的验证方法分开记录首次有效查找、后续未命中、导航、重绘和普通整稿替换对照。检查没有逐键全文副本、导航及重绘不重扫全文，关闭释放专用引用。原始样本与测量放临时目录，不扩大常驻脚本、fixture 或 race 清单。
- [x] 3.3 在原生 macOS PTY 上以实际 CLI 和本地模拟服务观察 80×24、28×10 下的 Ctrl+R、方向键、分片粘贴、光标、缩放、取消、回填、独立提交与恢复。核对请求次数及退出后的终端模式。用可控输出测试证明连按与短写顺序，禁止靠 sleep 判断。区分 PTY、物理终端和未测平台。
- [x] 3.4 同步 `docs/usage.md`、`docs/architecture/overall-architecture.md`、能力清单、阶段计划和实施记录，写明召回范围与已接纳输入的含义、命令和文件意图、返还优先及与会话选择和历史分支的区别。核对文档链接、测试名称和实际消息类型，遇到实际故障再更新踩坑记录。
- [x] 3.5 在实现后的工作树运行 `openspec validate --all --strict`、`make branch-check`、`make verify` 和原生 `make smoke`。记录测试比例、独立风险、实测耗时、架构边界和未覆盖项。分别说明当前基线的 Shell Ctrl+B、Ctrl+O 单项停止与并行 F14c 的联合验证范围。验收只保留简短结论，评审通过后再按仓库流程同步和归档。
