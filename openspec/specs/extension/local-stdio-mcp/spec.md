# extension/local-stdio-mcp Specification

## Purpose

用户可以从受控的本机或项目声明中选取一个本地资料服务，查验访问范围，主动启动和发现工具。连接、对模型共享、失效和退出各有明确归属，不会因为进入仓库或读取历史而执行外部程序。

## Requirements

### Requirement: Local declarations have explicit provenance and bounded contents

系统 SHALL 仅在用户显式请求管理时发现新声明，来源限于用户根 `~/.config/easycode/mcp.json` 与本工作区根 `.easycode/mcp.json`。每份最多 64 KiB，唯一顶层对象成员 `mcpServers` 最多含 8 个服务。名称由 1 至 32 位小写 ASCII 字母、数字与不连续的内部短横线组成。声明只允许必填 `command`（4096 字节）、可选字符串数组 `args`（32 项共 8 KiB）、可选规范工作区相对子目录 `readRoot`（1024 字节）和用户脚本专用的可选 `scriptRoot`（4096 字节）。缺失文件为空。重复字段、类型错误、空命令、非法 Unicode、控制字符、凭据、环境参数、URL 与未知字段 MUST 使该来源整体不可用。格式合法但不支持的入口仅禁用该服务。禁止搜索祖先、任意环境替换、从工作区查找运行器或拼接 Shell。

MUST 在实际打开的对象上检查身份、普通文件、当前属主、非组及其他用户可写、单链接、大小和读取一致性。用户文件须私有。逐段拒绝链接替代，跨来源同名两项均不可启动。检查失败不影响另一独立来源的有效声明。

已接纳的候选和连接 MUST 在相应授权边界复核原来源与同名冲突，不依赖面板保持打开。只允许核对原有对象，不能自动接纳新配置或按相同命令合并不同来源的信任。校验失败只撤销受影响的资格。出现同名冲突时两项均不得继续准入。普通启动、无有效绑定的采样和离线恢复不因此读取配置。

#### Scenario: Revalidate a bound declaration without discovering a replacement
- **WHEN** 面板关闭后，原条目的参数边界变化、文件被同名替换，或另一来源新增与已连接服务同名的声明
- **THEN** 下次复核时撤销受影响资格，不用替代对象执行，不启动新服务。仍有效的独立服务不受影响

#### Scenario: Conflicting declarations cannot shadow a trusted command
- **WHEN** 用户和项目均声明 docs，项目另有合法的 index
- **THEN** 两个 docs 都显示冲突，index 仍可独立审阅，尚未启动任何程序

#### Scenario: Replace a source during its read
- **WHEN** 已打开项目声明发生变化，或用户文件经链接指向其他文件
- **THEN** 仅隔离有问题的来源，错误不包含文件正文、参数或敏感路径

### Requirement: Common package declarations select exactly one executable entry

系统 SHALL 接纳以下受限声明，并在启动前区分原始声明、实际运行时与唯一服务入口。不得把运行器及其参数当成通用命令执行。包名、版本和服务参数必须分别校验。入口后的参数只作为服务数据原样分项传递，不影响准备、解释器和安全选项。

- `npx` 可带单个 `-y` 或 `--yes`，随后为一个普通或有作用域的 npm 包名，可附精确版本或 `@latest`。主包须有唯一可选 JS 入口或与去作用域包名唯一匹配的 JS 入口。
- `uvx` 可带工具名、工具名加 `@版本` 或 `@latest`，也可使用 `--from`、分发名可附 `==精确版本`、明确的命令名。入口须唯一属于所选 Python 分发的 console scripts。
- 拒绝多包、命令字符串、任意索引、范围版本、路径和直接 URL、Git、编辑安装、任意解释器选项及其他运行器模式。不能以绝对路径或替代解释器绕过限制。

#### Scenario: Parse scoped and named entry declarations
- **WHEN** 用户提供 `npx -y @example/notes-mcp@1.2.3 --stdio` 或 `uvx --from example-clock==2.0.1 clock-mcp` 的分项声明
- **THEN** 前者指向已指定版本与独立的服务参数，后者只选指定分发的 clock-mcp 入口。两个配置均不能授权下载或启动

#### Scenario: Reject an ambiguous or executable runner option
- **WHEN** 声明包含运行器的 Shell 选项、外部包源或所选包中没有唯一入口
- **THEN** 不执行该服务或尝试猜测。声明本身非法时也不访问包源，已有其他有效服务可独立使用

### Requirement: Dependency preparation requires separate bounded consent

仅 macOS 空闲交互普通聊天 SHALL 为无有效副本的依赖准备或明确更新提供独立的一次性授权。确认前必须列明来源、包选择、实际准备工具、可访问的公共包源、披露范围和本机写入范围。授权绑定本次激活、来源、精确声明、动作和所审阅限制。打开面板、查询、预览、恢复、共享、启动、工具调用、Plan、headless 与 `-y` 均不得代为授权或触发网络查询。不得自动安装解释器或准备工具。

依赖准备 MUST 仅由宿主包源适配器在本次确认后访问指定公共源。npm 限 `registry.npmjs.org`，Python 限 `pypi.org` 与 `files.pythonhosted.org`，仅允许经校验的 HTTPS 只读索引和关联制品。准备进程禁止访问网络、用户环境、工作区或已有包缓存，禁止运行下载的程序、安装脚本和源码构建。整个操作至多 120 秒、512 个分发、128 MiB 下载、512 MiB 暂存和 32768 项。超限或取消时停止获取并确认清理。

宿主 MUST 限定本次顶层包及已核验元数据所声明的依赖和制品。按实际拨号目标验证 IP 和 TLS，禁止检查后重新解析、重定向、非公开地址、代理和认证。获取候选也计入下载、暂存和时限。安装须使用求解选定的同一组已核验制品。工作锁、虚拟源、临时路径、日志和管道信息不得进入发布清单、会话或服务。

#### Scenario: Decline a cold start despite a yes flag
- **WHEN** 无缓存的项目包配置含 `-y`，用户查看后拒绝准备
- **THEN** 没有 DNS 查询、网络请求、包进程、服务启动或信任记录，仍能使用其他服务

#### Scenario: Stop unsafe dependency resolution
- **WHEN** 依赖解析需要未经许可的地址、执行安装脚本、使用源码构建，或制品的完整性不匹配
- **THEN** 受限动作不得发生，不发布可启动集合，不转用用户环境或宽松参数，不披露原始错误和凭据

#### Scenario: Complete preparation without launching the server
- **WHEN** 用户确认下载且所有适用依赖通过验证
- **THEN** 得到可审阅的本地副本，准备资源已退出。没有启动 MCP、披露目录或允许工具调用

#### Scenario: Pin the selected downloads across preparation phases
- **WHEN** 解析后安装请求换成同名不同哈希的包、请求未关联路径或复用上一任务的输入通道
- **THEN** 阻止对应访问或安装，不发布集合，无临时位置、管道信息或部分锁留在可用副本中

### Requirement: Only the host can reach package registries

准备进程、获准子进程和常驻服务 MUST 在操作系统层禁止所有网络访问，包括回环、其他本机地址、IPv4、IPv6、UDP、其他端口与宿主套接字。包源适配器不开放本机监听端口或通用转发。限定 `localhost`、双栈端口占位、随机凭据或只设置离线选项均不能替代此约束。服务不继承任何准备资源或授权。

npm 求解 SHALL 由固定适配器载入已核验的本机 npm 随附的 Arborist，通过任务专有匿名管道传递有界包名与元数据。单次一个请求，精确核对已登记的名称，作用域仅规范化一次。不得提交原始 URL、命令、路径或任意请求头。安装用无查询通道的独立进程、空缓存与 `npm ci --offline`，禁用脚本、链接、审计及资助请求。仅宿主可在临时工作锁中替换制品位置，保持依赖图、包位置、版本和 SHA-512 integrity。安装与启动保留 `node_modules` 相对层级及模块边界。

Python 求解 SHALL 使用受保护的只读候选目录、固定解释器和经核验的 wheel。以 `--offline --no-index --find-links` 限定来源。禁用用户配置、解释器下载与源码构建。由 `uv pip compile` 确定精确版本和哈希，按锁安装只暴露选中制品，使用新缓存与 `--require-hashes --no-deps --link-mode copy`。核对每项 SHA-256、实际安装记录及所属分发的唯一入口。候选不足、求解失败或任一强制限制不可用均不得放宽权限、猜测版本或发布部分内容。

#### Scenario: Deny other listeners even at the same port
- **WHEN** 本机测试分别在 IPv4、IPv6 回环和非回环本机地址的同端口持有独立监听者，准备工具或服务尝试访问
- **THEN** 任何监听者均收不到连接。准备任务不申请监听端口，不能以允许某个地址或临时令牌重试

#### Scenario: Resolve a scoped package and preserve module resolution
- **WHEN** 主包有作用域、唯一 JS 入口和必须导入的传递依赖，查询只提供登记元数据
- **THEN** 原生求解器锁定两项，安装可完全离线，核验原始来源与哈希并保留模块层级。撤销查询管道、删除暂存后可在独立只读视图启动

#### Scenario: Resolve wheels only from the verified directory
- **WHEN** 本地候选含一个满足约束和一个不满足约束的传递版本，移除兼容版本或篡改其预期哈希
- **THEN** 兼容版本存在且摘要一致时按锁安装，缺失或不一致时无可发布的新集合。不会从其他目录、共享缓存或网络补包

#### Scenario: Reject invalid metadata channels
- **WHEN** 收到越界名称、任意转发、跨任务答复、断管或被替换的准备工具
- **THEN** 未授权上游请求为零，拒绝本次准备。清理工作锁、管道与临时卷，不影响仍有效的旧副本

### Requirement: Verified dependency sets are reusable offline and updates are explicit

每个可复用集合 MUST 固定实际运行时、平台、全部选定包及传递依赖的精确版本、来源、制品完整性、安装树与唯一入口。发布前核验完整集合，不能暴露部分内容。复用前验证对应关系、实际对象和完整性。浮动版本含 latest 在首次解析后沿用同一已选集合。普通连接与刷新工具不得后台查更新。更新只在断开后经用户主动批准，切换接纳前取消、确认未提交、未确认启动或新服务未通过发现时保留旧选择，不自动回退执行。

缓存 SHALL 限于用户独占的私有根，独立于工作区、Session、Catalog 和 artifact，持久总额含临时预留至多 2 GiB。只保留制品、可验证清单及必要的本机关联摘要，禁止保存启动信任、用户命令行、模型凭据和调用授权。并发更新不能替换正在使用的内容，回收不得删除活动或被选定的有效集合。损坏、工具链失配或缺失时失败并提供显式重新准备入口，禁止自行补下载。

本地待选副本与已选关联 SHALL 分别提交。连接握手并完整发现后才能接纳切换，复核旧选择、候选、来源和取消状态。跨进程持独占租约按预期代次同步并原子替换，过期者不能覆盖胜者。已接纳的切换必须确认结论，无法确认时隔离此关联，禁止凭其启动或隐式回退。当前连接还须通过激活与目录复核，失败由原所有者退役。副本与选择均不授予连接或共享许可。

#### Scenario: Reconnect from a verified set without network access
- **WHEN** 用户重启后断网，配置未固定版本，已有同一声明、入口和运行时的有效已选副本
- **THEN** 不访问包源或运行包管理器，显示实际锁定版本。重新确认后可以连接、发现和调用，旧授权均不继承

#### Scenario: Race an update against a reader
- **WHEN** 另一聊天正在使用某版本，当前更新被取消、丢失提交资格或新服务发现失败
- **THEN** 旧进程与选择不被修改，没有部分可执行副本或失去所有者的临时写入

#### Scenario: Recover the winning selection without a live connection
- **WHEN** 新版本已发现，另一实例抢先提交了选择，或本次切换接纳后发生退出
- **THEN** 过期者不改写已选值。已接纳者先确认实际提交结论，无法确认时禁止启动，退出中新连接不发布且最终被回收

#### Scenario: Detect a damaged cache
- **WHEN** 缓存清单正常但入口或任一已锁定依赖的实际字节被替换
- **THEN** 拒绝启动或复用，禁止无提示重新安装，原有独立服务不受影响

### Requirement: User scripts execute from a reviewed local snapshot

用户配置 SHALL 支持以 `node`、`python3` 或 `python` 加首项脚本路径，以及直接声明 `.js/.mjs/.cjs/.py` 脚本。只允许本用户目录下的绝对路径或前导 `~/`。项目声明无权指定个人脚本。实际文件、路径链和所有权须核验，禁止链接绕行、其他用户可写、工作区、凭据目录、缓存及私有状态。不得执行 shebang、交互或内联代码。按脚本类型确认解释器，不能从项目解析可执行对象。

默认只授权单文件。显式 `scriptRoot` 须为包含脚本的用户专用代码子目录，与资料范围隔离，最多 4096 项、64 MiB。不得隐式扩大到主目录、全局模块、父目录或工作区依赖。拒绝含凭据、私密配置、启动钩子或不可核验文件的代码候选，不能默默忽略此类文件后扩大读取范围。资料根不得用作默认工作目录、模块查找或自动装载路径。审阅与实际执行 MUST 绑定同一份只读代码和所选解释器。来源、解释器、入口或依赖变化使原确认失效，需重新审查。脚本不自动安装依赖，退出清理本次快照。

#### Scenario: Start a local script with its own modules
- **WHEN** 用户明确选择包含入口及本地模块的专用目录并批准启动
- **THEN** 指定解释器只能从审阅过的代码范围及必要运行库加载，服务收到独立参数，没有下载、包安装或对其余用户目录的访问

#### Scenario: Change the selected source after review
- **WHEN** 用户确认前脚本被替换、依赖树改变或解释器换绑，或项目试图指定个人脚本
- **THEN** 旧确认不能启动替代对象。项目声明不能读取个人脚本来准备或预览

### Requirement: One reviewed launch only permits bounded local discovery

仅 macOS 的空闲交互普通聊天 SHALL 允许用户显式批准一次受限启动。审阅须展示来源、实际程序、独立参数、资料范围和限制。确认绑定本次激活、配置与工作区身份、精确声明、实际运行时、入口、适用的制品锁或脚本树、资料根身份、快照摘要、实际卷身份及隔离约束。启动前重验，失配、拒绝或接纳前取消必须零启动。启动中、已连接或尚未清理完成的服务合计至多 4 个。重新连接必须等旧实例清理完并重新审阅。启动、恢复、列出服务、预览、headless 和非支持平台 MUST NOT 自行启动、共享或授予调用权限。

#### Scenario: Replace an approved executable or change arguments
- **WHEN** 用户审阅后程序变为可替换对象、参数改变或资料根发生换绑
- **THEN** 本次确认不能使用，没有启动或自动重试

#### Scenario: View a declaration with no launch rights
- **WHEN** 打开含项目声明的会话并检查配置，或在第五个服务上尝试连接
- **THEN** 查看只展示本地信息，容量不足时明确拒绝新增连接，既有连接不被驱逐

### Requirement: A service cannot exceed the reviewed operating system access

服务 MUST 由受保护的系统入口直启已审阅的原生程序或已核验的解释器与固定代码。按实际对象确认入口和依赖身份，不能因可写路径、目录换绑或再次查找加载替代内容。仅可读本次已审阅的代码视图、必要运行库和独立授权的资料快照。准备阶段的网络、索引与暂存权限在启动前必须撤销。不得授予网络、宿主套接字、文件写入、额外进程、终端、继承凭据或不必要的描述符。任何情况下均不能直接读取工作区。指定资料根时只允许读取审阅过的一个资料子树快照及必要的进入元数据。禁止越界、链接绕过、跨挂载扩权、VCS、配置、私有 Session、索引、其他缓存、artifact 及其别名。不能维持约束时 MUST 拒绝且不得退回普通命令执行。

#### Scenario: Open a documentation service with an explicit data root
- **WHEN** 获准的服务从已授权的 docs 快照读取测试文档并尝试写入、联网、派生程序或读取相邻目录
- **THEN** 仅目标资料读取成功，其余均不可用，服务不能访问宿主密钥和终端

#### Scenario: Rename or alias an allowed directory
- **WHEN** 运行中已审阅的目录被重命名并被其他目录或链接占据
- **THEN** 新对象不得获得自动读取权，无法维持隔离时连接不可继续使用

### Requirement: A reviewed snapshot pins executable code and approved document contents

本地快照采集 SHALL 在用户确认范围后才允许，独立限时 120 秒。`readRoot` 只允许从当前工作区一个非根子目录采集，依据已打开的真实句柄逐项核对来源、类型、设备、链接数、路径和读取一致性。拒绝链接、跨挂载、特殊文件、禁止目录及别名、秘密、冲突名称、未完成或变化的采集。资料目录与文件共计最多 4096 项、资料总计 64 MiB，独立于脚本限制。任一超限整批不发布。没有授权资料时，工作目录为空。

宿主 MUST 使用操作系统保护下的不可替换对象。用户可写来源的工具链、脚本、包依赖及资料使用独立于原路径的加密只读映像，分离准备和服务权限。验证受保护挂载点、卷归属及只读性、实际入口和卷内清单，去除映像路径及明文暂存，保持卷和使用凭据到退役完成。禁止按路径直接开放可变目录、用普通私有副本或两次 stat 替代不可变绑定。受保护的系统程序和必要运行库可使用经严格验证的原位置。不支持所需隔离时禁止执行，不能提权。

仅在隔离视图中复现获准资料的相对层级，不改写实参，不注入模块搜索路径。批准前资料或绑定失配必须重新审阅。已连接后编辑普通资料不改变本次副本，刷新工具不能更新资料，需重新连接。发现根身份换绑或卷失效 MUST 停止后续准入。只读视图不作为持久包缓存，不能以此获得调用资格。

#### Scenario: Maintain the reviewed contents after a same-name replacement
- **WHEN** 宿主持有原 FD，资料、解释器、入口或依赖的源路径被替换，或资料目录被换成含外部硬链接的同名目录
- **THEN** 任何获准访问只能使用原先审阅的内容。批准前失配零启动，活动服务不能读到替代对象，检测到绑定失效时停止准入。不得以保留 FD 但仍按旧路径重开作为成功

#### Scenario: Reject invalid or oversized document trees
- **WHEN** 快照包含跨设备条目、未授权链接、私有配置，或第 4097 项使采集超限
- **THEN** 拒绝整个候选，回收暂存，不发布残缺的目录、不运行服务或回退读取工作区

#### Scenario: Update documents only on a new reviewed connection
- **WHEN** 用户编辑了 docs 下的普通文件并刷新工具，然后断开且重新审阅新快照
- **THEN** 首次连接保持原资料，刷新不读入变更。仅第二次确认建立的连接可以读取新内容，不恢复旧共享或审批

### Requirement: The connection negotiates a bounded stdio exchange

连接 SHALL 只接受按行定界的 UTF-8 JSON-RPC 2.0 对象，行尾为 LF 或 CRLF，双向每帧最多 1 MiB 不含行尾，深度 32、值数 32768。拒绝批量、重复键、非法 Unicode、尾随值、半行结束与矛盾响应。每连接同一时刻最多一个本端请求，本端正整数 ID 严格递增且只接受同类型、同 ID 的一次响应。每连接待发帧至多 8 个且合计不超过 2 MiB。协议破坏或过载隔离本连接。stderr 持续排空，不作状态或正文。

启动 SHALL 在自确认连接起 10 秒内（包含启动及全部发现，已单独结束的依赖准备不计入）完成 `initialize`、核对 `2025-11-25`、服务信息及 tools 能力、发出 `notifications/initialized` 再请求 `tools/list`。不声明其他客户端能力。反向 `ping` 按原 ID 应答。其他合法反向请求返回 `-32601`，不转交模型或用户。通知无应答，进度不延长截止时间。

首个本端请求 MUST 带 `protocolVersion`、`capabilities:{}` 和含产品名与构建版本的 `clientInfo`。响应必须含匹配的协议、`serverInfo` 的名称和版本及对象形式的 `capabilities.tools`，可选 `listChanged` 必须是布尔值。协商不成直接关闭。初始化通知完整写出前不得请求发现。反向请求按方向和类型独立，字符串 ID 最多 128 UTF-8 字节，整数须在安全范围，单连接至多 4096 个反向请求 ID，重复或超额退役。两方向可用相同 ID。初始化期间可按原 ID 回应 ping，结果为空对象。

#### Scenario: Accept the negotiated tools capability
- **WHEN** 服务声明支持目标协议和工具，在发现时发送 ping 和采样请求
- **THEN** 只在初始化完成后开始发现，正确应答 ping，拒绝采样且不创建额外模型请求

#### Scenario: Keep initialization and reverse requests independent
- **WHEN** 等待初始化响应时收到服务的整数 1 和字符串 1 两个 ping，其后收到本端请求 1 的响应
- **THEN** 按各自类型回复两次，只有本端响应推进握手。若该响应缺少 tools 能力则关闭，不降级、不开始发现

#### Scenario: Isolate broken framing or an unknown response
- **WHEN** 服务发出超长无换行帧、错误类型的响应 ID、重复响应，或只返回其他协议
- **THEN** 该连接不可用，不发布其候选目录，其他服务仍可用

### Requirement: Discovery publishes a complete reviewed set for one target

一次发现 SHALL 按原游标顺序最多读取 16 页、256 条原始工具、累计 4 MiB。游标上限 4096 字节，缺失才表示结束。重复游标、同服务重复原名、超限、中断或中途失败时不得发布部分目录。显式刷新也共用 10 秒。单项不支持时须标出原因。

共享 MUST 从本次完整发现结果中独立确认一个非空可用子集，绑定激活、模型目标、服务实例、发现与选择代次、原始名称及定义摘要。连接、选择草稿和刷新成功均不产生共享。确认前及批准、派发前须复核原绑定。目标变化、刷新、变更通知、来源失配、撤销、退出或断开立即撤销受影响的后续资格。旧视图只可用于查看差异，已经接纳发送的调用仍按原身份结算，重连与刷新均须重新共享。

`tools/list` 首次没有游标，响应 MUST 有 `tools` 数组，空数组合法。同一实例可串行完成多轮发现，同时只准一轮，重复刷新不得排队。新一轮重置页数、游标、字节和截止时间，沿用连接内不复用的请求 ID。`notifications/tools/list_changed` 即使未声明也先推进通知代次并撤销旧资格，再合并显示提示。开始发现、最后一页、候选发布和实际共享必须核对同一实例及通知代次。期间再变化则整轮作废，不自行重试。首次发现失败不建立可用连接。刷新失败只在原传输健康且无未决请求时允许显式再刷新，否则须手动重连。

#### Scenario: Finish pagination without implicit sharing
- **WHEN** 第一页返回空字符串游标，第二页不含游标
- **THEN** 第二次请求原样带空字符串，面板展示整套发现结果，仅确认共享后才能用于下一次普通采样

#### Scenario: Repeat discovery on a healthy connection
- **WHEN** 同一实例已完成首次发现，连续刷新两次，首轮刷新期间又重复触发，第二轮收到迟到的旧发布回执
- **THEN** 每轮从无游标开始，发现操作身份各异。重叠请求不入队，旧回执不能改变新视图。即使集合相同也须重新确认共享

#### Scenario: Revoke a listing during refresh
- **WHEN** 已共享服务发出 `notifications/tools/list_changed`，随后刷新出现游标环或再次收到变化
- **THEN** 不再接受旧定义，不自动循环发现，不发布新页或回退旧集合，其他服务不受影响

#### Scenario: Reject a stale publication after the last page
- **WHEN** 最后一页已到达但候选未发布，读取者连续收到两次工具变化，其中一次来源未声明通知能力
- **THEN** 仅展示一次需刷新提示，旧轮次不能发布，旧审批资格同时撤回。再次完整刷新得到空数组时显示零项且不能共享

### Requirement: A connection settles one dispatch and owns its final exit

`tools/call` SHALL 仅接受获准的原始工具名和精确参数。接纳与取消有唯一顺序。接纳前取消零发送，接纳后至多发送一次，30 秒内必须取得终态，更早的取消优先。可能已写出且无法确认完整响应时 MUST 报告 `outcome_uncertain`，不得重新连接补发。先接纳的完整关联响应不能被晚到取消覆盖。

取消通知 MUST 限于发送方自身尚未完成的请求。不得向 `initialize` 发送取消。其它已发请求放弃等待时最多尝试一次 `notifications/cancelled`，不含外部原因，不为此延长等待或重用槽位。反向、未知和迟到取消不得结束本端请求。已取消请求的迟到响应不能修改结算。

退出、失败、交接和回滚 MUST 停止接纳，取消未完成工作，关闭输入并排空，500 ms 后仍未退出则请求终止，再过 500 ms 强制结束。只确认一次最终退出，全部读写、等待与句柄清理完成才报告完成。启动错误管道与协议隔离，不能向服务泄漏宿主描述符。准备进程组的主进程退出后仍要回收其受控后代，不得仅凭管道 EOF 或主进程退出宣告完成。等待超时不得放弃所有权、复用未清理实例或向已回收进程发信号。不能把错误正文、stderr 或原始报文带入诊断与历史。

#### Scenario: Lose a response after sending
- **WHEN** 服务已收到调用却在确认前断开
- **THEN** 原调用只发生一次，连接退役，向上报告不确定，禁止自动重发

#### Scenario: Retire a service that refuses to exit
- **WHEN** 发送阻塞、服务不响应关闭且宿主先超时返回
- **THEN** 原所有者仍完成升级和回收，只有所有工作结束后才发布一次完成

#### Scenario: Cancel only an owned request
- **WHEN** 服务端请求与本端调用共用同值 ID，服务发来取消，随后本地截止先于完整响应
- **THEN** 反向取消不会结束本端调用。本端最多发送一次取消，迟到响应不覆盖不确定结果。初始化超时直接退役且没有取消通知

### Requirement: Progress belongs to one active call

每次 `tools/call` SHALL 使用 `params._meta.progressToken` 中的连接内唯一字符串，不修改实参。`notifications/progress` 仅对在途同连接同令牌有效。进度为非负且严格递增的有限数，可选总量为正且不少于当前值，二者允许小数，上限均为 2⁵³−1。合法帧中无效、未知或迟到的提示忽略，除本次请求与通知关联外不得传递或保存令牌，服务消息一律丢弃。数值反馈不延长截止时间、改变结果或推断完成。

#### Scenario: Ignore unrelated or misleading progress
- **WHEN** 另一连接使用相同令牌、当前连接发送递减值或发送完成数等于总量的提示后一直没有返回结果
- **THEN** 仅有效更新进入本地显示，等待仍按原截止结束，无成功终态、无重试且不显示服务文本
