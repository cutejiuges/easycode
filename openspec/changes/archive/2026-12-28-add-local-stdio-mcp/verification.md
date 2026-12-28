# 本地 stdio MCP 验收

## 2026-12-28 真实验收修复后的交叉复核

- 以拒绝发布和延迟回执复现取消问题。[宿主](../../../../internal/extension/mcp/owner_darwin_test.go)在放弃确认被消费后立即回收候选（0.06 秒）。[面板](../../../../internal/tui/mcp_test.go)不再因迟到回执打开确认页，后台命令占用许可时继续等候，空闲后丢弃旧确认。[披露检查](../../../../internal/tool/mcp_catalog_test.go)拦截结构化结果内嵌 JSON 文本中的敏感赋值。面板和披露用例各不足 0.01 秒。
- [包选择](../../../../internal/extension/mcp/cache_darwin_test.go)区分空缓存与目录权限异常（0.13 秒）。实际终端另验清单缺失和恢复，损坏副本不再显示为可复用。按下述 DNS 验收方法重新从 PyPI 准备固定版本，核对锁和全部 14 个文件。正常构建在无 uv、uvx 的 PATH 下分别通过 Messages、Responses 调用 `calculate`，默认拒绝零执行，批准仅一次，移走配置后恢复无重发。
- macOS 两种协议均接入 DeepSeek `deepseek-flash`，复验后台命令期间禁止管理和提前审批、自然退出或定向停止后再派发，以及发送后中断的唯一不确定结果、退出提示和恢复。含上述 PyPI 用例共完成 14 个回合、25 次采样，均恢复终端。原生 npm、uv 受控准备、程序视图和私有卷专项通过。
- Ubuntu amd64 的 8 项 Linux 原生沙箱和后台命令测试、6 项终端测试通过。授权前后均验证默认拒绝，按测试程序逐项临时授权并撤销。277 份策略文件、161 个已加载配置、用户命名空间限制和原安装程序均与验收前一致。Linux arm64、Windows amd64 仅交叉构建。
- `make branch-check`、`make test-ratio`（130433/81126）、`make verify`（89.74 秒）、macOS `make smoke`（61/61，38.42 秒）及额外 15 项定向 race 通过。

## 2026-12-28 公开 PyPI 与 uvx 补验

- macOS arm64，受保护的 Python 3.9.6 和 uv 0.11.24。使用三个独立空缓存，分别按 `uvx turbomcp demo`、`uvx turbomcp@latest demo` 和[固定版本示例](../../../../docs/usage.md#添加配置)先取消再确认下载。浮动写法各取索引和三个候选，固定写法取索引和一个候选。uv 离线求解、按哈希安装后都选中 [turbomcp 0.4.0](https://pypi.org/project/turbomcp/0.4.0/) 的 `turbomcp.__main__:main`。锁内 SHA-256 与 PyPI 发布摘要一致，14 个安装文件与另行取得的官方 wheel 逐字节相同。该包没有运行时第三方依赖，传递依赖由原生受控专项覆盖。
- 本机 DNS 返回保留地址。仅下载验收构建通过 Go overlay 为 `pypi.org` 和 `files.pythonhosted.org` 提供 Ubuntu 解析的公网地址。保留实际拨号地址检查、官方主机名、TLS 验证、原始索引与制品，未改系统 DNS。正常构建在原网络环境下明确更新得到 `package_source_blocked`，选择索引字节不变，仍可连接、刷新和调用原副本。
- 真实源复现有效 wheel 因 `binary/octet-stream` 被拒。[包源回归](../../../../internal/extension/mcp/registry_test.go)限定该类型只用于已授权的 wheel，索引和 npm 仍拒绝。另复现安装器缺失时详情仍引导下载与更新。[面板回归](../../../../internal/tui/mcp_test.go)验证空缓存给出工具提示，有效副本可复用，两种状态都不提交不可用的准备操作。两项普通测试均不足 0.01 秒。
- 正常构建在测试进程 PATH 无 uv 和 uvx 时重启，用已核验副本发现 6 项，只共享 `calculate`。在真实 PTY 中接入 DeepSeek `deepseek-flash`，Messages 覆盖默认版本与 `@latest`，Responses 覆盖固定版本与浮动版本更新失败后复用。每种协议均完成 6 个回合、10 次采样。每组默认拒绝未启动，单次允许只执行一次，随机整数算式的服务响应、原生结果与模型答案一致。移走配置后 `--resume` 成功，原记录前缀不变，未重发。离线指包的复用和服务运行，模型请求仍需联网。
- `make branch-check`、`make test-ratio`（130417/81073）、`make verify`（90.34 秒）、macOS `make smoke`（61/61，39.79 秒）和[原生包准备专项](../../../../docs/testing.md#本地-mcp-验收)（23.64 秒）通过。

## 2026-12-28 真实模型端到端验收

使用 DeepSeek `deepseek-flash` 的 Anthropic Messages 和 OpenAI Responses 兼容端点，真实 PTY 通过 HTTP/SSE 运行。仅统计每项最后一次通过的场景，采样数包含有意中断前的模型调用，完成回合数排除这些中断。连通性探测与排查重跑不计入。

| 协议 | 完成回合 | 模型采样 | 工具审批决定 |
| --- | ---: | ---: | ---: |
| Anthropic Messages | 31 | 53 | 20 |
| OpenAI Responses | 31 | 52 | 20 |

- macOS 使用受限 Node.js 和 Python 脚本。两种协议各从 75 项手选 2 项，验证默认拒绝零发送、逐次允许、结构化结果、数字进度、同批 MCP 与 Read 顺序、刷新保留旧快照、重连重采、撤销及移除服务后恢复。67,029 字节正文仅交付 65,536 字节，模型通过 `ReadArtifact` 取回末尾随机回执。
- 用固定目标的本机转发核对真实请求。单项共享前后工具数由 10 变为 11，Plan 模式为 7。确认前替换为内容相同的新配置文件触发 `mcp_definition_changed`，没有执行，后续回到 10 项。敏感结果、RPC 错误和不支持的资源分别收口，合成标记未进入请求、终端或日志记录，同一连接随后成功。
- 两种协议均复现发送后中断时核实提醒被断流提示覆盖、CLI 误报目录清理失败。[终端](../../../../internal/tui/mcp_test.go)与[宿主](../../../../internal/app/session_list_titles_test.go)回归分别不足 0.01 秒和 0.01 秒。修复后两端均只记录一次不确定结果、原生配对和 `turn_failed`，保留核实提醒，以 `session_write_failed` 和退出码 1 关闭并恢复终端。移除配置后 `--resume` 正常续聊，原记录前缀不变，未重发。
- 两种协议都用正常构建离线启动 `npx` 的公开 npm 服务及 `uvx` 的受控 wheel，分别调用 `echo` 和 `lookup`。准备时先拒绝再确认。本机官方源解析受限，npm 仅在验收构建替换 DNS 结果并保留 TLS 和地址校验，uv 使用受控索引及真实求解器。公开 PyPI 的补验单独统计，未验证两家原厂模型。
- macOS 的 F12 后台任务阻止共享变更与 MCP 提前审批。Responses 验证自然结束，Messages 验证中断等待保留原进程及 `/ps` 停止。Ubuntu amd64 两种协议各完成 4 个回合，F11 按平台限制不可用，F10 原生沙箱覆盖拒绝和放行，F12 覆盖后台回执、结束与恢复不重跑。真实请求经 SSH 转发在 Mac 上认证。仅对校验过的测试 CLI 临时放行用户命名空间，清理后 277 份策略文件、161 个加载项、全局限制和已安装程序与基线一致。
- `make branch-check`、`make test-ratio`（130383/81042）、`make verify`（88.61 秒）和原生 macOS `make smoke`（61/61，39.30 秒）通过。

## 2026-12-28 工作树复核

- [终端回归](../../../../internal/tui/mcp_test.go)复现了合并翻页时可跳过尚未显示的审批内容、短详情页越界和后台命令结束后面板仍停在只读状态。管理确认和逐次审批现按实际写屏回执推进，拒绝忙时操作不再中断轮询。macOS 真实 PTY 中，Responses 覆盖后台命令自然结束、原地继续选择与中断等待，Messages 覆盖 `/ps` 定向停止。使用本地模拟模型、受限 Shell 和 Node.js 服务，未调用线上模型。
- [连接回归](../../../../internal/extension/mcp/owner_darwin_test.go)验证 4 个名额、同名换绑和来源撤销。以管道读到请求为界，移走配置后共享立即归零，已发送的调用可接收原答复，随后连接退出。终端实测放回同一文件后，下一请求与恢复请求均只含 10 个内置工具。
- [资料回归](../../../../internal/extension/mcp/snapshot_darwin_test.go)覆盖选中配置改名及敏感赋值。[结果回归](../../../../internal/tool/mcp_catalog_test.go)覆盖错误字段大小写、转义换行后的凭据、结构化摘要混入残缺正文及恢复时违反原输出约束。同轮测得连接与资料回归分别为 0.04 秒、0.01 秒，其余四项均不足 0.01 秒。另验本机 npm、uv 准备、程序视图及只读卷清理。
- Ubuntu amd64 通过 8 项原生沙箱与应用集成测试、5 项真实 PTY 场景及 6 项声明与协议测试。临时授权只针对逐个核验的测试程序。卸载后默认拒绝对照通过，主机策略、已加载规则、全局限制与已安装程序均与基线一致，临时目录已删除。最终 Linux CLI 及两个原生测试程序与实测副本逐字节相同。Linux arm64、Windows amd64 仅交叉构建。

- [控制互斥回归](../../../../internal/runtime/resume_permit_test.go)验证管理请求不能夹带 Shell 命令，也不能越过交接许可，普通测试耗时 0.01 秒。额外 race 覆盖后台交接、重叠读取、审批写屏、来源撤销及 RPC 收尾。对比 `100b3527`，含测试的 Go 不可达函数检查未新增发现。
- `make branch-check`、`make test-ratio`（130364/81007）、`make verify`（94.094 秒）和 macOS `make smoke`（61/61，39.258 秒）通过。OpenSpec 严格校验 101/101。已核对本变更 19 份规格、359 个场景及 F12 的输出制品、输入补全增量，F10 三份规格无直接重叠。

## 合入 F12 后的复验

2026-12-27 快进到 `100b3527`。合并命令类型、运行时资源、回放预算和补全冲突。按标题合并[输出授权](specs/session/output-artifacts/spec.md)和[输入补全](specs/tui/input-completion/spec.md)，保留主线新增的四个场景。复核 19 份增量规格共 359 个场景。

- 在原生 macOS 终端复现后台命令未结算时面板仍可提交共享复核的问题。将命令忙碌状态纳入 `MCPView`，管理面板只允许浏览并保留草稿。[工具选择回归](../../../../internal/tui/mcp_test.go)扩充 5 行，修复前失败，修复后通过，普通测试耗时不足 0.01 秒。
- 用本地模拟模型、真实受限 Shell 和 Node.js 服务验证跨回合行为。Responses 通过命名管道控制自然退出，Messages 通过 `/ps` 定向停止。两者都先写入一次后台回执，在 `background_exec_finished` 之后才出现 MCP 审批。每次批准只发送一次，恢复时没有重跑或披露本地后台输出。另验中断等待中的后续回合，未审批、未发送，原命令继续并正常结算。
- 最近一次 `make branch-check`、`make test-ratio`（130193/80869）、`make verify`（77.138 秒）、原生 macOS `make smoke`（61/61，38.746 秒）通过。额外 race 覆盖后台交接、重叠读取和空闲许可。显式启用原生映像的三项测试均通过，包准备 24.61 秒、工具链和快照 5.46 秒、卸载重试 2.56 秒。
- Ubuntu 实机已验证 MCP 定向测试、`/mcp` 平台限制及 `/ps` 可用。Linux 仍不启动本地 MCP 服务。Windows amd64 交叉构建通过。

### Ubuntu 原生沙箱与后台命令复验

在 Ubuntu 24.04.4 LTS amd64 开发机按 [F12 验收记录](../2026-12-27-add-background-process-control/verification.md)和[测试步骤](../../../../docs/testing.md#已批准命令转后台的验收)复验。使用当前工作树构建的 Linux 程序、真实 Shell 与宿主 PTY，Responses 和 Messages 使用本地 SSE 模拟服务。

- 核对 SHA-256 后，依次为 root 持有、测试账号不可替换的 `builtin.test`、`app.test` 和 `easycode` 固定副本临时授予 AppArmor `userns`，每次只加载一条精确路径规则。程序均由普通账号运行。授权前及撤销后，同一测试路径均返回 `sandbox_unavailable`。
- [Linux 专项](../../../../docs/testing.md#linux-前台命令验收)的 8 个顶层测试全部通过，覆盖启动前取消、工作目录换绑、配置保护、审批绑定、双协议真实执行与恢复。宿主可连接测试用回环、非回环和工作区 Unix 套接字。后台命令中的父子进程各收到 3 次 `EPERM`，监听端没有新连接。
- 13 个授权下的 PTY 场景通过，覆盖拒绝反馈、短命令、草稿左移、tmux 3.4 默认前缀透传、长命令滚动、停止确认与缩放。命名管道控制命令退出，验证交接前后只启动一次，写入等待结算，重叠读取不能授权覆盖。阻塞回复完成帧后，中断来源回合会停止命令，中断后续回合则保留命令。
- 标准输出和错误输出各 625,000 字节，私有文件逐字节一致。本地预览共 260,412 字节，双流可切换、分页，`--continue` 后仍可读。模型只收到原回执，恢复未增加请求。定向停止、原截止时间超时、空闲退出和强杀测试宿主后，后代均释放文件锁。强杀后恢复只补一次 `background_interrupted`，未重跑。正常退出核对终端属性恢复。
- 卸载规则后额外运行一次 CLI 拒绝对照。批准写文件仍返回 `sandbox_unavailable`，无文件产生或后台提示。已删除全部测试副本与暂存目录。复查 277 份策略文件、161 条已加载规则及已安装程序的摘要与验收前一致，全局非特权用户命名空间限制保持为 1。

## F11 初次验收

2026-12-27，基线 `2c139dee`。原生验收在 macOS 27.2.1 arm64 进行。复现入口见[测试说明](../../../../docs/testing.md#本地-mcp-验收)和[连接步骤](../../../../docs/usage.md#连接本地-mcp-服务)。本文只记录结论。

### 交互与恢复

- 在 132×55 PTY 中分别运行 Responses 和 Messages。模型端为本地 HTTP/SSE 模拟服务，CLI、沙箱、Node.js 服务、标准输入输出与会话仓库均实际运行。未调用线上模型。
- 每种协议实测两次启动、三次共享确认、四次调用审批。75 个工具中过滤并只选两项。仅连接时请求含 10 项内置，授权期间八次采样均为 12 项。第一次在 Read、MCP、Glob 同组中默认拒绝，服务共收到三次 `lookup`，每次批准对应一次 RPC。长 UTF-8 结果截断并通过 `ReadArtifact` 续读，进度中的合成消息未写入会话。
- 改动原始资料后，刷新显示工具增、删、改并清空共享。重新分享读到旧快照，断开重连后读到新值。撤销及移走配置后 `--resume` 各发出一次仅含 10 项工具的请求。历史仍可用，终端属性恢复，正常退出后无残留卷。强杀宿主可能留下挂载，调试中曾核验归属后手动清理一处。
- 两家 `TestMCPNativeRestore` 核对原生顺序、请求字节及指纹。另验 Messages 断点和 TTL、Responses WebSocket 切换目录后全量重发。固定的 [MCP 会话](../../../../internal/session/testdata/current/mcp.jsonl)在五个记录边界恢复，覆盖取消、不确定状态、结果配对和再次打开不重复写入。

### 准备、隔离与平台

- [原生专项](../../../../internal/extension/mcp/preparation_darwin_test.go)以受控 npm 包和 wheel 运行真实本机求解、安装及导入。`TestPackagePreparation` 用时 24.07 秒，`TestInstalledProgramView` 5.39 秒，`TestPrivateImage` 2.65 秒。验证可读授权资料、不可读原路径及无关依赖、卷只读、卸载失败后持有责任并重试。
- 面板另用受控源验证 `npx`、`uvx --from` 拒绝、显式准备、刷新、断开、离线重启与更新失败保留旧锁。两份已安装的受控制品均以未修改的 CLI 离线启动。在 42×18 PTY 中提前确认被阻止，完整翻页后各发一次真实调用并成功续写。
- 本机 DNS 将官方源解析到保留地址，正常构建拒绝下载。验收专用构建仅将三处官方域名解析结果换成在 Ubuntu 取得的公网地址，保留主机名、实际地址限制、TLS 校验和面板确认，未修改系统 DNS 或产品策略。真实 npm 源准备 `@modelcontextprotocol/server-everything` 后，用正常构建离线发现 16 项并刷新，再次启动后只共享 `echo`，批准一次并核对返回文本。真实 PyPI 源完成 `cowsay` 的 wheel 准备。本机受信 Python 3.9 缺少 `mcp-server-time` 兼容候选，后续使用兼容的 `turbomcp` 完成第三方服务调用。
- Ubuntu 24.04.4 LTS amd64 真机运行交叉编译的 F11 测试和 CLI，验证声明、RPC、审批、离线恢复、TUI、`/mcp` 平台提示及 PTY 恢复。F10 配置保护、授权绑定和拒绝测试通过。首次沿用主机默认限制时，`TestLinuxStopBeforePreparation`、`TestLinuxNativeForeground` 返回 `sandbox_unavailable`。临时授权后的结果见[后续复验](#ubuntu-原生沙箱与后台命令复验)。Windows amd64 仅交叉构建。

### 质量门与独立风险

- `make branch-check`、`make test-ratio`、`make verify`（109.061 秒）及原生 `make smoke`（61/61，37.060 秒）通过。业务与测试 Go 行数为 128066 与 79997，比例 1.6009∶1。脚本 4930/4933 行，未新增常驻脚本。固定样本共 327 个、5258447 字节。
- 常规测试中，`TestPackageSelection` 检出选中副本被覆盖或篡改（0.39 秒），`TestMCPRecovery` 检出恢复时的重复结算（0.47 秒），`TestMCPReservation` 检出保存额度错误（0.08 秒）。新增定向 race 为 `TestOwnedProcess`（进程组回收，1.04 秒）、`TestRPCDiscovery`（发现失效，0.01 秒）、`TestRPCCancellation`（写出与取消，0.02 秒）及 `TestMCPAdmission`（审批、同步和发送次序，0.06 秒）。时间来自本轮单项报告，未累加并发耗时。
- F11 的 19 份规格与已归档 F10 的 3 份无重叠，未改命令启动器或共享进程接口。与 `fix-responses-patch-creation` 同标题的 5 项要求保留原场景。单变更严格校验及全库 100 项严格校验通过，`go mod tidy -diff` 和 Git 空白检查通过。
