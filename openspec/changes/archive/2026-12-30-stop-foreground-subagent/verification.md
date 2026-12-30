# F14b 单独停止前台子代理验收

在 macOS arm64 和 Ubuntu 24.04.4 amd64 上使用 Go 1.24.13，按[设计](design.md)和[实施任务](tasks.md)验证。交付范围为当前交互实例内的单项停止。后台驻留、通知、协作、模型工具和 headless 操作均未扩展。

## 契约与证据

| 增量规格 | 验收结论 |
| --- | --- |
| [输入控制](specs/runtime/input-control/spec.md) | [命令](../../../../internal/protocol/status_test.go)和[控制循环](../../../../internal/runtime/agent_loop_test.go)验证五项身份、去重、提交撤销、宿主退役及封锁。仅匹配目标可取得一次取消权。[外部编码](../../../../internal/headless/stream_event_test.go)和[输入解码](../../../../internal/headless/stream_input_test.go)拒绝新命令与拒绝码外泄，固定样本未改。 |
| [执行与清理](specs/runtime/foreground-subagent/spec.md) | [名额测试](../../../../internal/subagent/control_test.go)和[写入与清理测试](../../../../internal/runtime/agent_test.go)覆盖两次准入之间停止、期限、首输入与候选接收、终态撤权、资源交接和关闭阻塞。关闭期间仍能查询，名额和租约保持。已接收的终答保留，取消不退预留。清理不确定时封锁并中断同伴。[观察回归](../../../../internal/runtime/hook_background_test.go)验证取消后不补启动脚本。 |
| [父回合](specs/runtime/chat-turn/spec.md) | [本机双协议测试](../../../../internal/app/agent_test.go)用同名委派，Responses 停第二项，Messages 停第一项。确认目标连接断开、输入可取回、同伴成功、Read 与两项委派及 Grep 各自配对，后缀和续轮继续。同一前缀重开后的请求字节、原生顺序和两项指纹一致。[WebSocket 游标](../../../../internal/app/session_branch_e2e_test.go)及缓存 golden 通过。父中断保留已完成的同伴，未执行后缀补取消。[回放](../../../../internal/session/replay_test.go)接受父已交付的无凭据取消。恢复仅补缺口，有凭据按原结果补交，缺凭据即使已有子终态也按 `outcome_uncertain` 收尾，占用或损坏不改父日志。 |
| [转录与确认](specs/tui/tool-transcript/spec.md) | [帧与交付测试](../../../../internal/tui/agent_view_test.go)覆盖同名、简述截短、两批序号、合帧、短写、粘贴、失焦、缩放、抢占、重新挂载、两项回执反序和结果先到。确认未写完不能提交，旧键不能操作新层，控制回执不能替代实际结果。 |

## 代码复查

- 重新核对[两份参考实现](design.md)中的定向取消、终态竞争和清理责任。修复前，[读批故障注入](../../../../internal/runtime/search_owner_test.go)在取消时丢失关闭错误，[父结果写入阻塞](../../../../internal/runtime/agent_test.go)时已完成项仍持有计时器。修复后首次关闭失败即封锁交付，后续捕获器仍逐一归还，计时器与名额各按自身生命周期释放。执行树在锁外取得上下文信号。
- [交互回归](../../../../internal/tui/agent_view_test.go)复现了失焦重绘后回车落入列表、等待提示遮住父回合失效回执、控制关闭只显示通用错误。修复后仍需看到有效新画面，等待状态与父控制资格独立处理，退出画面保留原有工具风险提示并列出未确认项。
- 真实 PTY 复现了失焦报告和回车合并时误停。修复后[读取边界测试](../../../../internal/app/terminal_input_unix_test.go)与同组 PTY 输入均通过。恢复报告后紧跟回车，粘贴 20,024 字节含中文、焦点报告、方向键及回车，均未触发停止。重新明确选择后仅目标断开，终端属性恢复。

## 真实服务与 Linux 复验

- 使用 DeepSeek 的 Responses 和 Messages 兼容端点，在两台机器上各完成 3 组独立 PTY 验收。四组在两项同名委派都进入子回合后立即操作，Responses 从列表停止第二项，Messages 从详情停止第一项。另两组分别在 Linux 的 Responses 停第一项、macOS 的 Messages 停第二项，均等目标完成一次采样和一次读取后再停。延迟停止时，已发生的读取和非空用量在子终态与父凭据中一致。
- 6 组均仅目标返回 `subagent_cancelled`，同伴各完成两次读取。父结果按原调用顺序交付，每项只产生一个 `subagent_finished`，线程身份、序号、结果及预览匹配。每组重启并用 `--continue` 恢复父会话，能复述同伴读到的随机标记，未重复委派。12 次 CLI 退出均恢复终端属性。测试目录和终端输出未检出所用密钥，会话中未检出临时控制请求 ID。
- Linux 另用本机协议服务复验窄屏、缩放、长中文、焦点报告与回车合并、长粘贴、分别停止两项和父中断。一次性及 stream-json 输出未暴露交互控制。全仓普通测试在私有目录环境（`umask 0077`）下 996 项通过，修复后重跑 `app` 包的 137 项均通过。定向 race 覆盖取消、交接、阻塞关闭、双协议、终端和断流。
- Linux 的组可写目录会让 Hook 检查在首请求前拒绝输入，复现了[断流测试](../../../../internal/app/headless_e2e_test.go)无期限等待和[委派测试](../../../../internal/app/agent_test.go)误报超时。复用私有测试工作区，断流用例在返回后校验请求次数，异步用例检查提前结束。保留原权限策略和断流、取消、租约断言。在 `0775` 检出目录与 `umask 0002` 下 9 项相关测试通过，整轮中断和单项停止分别用时 0.16 和 0.39 秒，5 项委派定向 race 通过。两端 1,303 个 Go 源码和模块文件的内容校验一致。

## CLI 与质量门

- 隔离 HOME 和工作区，以本机 SSE 服务驱动真实 macOS PTY。88×24 从列表停止 #2，40×12 无色模式从详情核对原任务并停止 #1。默认回车、Esc、缩至 28×5 后恢复重选、36×6 长中文简述翻页均通过。仅目标连接关闭，同伴和父终答保留。另验分别停两项仍续轮，单项停止后 Ctrl+C 中断父回合。退出状态为 0，终端属性复原。一次性与 stream-json 在普通输入和实际委派中均未输出私有进度或新增控制内容。
- `make branch-check`、`make test-ratio`、`git diff --check` 和新文件格式检查通过。业务 Go 净增 709 行，测试 Go 净增 949 行，全仓 135090 / 84060，比例 1.6071。测试脚本 4930 / 4933 行，脚本、fixture 和默认 race 清单无改动。
- `make verify` 通过，75.697 秒。普通测试 1038 项通过，3 项 MCP 原生镜像测试需显式启用 `EASYCODE_TEST_MCP_IMAGE`，本次未启用。默认 race 81 项通过。定向 race 另覆盖取消权、写入、交接、终端帧、双协议和断流。双协议停止及续写测试普通运行 1.40 秒、race 1.13 秒，打开与关闭交接测试分别为 0.19 和 0.30 秒。定向 race 中读批回收 0.11 秒、父结果写入竞争 0.09 秒、帧与回执竞争 0.02 秒，合并输入回归不足 0.01 秒。
- `make smoke` 原生 61 项通过，40.677 秒。`openspec validate stop-foreground-subagent --strict` 与 `openspec validate --all --strict` 通过，合计校验 107 项。已检查增量规格和文档链接。
- 本次真实请求经 DeepSeek 兼容端点，未测试 OpenAI 或 Anthropic 官方服务。Windows amd64 仅交叉编译 CLI，未实测 Windows 或手工操作图形终端窗口。开发机临时工具链、构建缓存及测试会话已清理。远端已接收的请求仍可能计费，停止请求不能保证撤销已接收的终答。
