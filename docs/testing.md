# 测试维护与归档精简

## 本地 MCP 验收

常规 `make verify` 用受控管道、固定会话和模拟传输验证发现、逐次审批、双协议请求恢复与结果读取。定向 race 覆盖服务回收、发现失效、取消和发送前的提交门。

原生 macOS 另需允许本机创建和卸载临时磁盘映像，并备有可核验的 Node.js、npm、uv 和 Python 3。下面的专项在空缓存中使用受控制品，验证实际求解、安装、导入依赖、快照只读与卷忙重试。无需外网或模型密钥。

```sh
EASYCODE_TEST_MCP_IMAGE=1 go test -count=1 -timeout 220s \
  -run '^Test(PackagePreparation|InstalledProgramView|PrivateImage)$' \
  -v ./internal/extension/mcp ./internal/executor/stdio
```

[交互验收](usage.md#连接本地-mcp-服务)使用独立的 HOME、工作区、缓存和模拟模型端点。分别核对拒绝时零调用、批准后只发送一次、刷新撤权、重连更新快照、离线恢复不启动服务和退出后的终端属性。公开包源需另在面板中明确同意下载，分别记录制品准备和实际服务发现。Linux 只验平台限制、离线回放和终端恢复，前台命令的 Linux 专项另列。

手动复验公开 PyPI 时，可单独使用[配置示例](usage.md#添加配置)中的 `math`。在空缓存中先取消，再确认下载，核对锁内版本、入口与 PyPI 发布的 wheel 摘要。退出后保留工作区和缓存，从测试进程的 PATH 移除 uv 与 uvx，重新连接并只共享 `calculate`。分别用两种协议让模型调用一次随机整数算式，检查拒绝时没有 started，允许后工具结果、独立计算和模型回答一致。移走测试声明再恢复，确认没有新增执行。真实模型需要单独配置端点和凭据，默认测试不访问外网。

## Linux 发布与首用验收

使用干净、可信的 Linux 构建环境，准备 Go 1.24+、Git、GNU coreutils、Make、awk 和 dpkg 的开发工具，按以下步骤手动验收。日常构建、质量门和 CI 不依赖打包、签名或客户机。

1. `make linux-dist` 为 amd64、arm64 各构建一次无 cgo 的独立程序，封入同架构 Debian 包并解包逐字节复核。两个架构和清单均完成后才在 `dist` 下发布整个目录。用独立工作树模拟第二个架构构建失败，确认没有半成品占用目标，恢复构建后能够成功。再次构建同名目录应失败且已有内容不变。`app.Version` 为 `*-dev` 时只产生 `dist/candidate-版本/`，导出的开发工作树需提供已核对的 `EASYCODE_SOURCE_REVISION`。正式构建须用干净的发布提交和匹配的 `v版本` 标签。`dist/release-版本/` 内的文件仍未签名。
2. 逐项核对 `manifest` 中的版本、完整提交、系统、架构、叶文件名、十进制长度和 SHA-256。四行按 C 区域排序，两个架构各一组单文件与包。由独立签名环境核准发布者和提交，再执行 `gpg --local-user "$SIGNER" --detach-sign --output manifest.sig manifest`。发布者负责指纹的独立分发、轮换与撤销。私钥不进入工作树、构建系统、EasyCode 或验收环境。只有测试信任根时仅能演练，禁止发布。
3. 在独立快照按[使用指南](usage.md#linux-安装与更新)验签。验证错误版本、公钥、架构、缺行、重复目标、篡改和占用均停止。检查 `dpkg-deb --info`、`--contents`、`--ctrl-tarfile`、包归属、模拟与实际事务。包只包含程序和许可，不得引入依赖、脚本、服务、触发器或系统策略。对照升级、回退、卸载、重启后的其他软件、用户数据、文件权限、进程、挂载、已加载策略和保护开关。
4. 全新 Ubuntu 24.04 两架构各用独立写层测试用户版和系统包。普通账号先无配置、无项目、错误 PATH 实测，再用合成工程确认逐次审批、拒绝零启动、允许后实际结果、可继续读写、恢复不重放及终端复原。独立桌面在基线、初装、升级、重启和移除后用 GTK、Qt Flatpak 分别另存和重开新文件，确认应用的新进程读回本轮最近文件或偏好。共享保护变化或应用回归阻断交付。
5. 已具备受限条件的 26.04 与原生可用环境独立验证。两种安装使用真实 PTY 和获准的双协议模型，核实一次批准只执行一次。基础通过不能代替默认 24.04 在同机同用户初装、重启、升级后的完整 Shell 证据。分项结果见[本次验收记录](../openspec/changes/archive/2026-12-30-improve-linux-sandbox-onboarding/verification.md)。

## Linux 前台命令验收

在非特权 Linux amd64、arm64 环境分别运行[命令专项](../internal/tool/builtin/sandbox_native_linux_test.go)和[两家协议批准循环](../internal/app/exec_interactive_unix_test.go)。工作区与私有目录分离，使用独立临时工程和本地模拟服务。系统工具链目录须由系统所有，不能被普通用户改写。只在测试进程里使用合成标记。下列专项要求实际创建受限环境和运行 Shell，环境受限会导致测试失败。

```sh
make verify
go test -count=1 -race -tags linux_sandbox ./internal/executor/linuxinstall
go test -count=1 -tags linux_sandbox -run '^Test(Linux|SandboxCheckConclusions|ProcessExecutionSettlesOnlyAcquiredStreams|BackgroundExecPairAndRecover|ReadPatchExecApprovedLoopForBothProviders|ArtifactResumeKeepsNativeRequestAndReadOnlyHistory)' ./internal/tool/builtin ./internal/app
```

`make verify` 保留普通测试和选定 race 用例，专属正向验收单独运行。还需在一次性 Linux 主机内建立回环、受控非回环和工作区 Unix 套接字对照，确认宿主可连接，命令和后代实际报告拒绝且服务端无新连接。用屏障替换来源和挂载，用持锁后代验证前台或宿主退出后的清理。禁用必要隔离能力的反例只能在专用客户机中进行，核对零执行。宿主 PTY 验收需核对拒绝反馈、调整尺寸、一次同意、中断、双流分页、恢复和退出后的终端属性。Linux 的交互验收独立于 macOS `make smoke`。

[大输出恢复专项](../internal/app/artifact_resume_unix_test.go)在 Linux 上先由 `app.test` 在独立会话批准一次限时 `/bin/true`。探测不通过时专项直接失败。若提示 `sandbox_unavailable`，按[运行条件](usage.md#linux-执行条件)核对当前测试程序的隔离条件和审计记录。探测通过后，分别检查两种协议的真实命令终态、双流保存、请求内的标准输出引用和恢复等价性。日常 CLI 和离线 `doctor` 不执行这项探测。

Ubuntu 26.04 需区分日常 CLI 和测试程序。保持默认保护，核对发行版工具、规则和[安装位置](usage.md#linux-执行条件)。`go test` 的临时程序通常在授权读根外。此时可用 `go test -c -tags linux_sandbox` 分别构建 `builtin.test` 和 `app.test`，核对摘要，在一次性客户机已核准的系统读根中放置固定副本。由普通账号执行相同的 `-test.run`，不得给测试进程增加授权或把整个临时目录加入读根。带同一标签的测试失败时检查实际运行对象，不能用直接执行系统工具的结果替代。

发行版路径还应验证首次没有工具时的结果、PATH 同名程序不生效、未核准的私有副本与放行前子挂载被拒绝、用户版和包版及受信手装程序可用。通过屏障在命令已经运行后挂入和卸载空只读文件系统，核对单向可见性及宿主恢复。交接前整体移动程序所在读根，确认不下发命令。核对外层工具的执行文件，确认 CLI、内层实际程序和只读别名的设备与 inode 一致，Shell 无控制附件。在公开程序目录检查和内层交接复核中分别触发取消，核对没有放行、未误报目录冲突或启动失败，且双流只结算一次。固定内层先退、外层转交退出码的顺序，区分主动强停、监督意外失联和真实 Shell 退出 137。单独结束外层时，必须核对进程和后代消失、双流收尾、原生输出仅配对一次、以 `outcome_uncertain` 封闭且无模型续调。终端保留命令检查提示和失败退出。检查前后 AppArmor 规则、限制开关及宿主挂载变化。

2026-12-30 在 Ubuntu 26.04.1 arm64 硬件虚拟化和 amd64 整机模拟客户机上分别运行同架构内核、系统工具、CLI、双 Provider 模拟服务及上述专项。另在 Debian 13 arm64 保持原生隔离对照。详见[本次验收](../openspec/changes/archive/2026-12-30-integrate-distro-bubblewrap/verification.md)。

2026-12-27 的 F10 使用 Alpine Linux 7.3.9-0-virt 客户机，arm64 为硬件虚拟化，amd64 为 QEMU 整机模拟。两者均运行目标架构内核、CLI、专属测试和宿主 PTY，arm64 另跑全仓质量门。另在 Ubuntu 24.04.4 LTS 物理 amd64 主机上验证了默认策略拒绝和临时应用级授权后的成功路径。未验证 Windows 原生执行。

## 已批准命令转后台的验收

在 macOS 和上述 Linux 环境使用独立的 `0700` 工作区。[双协议用例](../internal/app/exec_interactive_unix_test.go) `TestBackgroundExecPairAndRecover` 用命名管道保持一次真实执行，确认模型继续时 Shell 尚未退出。自然完成与定向停止各用一套协议。检查回执、配对和本地结算之间的恢复，服务端只用本地模拟数据。额外竞态检查可运行 `go test -race -run '^Test(BackgroundExecOwnershipAndRewrite|ExecShutdownTimeoutRetainsTurnUntilExecutorCleanup)$' ./internal/runtime`。

1. 在宿主 PTY 中批准短命令与无输出的阻塞命令。核对默认 No、启动后两秒提示、非空稿左移、默认 tmux 透传和全程只启动一次。
2. 转入后台后继续对话。先读再请求修改，确认审批等到结算后才出现。用 `/ps` 在列表及详情尝试 `x`，分别验证默认保留、粘贴和缩小窗口后撤销肯定选择、重新选择并确认停止。检查长命令滚动到边界后反向按键立即生效，回到详情保留原阅读位置。
3. 放行屏障并写出末块，核对双流、超时和只读详情。用超过捕获窗口的输出验证本地预览、保存分页、恢复以及模型只得到原回执。正常退出比较终端属性，强制终止宿主的独立场景用后代文件锁核验清理。
4. 用模拟服务分别阻塞来源回合和下一回合的回复完成帧。按 Ctrl+C 中断来源回合时命令应结束，中断下一回合时应仍能放行原命令并取得真实结果。另在回合已结束、输入框为空时按 Ctrl+C 验证退出回收。首段回复可见不能作为回合结束的证据。
5. 在限制用户命名空间的 Linux 主机验收交互入口时，按相同规则校验独立 `easycode` 副本。普通用户执行，结束后卸载临时规则、删除副本并复查全局限制和原规则。

## 架构检查（2026-12-20）

`make verify` 的普通测试运行 `internal/architecture`。`loadRepositorySource` 解析 `cmd` 和 `internal` 下全部生产 Go 文件，包含其他平台及 build tag，排除 `_test.go`、`testdata`、`testsupport` 和 `testutil`。解析失败直接报错。静态诊断按规则、仓库路径及符号或导入定位。

| 检查入口 | 可自动判定的边界 | 补充验证 |
| --- | --- | --- |
| `TestDependencyDirections`、`TestProductionPackageVariables`、`TestAllConstructorsHaveExplicitLifecycle`、`TestProviderFlowDependsOnBoundStrategies` | 依赖方向与环、全局变量、构造路径的可识别副作用和 Provider 策略装配 | 真实启动、取消、关闭及资源所有权靠行为测试 |
| `TestContractBoundaries`、`TestContractBoundaryExamples` | 核心签名、本包别名和命名容器、JSON 导入及默认配置、受管字段和直接版本分派、Prepared 完成回调、五处占位和接入路径 | `TestCodecIndependentOfThirdPartyGlobals` 隔离第三方全局配置。回调执行、严格解码和持久化靠行为测试 |

`TestReadArrayDistinguishesFramingAndInputErrors` 区分字节截断和读错，同时覆盖条目间取消与同一条目分段读取时取消。已启动的底层读取由调用方管理，取消后不会再发起下一次读取。`TestCatalogSnapshotReadFailureReleasesStore` 验证取消及读取失败释放资源。`TestCatalogRebuildsUnusableSnapshot` 验证无效内容不在打开时安装或重写，后续协调从 journal 重建。可用 `go test ./internal/architecture ./internal/codec ./internal/session/catalog` 集中复核这些边界。

[依赖方向](../internal/architecture/architecture_test.go)按每份生产文件的原始导入路径判断，受限包的来源和目标均以完整路径段匹配。Runtime 依赖抽象入口，禁止具体适配器、传输、工具执行及会话存储捷径。Provider 自身可用精确的传输入口，装配、家族选择和类型断言另由 [Provider 流程](../internal/architecture/provider_flow_test.go)检查。共享流程子包沿用所属层的限制，绑定例外核对包、函数和接收者，避免同名方法绕过。核心层资源包及 `path/filepath` 的文件系统操作见 [checkImports](../internal/architecture/contract_boundaries_test.go)，纯路径运算保留。

[TestConstructorBuildBoundaries](../internal/architecture/current_contract_test.go) 用文件名和构建条件区分 darwin/arm64、linux/amd64、linux/arm64、windows/amd64 及只用于识别回退文件的 freebsd/amd64，均禁用 cgo。按组合检查 `New*`、可解析的调用与隐藏协程。静态路径包含可辨认的文件描述符操作、`unix.Openat` 等系统调用和实际被调用的局部函数别名。函数值按声明与赋值顺序解析，仅保存回调不会触发检查。诊断包括目标、构造入口、实际文件及符号。出现 `build-coverage` 或 `build-constraint` 时核对文件条件和组合是否需要更新，不跳过文件。静态组合不构成平台运行验收。动态回调、外部工厂返回值和资源退出仍靠有针对性的行为验证。

导入图取所有平台文件的并集。同名类型保留各平台定义。预留身份检查覆盖可识别的 `protocol.Event` 值和指针。版本分派要求各分支实际选用不同解码器，共享头部不会遮蔽分派，仅读取额外元数据不会触发诊断。语法检查不能证明跨包间接别名、多层包装或动态派发的行为。无法确定接收者类型的字段访问、无标记的新占位及内容修订的业务含义仍需评审。

## 产物目录读取

macOS 与 Linux 共用[配额扫描](../internal/session/artifact/quota_unix.go)。两端运行 `CGO_ENABLED=0 go test -count=1 ./internal/session/artifact`，核对短批续读、正式与准备预留、超量、活动暂存改名、取消、维护和真实进程竞争。用 [MCP 预留回归](../internal/session/artifact/text_capture_unix_test.go)区分 1 MiB 活动预留、超限一字节和释放后的实占。比较性能时分开采集扫描耗时、累计分配与 GC 后存活量，保留明确 EOF 和超量拒绝。见 [G29 验收](../openspec/changes/archive/2026-12-30-bound-artifact-quota-scan/verification.md)。

## 当前规则（2026-12-22）

测试长期保持保守克制：只覆盖关键业务链路、必要契约、已知缺陷及安全、持久化、并发和资源所有权等高风险。已有用例能检出同一风险时扩充或复用；不逐函数配测试，不因比例有余量增加 getter、透传、实现镜像或排列组合。普通交互优先由少量代表集成与原生 PTY 承接。

全仓业务 Go 行数 P 与测试 Go 行数 T 的最低比例为 **1.2:1（6:5）**。按整数 `5P >= 6T` 判断，测试行数上限是 `floor(5P/6)`，不能按显示的四位小数判断。余量用于后续功能和必要回归，不设逐包或逐 PR 配额。每次变更优先扩充已有用例，说明独立风险、净增行数和耗时。

`make verify` 先执行 `make test-ratio`，超额时不进入编译和测试发现。pre-commit 与 CI 复用该基础质量门。本地 pre-commit 依次执行分支检查、`make verify`、`make smoke`，任一步失败立即停止并阻止提交，不缓存成功或按变更文件跳过。仅保留 pre-commit，不恢复重复 pre-push。远端交付检查只保留 `branch-governance` 与 `verify`，取消 smoke job。

唯一策略源是 `scripts/test_size_policy.json`。统计包含完整工作树的受版本管理和未忽略新文件，覆盖所有平台/build tag；使用含注释和空行的物理行数。P 仅含 cmd/internal 的业务 Go，T 包含所有 `_test.go` 及 testsupport/testutil 普通 Go；第三方/生成业务源码与固定 fixture 不扩充分母。fixture 数量/字节和非空行数另列，明显未分类的测试支持/脚本报错；禁止搬迁、压行或无业务价值代码规避。

Python/Shell 测试、smoke、runner、度量及支持共用 **4,933 行**预算，按本轮实际脚本总量锁定（含提交阶段 Git hook 环境隔离修复的 3 行）；检查只读，增长须在对应 OpenSpec 中说明独立风险和净成本，不自动刷新预算。临时本地验收证据保留在忽略目录，不转移常驻断言规避预算。

2026-12-22 调整门槛时，P=100,997、T=67,265，上限 84,164 行。当时的测试余量为 16,899 行。删除业务代码也会降低上限，提交前以实际工作树为准。详见[测试规模主规格](../openspec/specs/engineering/test-execution/spec.md#requirement-repository-test-size-obeys-a-persistent-ratio-gate)和[比例调整验收记录](../openspec/changes/archive/2026-12-25-adjust-go-test-ratio/tasks.md#验收记录)。

## 2026-11-25 测试精简验收

归档时 P=88,048、T=58,485，约 1.5055:1。按当时的 3:2 门槛，上限为 `floor(2P/3)=58,698`，余量 213 行。

本轮相对合入的 main 净减 4,848 行 Go 测试，全部 helper 已计入 T。第二轮净减 2,453：app 844、Provider 214、核心 1,087、TUI 308。共享成功装配与相同错误检查，保留生命周期和故障断言；TUI 将重复的 composer 终端链路并入 `completion_terminal_test.go`，接受删除普通展开、label 重排、展示分组与冗余高度/overlay 排列，保留关键固定快照、hydration、过期结果、scope、frozen、审批/取消/关闭。

关键交互由本地 pre-commit 强制执行与手动 `make smoke` 相同的计划：17 个脚本入口、61 个代表场景，app.test/tui.test/CLI 各构建一次，业务 ACK、退出、取消和 termios 还原完成后才出回执。smoke 当前仅支持原生 macOS，其他本地平台明确失败并阻止提交，不自动跳过；普通测试中 helper 的 return 不算 PTY 执行。进程组由 runner 清理，另建 session 的进程仍由 harness/Go owner 负责。

完整验收与逐组承接见 [归档验收记录](../openspec/changes/archive/2026-11-25-reduce-test-maintenance-cost/verification.md)。首次归档按用户明确确认保留原远端 CI 待办，当时为 35/36；用户随后授权取消远端 smoke，改为每次本地提交强制验收。新 hook 已实际通过：verify 686 普通 / 68 关键 race，55.457 秒；smoke 61/61，35.666 秒；总计 91.534 秒。按用户修订后的条件，任务现为 36/36，历史远端 smoke 不宣称通过。当时远端 rulesets 与 main required checks 均为空，后续状态见 [G28](#g28-单人仓库主线保护方案)。

## PR 与主线交付核验

开发者负责仓内门禁，交付者核对目标和最终内容，获得授权的维护者管理托管配置。归档、开放 PR、通过检查、合入中间分支、已进入主线和远端强制执行分别记录。使用 [PR 模板](../.github/pull_request_template.md) 分阶段更新证据。

1. **提交与开 PR**　以 [分支校验器](../scripts/check-branch-name.sh) 判断源分支。保留 [pre-commit](../.githooks/pre-commit) 的分支检查、`make verify`、原生 macOS `make smoke` 顺序。记录最终目标仓库和分支、实际 base/head 仓库、分支与 SHA、对应 OpenSpec 变更及预期路径。默认向 `main` 提交。用 `git diff --name-status -M BASE...HEAD` 和对应内容检查范围，包含删除、改名、模式及文档。串联时写明前置 PR、暂用目标与转回最终目标的条件。
2. **两项检查**　从 `gh pr view NUMBER --json baseRefName,baseRefOid,headRefName,headRefOid,statusCheckRollup` 的详情链接追到 job 和 run。用 `gh api repos/OWNER/REPO/actions/runs/RUN_ID`、该次尝试的 jobs 和 checkout 记录核对来源应用、源分支、最终 head、[工作流](../.github/workflows/verify.yml)、事件 `pull_request`、尝试号，以及 `branch-governance` 和 `verify` 均成功。取 PR 的实际测试合并提交，核对父提交为受测 base 与 head，检查预合并树。不得仅凭当前候选反推旧运行。主线 push、手动诊断、跳过和旧目标的绿色作业不能替代。
3. **目标或版本改变**　同一 head 可对应多个 PR。run 关联列表为空或 PR 汇总混入其他来源时，以检查详情、作业来源和受测提交交叉判断。无法确认绑定时注明缺少的证据，保持待核验。前置项合入后回读实际目标。若 PR 仍打开，按授权转向最终目标。若已合到旧分支，确认缺项后通过独立补交 PR 送达，不重复实施或归档。改目标、基线推进或回写提交均要重查差异及对应新检查，不能假定编辑目标或重跑旧事件自动覆盖新基线。
4. **合入后**　回读 PR 实际目标和集成提交并刷新远端目标引用。普通合并可用 `git merge-base --is-ancestor INTEGRATION TARGET` 验证，再核对树。压缩或变基时确定实际集成范围，使用 `git diff --summary -M`、逐路径内容与 `git ls-tree` 核对实现、测试、主规格、归档、文档。允许已解释的并行差异。再检查从集成到当前目标的变化，记录后续有意修改，缺项或无法解释的覆盖保留待核验。将结果写入交付说明或下次正常文档更新。

### 最后一轮集中治理验收

[PR #75](https://github.com/cutejiuges/easycode/pull/75) 的 PR 检查与[合入后的失败](https://github.com/cutejiuges/easycode/actions/runs/50605887247/job/156150984178)分别记录。原始报告只保留在 CI 或本地忽略目录。核验 `summary.json` 的平台、源码摘要、执行参数、阶段和清单，按分片事件时间对齐测试开始、首次错误、结束及其他进程的进度。仅统计输出中的耗时不能区分工作与退出等待。详见[压缩超时记录](roadmap/pitfall-log.md#压缩回退用例的共享超时)和[G34 验收记录](../openspec/changes/archive/2026-12-20-diagnose-compaction-fallback-timeouts/verification.md#交付后核验)。

- G34 的[压缩回退用例](../internal/app/compaction_e2e_test.go)保留一个本地服务和一次恢复。`setup`、`deny`、`fallback` 各只启动一次 10 秒期限，两次压缩均从提交持续至查询 ID、会话和线程都匹配的快照证实空闲。准备结束不取消恢复会话。阶段到期用 `Shutdown` 中止投递，资源持有者另行确认关闭。检查累计耗时和各段进度，禁止刷新期限、增加重试或跳过持久化。
- 诊断按 `start → accepted → terminal → idle` 区分阻塞点，结合 `last`、`queries`、`context`、`requests/upgrades/summaries` 和 `cleanup`。未获接纳也应检查阶段结束时的取消原因。首次必须为已落盘的 Hook 拒绝，计数 1/0/0 含种子。第二次仅 426 后完整 SSE 摘要，计数 3/1/1。按 `input` 顺序检查种子用户文本、助手回复、用户指令和 Hook 重点，并核对流式参数及无前一响应引用。`compaction_summarizing` 本身不能证明握手到达。主动取消、停滞及错配对照仅用于诊断，不加入默认测试。
- G37 在[真实文件回归](../internal/session/artifact/text_capture_unix_test.go)中分别证明根移走后未进入正文读取、读后同名换件不交付候选窗口，两种失败均返回零值。在[宿主恢复回归](../internal/app/artifact_resume_unix_test.go)中复用 stderr 检查权限放宽后不交付新页。CLI 对照使用本地服务、相同引用和范围、独立调用身份，确认原日志前缀与冻结输出不变。
- 每项先用 `make test-ratio` 核对完整树的净成本。复用既有断言，记录新增风险、净行数和同机耗时。定向检查后运行统一 `make verify` 及原生 `make smoke`，最终树未变时复用结果。合并前后按[交付核验](#pr-与主线交付核验)分别留证，最终 Ubuntu 集成版本必须实际完成普通和选定 race，列明未验证项。诊断用的 profile、不同配置运行或 PR 的绿色结果不能替代主线证据。

[PR #76 及主线首轮结果](roadmap/architecture-governance.md#g37-与-g34-优先子项主线交付)已按上述流程核对。两次均用 Ubuntu amd64、Go 1.24.13，`jobs=4`、`heavy_jobs=2`、`parallel=2`、`shards=2`。App 两片仍为 57/56 个入口，目标在第二片第 3 位。主线拒绝和回退结束时计数分别为 1/0/0、3/1/1，均确认一次关联空闲。详见[分段记录](roadmap/pitfall-log.md#压缩回退用例的共享超时)。

### 托管保护另行核验

按观察时间只读核实默认分支、`repos/OWNER/REPO/branches/main/protection` 和 `repos/OWNER/REPO/rules/branches/main`。核对实际生效的 ruleset、来自 GitHub Actions 的两项必需检查、直接推送限制、审批数、可用的独立审批人、管理员及其他绕过范围。权限不足标为未知，缺失的强制条件标为未满足。仓内验证成功或接受风险均不能代替生效证据。

目标是主线只经 PR 交付，要求两项检查通过，禁止未经验证的直接更新。单人仓库不能假设作者可完成他人审批。先确认可用审批人或由仓库所有者决定是否调整审批门槛，评估维护和应急路径，私下保存可恢复的原配置。取得明确授权后仅修改获准的主体和规则，回读实际生效范围；异常时按原配置恢复并复查。不以日常绕过、试推主线或故意失败的合并作验收。

### G28 单人仓库主线保护方案

**2026-12-20 13:17 UTC 已启用并回读确认。** 所有者授权后，在没有开放的目标 PR 时一次更新 `cutejiuges/easycode` 现有的经典分支保护。规则精确匹配默认分支 `main`，只影响该分支。只有一名维护者，具备管理权限。调整前要求一次批准和 Code Owner 审查，必需检查为空，管理员可豁免。已私下保存原值及恢复参数。

| 核对项 | 当前生效条件 |
|---|---|
| 合入方式 | 必须经过 PR，人工批准数为 **0**。不要求 Code Owner 或最后推送者之外的人批准。唯一维护者可以合并自己的 PR，无需自我批准 |
| 必需检查 | 只要求 `branch-governance` 和 `verify`。两者均限定 GitHub Actions（`github-actions`，应用 ID `15368`），与 [#76 的两项实际作业](roadmap/architecture-governance.md#g37-与-g34-优先子项主线交付)一致。启用严格同步，分支必须跟上 `main` |
| 执行范围 | 管理员同样受限，无常驻绕过，禁止强推和删除。未锁定分支，保留所有者管理规则的能力。未叠加其他 ruleset |

**如何单人合并**

1. 从最新 `main` 建语义分支，按[提交和交付流程](#pr-与主线交付核验)完成自检，向 `main` 发起 PR。草稿可以跑检查，合并前要转为 Ready for review。
2. 确认同一候选在 [Verify 工作流](../.github/workflows/verify.yml) 的 `pull_request` 事件下两项都为 `success`。如果 `main` 已推进，先更新源分支，重新核对差异和新检查。检查通过、无冲突且没有其他阻塞时，作者直接使用正常合并按钮。
3. 在该 PR 记录检查期间的限制、最终版本、作业链接和无需他人审批的合并资格。合入后再核对实际主线树和 push 的 `verify`。配置启用前的 #76 仅证明检查来源和交付结果。启用后的首个验证对象为[本轮文档 PR](https://github.com/cutejiuges/easycode/pulls?q=is%3Apr+base%3Amain+head%3Adocs%2Fclose-architecture-governance)，以 PR 留证区分可合并和实际合入。

**如何复核和恢复**

- 配置后已从 REST 分支、保护及其子项和 GraphQL 匹配规则交叉核对。分支返回 `protected=true`、`enforcement_level=everyone`，保留 PR 要求且批准数为零。另查有效规则、绕过主体和附加审批来源，未发现额外要求。前后差异仅含批准数、Code Owner、两项检查、严格同步和管理员适用范围。未试推主线或制造失败合并。
- [平台语义](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches)允许部分跳过或中性结果满足检查条件，指定应用也无法唯一绑定事件和工作流。交付者仍要逐一核实成功作业，排除同名作业、主线 push、手动诊断或旧候选。本地原生 smoke 继续由 pre-commit 执行。
- 修改作业名、触发条件、来源应用或维护者构成前，先复核对应保护和正常合并路径。CI 故障先修复正确候选。若规则误配导致锁死，停止合并，由所有者比对当前生效值和备份，在授权范围内一次恢复受影响字段并回读。按[字段说明](https://docs.github.com/en/rest/branches/branch-protection#update-branch-protection)保留 PR 要求，避免误删整段规则。增加稳定独立审阅者后再评估恢复一次批准。

## 历史验收（2026-11-18）

按 2026-11-18 用户要求直接精简，不新建或变更提案。测试以关键业务、真实故障和所有权边界为单位维护；不以穷举所有值、getter、格式及重复功能矩阵为目标。

当前普通质量门执行精简后现存的全部 Go Test/Example/Fuzz seed，以及 Python 入口自检。默认 race 使用 scripts/race_policy.json 正向清单，只编译涉及的包，聚焦真实并发、stream 取消、提交、writer/lease 及关闭恢复；手动 make test-race-full 仍可执行全部现存入口。关键清单中的重复、失效名称或空平台计划会失败。

OpenSpec 归档只保留 Markdown 方案/规格/决策/简短验收及 .openspec.yaml 元数据。原始 JSON/JSONL、日志、profile、源码快照与运行清单移出版本库，今后写到临时目录、忽略的 .test-results 或 CI artifact。当前测试实际使用的固定 fixture 与 request golden 继续属于测试输入。

此次精简接受覆盖范围缩小，不声称与旧穷举集合等覆盖。产品行为未变，生产代码仅删除无消费者的辅助函数并补齐已有平台编译约束；已确认关键缺陷回归、双 Provider 原生恢复与缓存、真实子进程 lease/取消/关闭，以及文件引用交互继续验收。归档文档记载当时的验证范围；已删除的历史矩阵不再代表当前质量门。

本轮对同一分支基线 `43dd89a8ec2f1bab3a2adab7acf30771c45e1ac0` 的全部受版本管理 Go `_test.go` 文件统计，582 个文件、95,673 行精简为 325 个文件、41,331 行，净删除 54,342 行（56.80%）。统计未通过压行、搬文件或跳过入口改变口径；Python 调度器测试另保留关键执行/取消/清单回归。

删除 493 个 OpenSpec 原始产物，合计 17,998,265 bytes；另删除 229 个无现存消费者的测试 fixture，合计 117,108 bytes。保留当前真实使用的 request golden、native/current JSONL 和必要 OpenSpec YAML 元数据；已清理指向删除产物的 Markdown 链接。删除降低当前工作树大小，不改写 Git 历史或回收历史 blob。

2026-11-18 在 Darwin arm64、Go 1.24.13 上验证：

- 主体精简完成时执行 `make verify TEST_OPTIONS='--output=/tmp/easycode-prune-verify-complete'` 退出 0，合计 67.400 秒；普通阶段 34.713 秒（含静态检查），关键 race 阶段 32.553 秒。普通 449 个顶层入口、race 54 个入口完成清单均与选择集合一致；没有测试入口 skip，仅无测试文件的包报告 skip。包含 gofmt、vet、Staticcheck、架构边界、分支策略及 24 项 Python 自检，未命中测试结果缓存；该轮验后源码指纹与报告一致。
- `openspec validate --all --strict`：65 项通过，0 项失败。
- `scripts/file-mentions-smoke.py`：双 Provider、彩色/无色共 4 个真实 PTY 场景通过。
- `scripts/effort-smoke.py`：双 Provider、彩色/无色与取消共 8 个真实 PTY 场景通过。
- `scripts/completion-smoke.py`：彩色/无色共 2 个真实 PTY 场景通过，含审批拒绝、缩放及终端恢复。

默认关键清单按平台为 Darwin 54、Linux 53、Windows 45 个入口；本轮只在 Darwin 原生运行质量门与 PTY。非 Darwin builtin 进行了 Linux/Windows 编译检查，不宣称原生运行通过；手动全量 race 本轮未运行。完整本地输出置于 `/tmp/easycode-prune-*`，不重新加入版本库。

2026-11-18 PR 交付补充：重新执行 `make verify` 通过，449 个普通入口与 54 个关键 race 入口完整执行，耗时 67.307 秒。随后核查删除最后一份无消费者的 detached-command 测试夹具，并将 CI 手动 profile 的失效默认名称改为当前插件生命周期与文件恢复入口；提交及推送继续由既有 hooks 执行同一质量门。

此次端到端验证执行全部 12 个现有脚本，62 个场景均退出 0：文件引用 4、effort 8、补全 2、会话选择 4、Markdown 2、用户问答 4、推理展示 8、推理配置 8、插件 12、三种工具 Hook 6、输入改写 2、Stop 2。覆盖双 Provider、本地 CLI/真实 PTY、恢复/取消、冻结与缓存、审批及终端状态恢复；插件另完成 16 次离线续写/恢复。全部使用本地模拟服务和 fixture key，未调用真实模型服务。原始输出仅保存在 `/tmp/easycode-pr-e2e-*`，OpenSpec 严格校验另有 65 项通过。

首次 Linux CI 的 Staticcheck 暴露了删减后仅被 Darwin 测试消费的通用 helper 声明；六个辅助文件现按实际消费者限定为 Darwin 或 Darwin/Linux，未恢复冗余用例或弱化断言。修复后的 Linux app/builtin 静态检查通过，Windows app 静态检查通过；Windows builtin 剩余 36 条 U1000 已用同工具链与基线 `43dd89a` 对照确认均为既有项，本轮新增项全部消除。Windows 原生验收及完整 Windows 质量门不宣称通过，既有项涉及 unsupported workspace 及 Unix 文件操作 hook，应独立处理。

2026-11-18 Task 与 main 合并补充：保持上述测试原则和 runner；任务能力删去重复 getter/值矩阵及重复 CLI 模式，固定 Session 输入保留 4 份、TUI snapshot 保留 4 份，新增冻结文件与 Task 共同恢复的 canonical 请求回归。当前 356 个 Go 测试文件、47,217 行；最终 `make verify` 执行 514 个普通入口与 57 个关键 race 入口，81.080 秒退出 0（普通含静态检查 41.492 秒、race 39.448 秒）。Task 仅将两项提交/只读查询并发与一项 headless cleanup 加入正向 race 清单；平台选择数为 Darwin 57、Linux 56、Windows 48，只有 Darwin 原生运行通过。全量 OpenSpec strict 68 项通过；Task/文件/effort/补全共 18 个真实 PTY 场景通过，Linux amd64 全仓静态检查与测试编译通过，手动全量 race 未运行。原始输出仅在忽略的 `.test-results/task-progress-main-merge/`，简短任务结论见 `openspec/changes/archive/2026-11-18-add-task-progress/verification.md`。

2026-11-18 任务归档回归：同一源码再次通过统一质量门（514 普通 / 57 关键 race，76.043 秒），并执行全部 13 个 E2E 脚本共 66 场景、插件另 16 次离线恢复。归档核对 64 项任务与 13 份 delta，主规格无需再次改写；输出仅保存在 `.test-results/task-progress-archive/`。详见 `openspec/changes/archive/2026-11-18-add-task-progress/verification.md`。

## 命令 Hook 关键回归

聚焦来源、信任、交接和交付边界时，可单独执行以下用例。完整质量门仍使用 `make verify` 和原生 macOS 的 `make smoke`。

```sh
go test ./internal/extension/hook -run 'Test(PluginCaptureKeepsBindingsAndSourceEligibility|ConfigNormalizesModeAndEnd)'
go test ./internal/runtime -run 'Test(HookReviewSeparatesDelegationFromTrust|AsyncContinuation|AsyncBudgetRejects)'
go test ./internal/tui -run 'Test(NarrowReviewAndLateRun|PluginHookSummary|NotificationTracksActivity)'
go test ./internal/app -run 'Test(HookReloadKeepsFrozenPlugins|InChatResumePreservesCanonicalProviderContinuation)'
```

来源回归覆盖真实 FD 归属与别名、沙箱资格、非法声明隔离和重载失败保留旧快照。终端回归检查窄屏审查、异步回包定位和真实交互对提醒的抑制。双 Provider 的聊天内恢复比较规范请求和缓存指纹，验证仅存在未命中的插件声明不会改变请求。后台续轮用例覆盖 writer 准入取消、Stop 预算和过期反馈，相关实现见 `internal/runtime/async_delivery.go` 与 `internal/runtime/hook_background.go`。`scripts/smoke-hooks.py`、`scripts/stop-hook-smoke.py` 和 `scripts/plugins-smoke.py` 是现有 PTY 场景，纯单测不代表实际终端验收。
