# Test execution Specification

## Purpose

定义仓库完整测试与质量门的执行集合、资源边界、结果可观测性及性能验收口径，使本地命令、Git hooks 和 CI 在保留业务与安全覆盖的前提下，以可复现的方式完成普通测试和竞态测试。

## Requirements

### Requirement: Verification preserves the complete test contract

完整质量门 SHALL 执行全仓测试规模硬校验、分支策略测试、格式检查、vet、Staticcheck、架构边界、当前平台精简后现存的全部普通测试与正向清单中的关键 race 测试。本地手动执行、pre-commit 与 CI MUST 复用同一 `make verify` 定义；仓库 MUST 仅保留 pre-commit 作为本地完整验证 Git hook，不保留重复的 pre-push。性能验收 MUST 强制重新执行测试，不能以测试结果缓存命中、仅运行修改包、遗漏现存测试、关闭关键路径 race 或把未运行入口伪装成通过。原生交互冒烟 SHALL 在每次本地 pre-commit 的基础质量门成功后通过同一 `make smoke` 执行；任一阶段失败均阻止提交。远端 CI 不运行 smoke，继续独立执行分支检查与 `make verify`。

#### Scenario: Match the platform test inventory
- **WHEN** 完整质量门采用分片或有界并行执行测试
- **THEN** 普通阶段覆盖当前平台所有包、Test、Example 和默认 fuzz seed；race 只执行有明确并发/生命周期理由的关键入口
- **THEN** 分片集合不重叠且不遗漏，包内子测试仍由原顶层测试执行
- **THEN** 沿用既有平台限制的 skip 必须可见；未选择的 race 入口另行报告，不能伪装为通过或改变普通集合

#### Scenario: Keep hooks and CI equivalent
- **WHEN** 同一源码快照通过本地手动执行、pre-commit 或 CI 触发基础质量门
- **THEN** 检查定义相同，环境参数只调整有界资源分配，平台差异显式报告
- **THEN** pre-commit 的分支检查通过后先执行完整质量门，成功后再执行原生 smoke；任一步失败阻止提交，随后 push 不通过仓库 pre-push 再运行一遍
- **THEN** CI 独立验证实际提交，不能依赖本地成功状态跳过

#### Scenario: Overlap static checks without weakening the gate
- **WHEN** 静态检查与普通测试交错执行
- **THEN** 两者共享同一活动命令上限，且全部成功后才进入 race
- **THEN** 静态失败使完整质量门失败，并由同一 owner 停止派发和回收工作
- **THEN** 总墙钟包含重叠区间，不重复相加或扣除静态检查时间

### Requirement: Test work has bounded resources and owned cleanup

测试执行入口 SHALL 显式限制活动测试进程与包内并发，避免普通和 race 阶段因外层并行调用无界叠加。使用进程级环境变量或工作目录的测试 MUST 保持隔离。执行失败、超时或用户中断 SHALL 返回失败状态、停止派发新工作，并由唯一 owner 取消和等待已启动的工作，保留能够定位失败的输出。

#### Scenario: Isolate environment-sensitive scenarios
- **WHEN** 多个测试需要设置不同的 HOME 或其他进程级状态
- **THEN** 它们在互相隔离的进程中运行或按原语义串行执行
- **THEN** 不能为了提速在这些测试上引入不安全的同进程并行

#### Scenario: Fail a shard without losing its workers
- **WHEN** 任一分片发生断言失败、非零退出、超时或执行入口收到取消
- **THEN** 整体质量门失败，指出对应阶段和分片，保留已完成和未完成的范围
- **THEN** 已启动进程得到取消并完成回收，不留下后台测试继续占用资源

### Requirement: Race selection remains explicit and reviewable

默认 race SHALL 仅运行 scripts/race_policy.json 正向列出的关键并发、提交取消、stream、writer、lease 和关闭恢复入口。大型矩阵 SHALL 仅选保留关键行为断言的代表入口；串行值、getter、格式及穷举组合不要求进入默认 race。新增普通测试不自动进入 race；手动全量 race MUST 可用。

#### Scenario: Maintain a minimal critical race plan
- **WHEN** 维护默认 race 的关键入口清单
- **THEN** 报告列出所编译包的现存入口、关键所选集合及这些包内的未选入口；普通阶段仍枚举所有包并运行现存全集
- **THEN** 复杂矩阵的并发/生命周期代表场景沿用原 helper 和实质断言
- **THEN** 清单重复、无效名称或当前平台没有关键入口必须使质量门失败

#### Scenario: Include new and manually requested coverage
- **WHEN** 新测试尚未审核，或用户选择手动全量 race
- **THEN** 新增入口默认仅参加普通测试，涉及关键并发时显式纳入 race；手动全量模式执行全部现存入口

### Requirement: Performance reporting measures the whole workflow

完整质量门 SHALL 记录提交、平台、Go 版本、CPU/内存、并发配置、命令、退出码、竞争工作负载、完整普通与所选 race 的耗时和执行集合。计时包含编译/链接及静态检查。测试结果缓存 MUST 禁用；正常构建缓存允许复用。默认 MUST NOT 因固定的总耗时阈值中断质量门，单进程超时、业务 deadline 与取消/失败清理保持有效。

#### Scenario: Record reproducible timings without a hard performance gate
- **WHEN** 同一最终实现连续两轮运行完整质量门
- **THEN** 完整普通和所选 race 均通过，报告阶段、合计时间及覆盖变化
- **THEN** 耗时超过历史 300/360 秒目标不会单独判定失败，历史超时记录不被追认为成功

#### Scenario: Opt into a diagnostic budget
- **WHEN** 调用方显式设置正值总预算，或发生失败、中断或测试进程超时
- **THEN** 达到所选限制时保留原取消与进程回收语义，返回失败并记录未完成范围

### Requirement: Refactoring preserves assertions and data semantics

测试重构 SHALL 以关键业务断言与故障边界为单位保留覆盖。允许删除重复成功链路、普通值/构造/getter 断言、无消费者的测试装配、实现镜像及过度数据组合，并以简短组级说明记录删除依据和实际承接入口；不要求保留每个旧排列。真实子进程竞争、崩溃释放、故障注入、当前固定 fixture、双 Provider 原生恢复与 cache 等价不得被空实现或仅检查返回成功的测试取代。共享编解码性能重构 MUST 保持现有严格拒绝规则、当前固定 bytes、原生顺序、checksum 与 fingerprint。负向回归 MUST 实际到达目标故障边界，不能因无关前置错误通过。

#### Scenario: Optimize repeated decoding
- **WHEN** 对重复扫描、临时字段对象或解码装配进行性能优化
- **THEN** 非法 Unicode、重复/未知字段、大小写别名、尾随值、缺失必需字段与非法 null 的拒绝断言仍成立
- **THEN** 合法的当前 fixture 和 uninterrupted/restored 请求保持逐字节与语义等价

#### Scenario: Consolidate equivalent test setup
- **WHEN** 多个用例共享测试装配或将纯逻辑矩阵下沉到所属包
- **THEN** 当前选定的关键行为保留实质断言，并保留必要的真实 I/O 集成验证
- **THEN** 测试代码行数采用同一范围净减少统计，不能靠压行、搬文件或跳过现存入口达标；精简不声称与原穷举集合等覆盖
- **THEN** 共享机制集中验证，各适配器保留真实接线、协议差异与必要固定字节对照，不为测试暴露生产内部接口

#### Scenario: Reject a false-positive negative regression
- **WHEN** 负向测试旨在证明伪造输入在指定边界被拒绝
- **THEN** 对照输入先能通过该边界，负向变体只改变相关故障条件；允许复用已有有效对照，不要求每个负向分支再增加一份正向测试
- **THEN** 缺失身份等无关前置错误或测试自制逻辑的自我验证，不能替代对生产行为的断言

#### Scenario: Reuse record encoding without changing bytes
- **WHEN** 写入方复用已编码的 checksum envelope 生成最终 Session record
- **THEN** 保留全部输入拒绝规则、完整 record 大小检查、原字段顺序和 SHA-256 计算范围
- **THEN** 与原 Sonic 整体编码路径的差异回归、固定 golden 和当前 fixture 均证明输出及 checksum 逐字节一致

#### Scenario: Reuse Hook encoding without changing validation or identity
- **WHEN** HookToolInput、HookInputEffect 与 HookFinished 内部复用当前调用的编码字节
- **THEN** 保留全部输入校验、大小限制、错误分类、字段顺序、escaping、canonical bytes 与 digest，不新增公开绕过入口或全局缓存
- **THEN** 差异回归、坏输入、必要受限 fuzz、固定 golden 和当前 fixture 证明字节与语义等价；历史优化已验收后，持续回归可以由能检出同一关键风险的固定当前字节用例承接，不要求永久保存旧 encoder 实现镜像
- **THEN** 不修改 Sonic 或 Go race 的检测机制，不以单项 profile 提速代替完整性能验收

### Requirement: Tests are admitted only for critical behavior and independent risk

仓库 SHALL 长期采用保守克制的测试风格，只为关键业务链路、必要契约节点、已知缺陷以及高风险并发、持久化、安全或资源所有权边界维护实质回归。新增测试 MUST 说明独立检出的风险和现有覆盖缺口，优先复用或扩充现有用例；没有独立价值的 getter、字段透传、实现镜像和排列组合 MUST NOT 因新增功能、函数或比例尚有余量而引入。测试支持代码 SHALL 具有明确消费者并减少净维护成本，不为假想扩展建设框架。

#### Scenario: Reuse existing risk coverage
- **WHEN** 新功能或修复与既有用例具有相同机制和故障边界
- **THEN** 扩充必要输入或复用既有装配，新增独立整套矩阵必须具有不同的关键风险依据
- **THEN** 不以覆盖率、测试数量或每函数配测试作为验收目标

#### Scenario: Preserve a minimal real regression
- **WHEN** 已知缺陷、必要接线或高风险边界尚无有效用例
- **THEN** 增加能实际检出该问题的最小代表性回归，并记录必要耗时
- **THEN** 仍须通过全仓规模约束，不能以新增风险为由自动放宽阈值

### Requirement: Repository test size obeys a persistent ratio gate

仓库 SHALL 对被验证的完整源码快照执行业务 Go 与测试 Go 的物理行数约束 `5 × P >= 6 × T`，即业务 Go 与测试 Go 的比例至少为 1.2∶1。`make verify` MUST 持续执行这一硬校验，独立 `make test-ratio` SHALL 使用相同统计实现。T MUST 包含所有 `_test.go` 及测试专属 Go 支持代码。P MUST 排除这些代码以及固定 fixture、第三方或生成产物。统计 SHALL 包含所有平台的源码及本地未忽略的新文件，不依赖当前 build tag 或本次增量。

测试专属 Python/Shell 脚本、冒烟、runner、度量工具及支持代码 SHALL 单列总行数并受一个版本管理的总预算约束。fixture 的数量及字节另列。质量门 MUST 只读检查，不自动刷新预算，不提供降低阈值、仅告警、包级豁免或按 PR 重置基线的执行选项。脚本预算增长 MUST 在对应已批准的变更中说明必要风险和成本。搬文件、改名、压行、生成测试、扩大排除或增加无业务价值的生产代码 MUST NOT 被用作达标手段。

#### Scenario: Enforce the exact ratio boundary
- **WHEN** 检查得到 `5 × P = 6 × T`
- **THEN** 比例检查通过
- **WHEN** 检查得到 `5 × P < 6 × T`
- **THEN** 检查非零退出，报告 P、T、实际比例、允许的测试上限及超额行数，不能由显示舍入判为通过

#### Scenario: Count test support without changing the denominator
- **WHEN** 公共测试 helper 从 `_test.go` 移到测试专属普通 Go 文件
- **THEN** 这些行仍属于 T，不增加 P。同一文件快照在不同宿主平台得到相同计数
- **THEN** 未忽略的新测试文件不能因尚未加入 Git index 而被漏计

#### Scenario: Reject script growth and accounting evasion
- **WHEN** 测试脚本总量超过已验收预算
- **THEN** 质量门失败且预算文件不被修改
- **WHEN** 测试在 Go、脚本或数据文件之间迁移
- **THEN** 评审同时记录两侧变化及实际承接入口。新增可执行测试逻辑仍需纳入适当统计，不能伪装为 fixture 排除

#### Scenario: Keep the target when simplification is insufficient
- **WHEN** 精简尚未达到 6∶5，或删除业务代码后最终比例跌破门槛
- **THEN** 该快照不能作为通过质量门的完成交付
- **THEN** 不自动下调门槛或删除独立关键风险保障。需要改变既定取舍时提交明确的规范变更

### Requirement: Critical terminal interactions run in native automation

关键真实交互 SHALL 由本地 pre-commit 强制执行统一 `make smoke` 的代表性计划验证，记录实际场景完成、业务断言、退出和终端恢复。普通测试中未启用的终端 helper、平台跳过或只出现展示文本 MUST NOT 计作相应 PTY 已执行。由冒烟承接的重复交互断言 MUST 在对应自动化入口实现并在本地实际执行通过后才迁移；每次本地提交 MUST 在 `make verify` 成功后取得原生 smoke 的实际成功结果，失败或未完成时阻止提交，不缓存成功、不按变更文件跳过。远端 MUST NOT 保留 smoke job 或将其列为必要检查。冒烟不能替代 durable、lease、安全或 Provider 原生协议的确定性故障验证。

#### Scenario: Require native acceptance in every local commit
- **WHEN** 在支持的原生 macOS 环境执行本地 pre-commit
- **THEN** 分支检查与 verify 成功后执行与手动 `make smoke` 相同的关键场景和实质断言，复用构建产物，保留失败和清理结果
- **THEN** 不要求每个功能重复 Provider、色彩、尺寸和宿主的全部排列
- **THEN** verify 失败不得启动 smoke，smoke 失败必须阻止提交；远端只执行分支检查与 verify，未完成远端 required-check 配置时明确报告保护缺口

#### Scenario: Report an unsupported or incomplete run honestly
- **WHEN** 平台不支持必要终端能力，或场景未产生完成证据
- **THEN** 不能报告该原生交互验收成功，必须使 pre-commit 非零退出并明确未验证范围
- **THEN** CI workflow 与 required checks 文档的更新不能被声称为已自动启用托管平台保护

### Requirement: Provider sampling tests distinguish setup failure from a contract rejection

两家 Provider 的采样测试 SHALL 在使用成功样本前检查所选推理设置、采样输入及所需目录的装配结果。用例明确要求非默认推理设置、显式缓存策略、插件技能或摘要输入时，构造失败 MUST 在对应准备步骤终止当前用例，不得以默认配置、空目录、其他工作模式或零值继续执行。刻意使用合法默认值和验证配置或模式拒绝的用例仍 SHALL 直接到达预定入口。

#### Scenario: Reject a broken positive setup at its source

- **WHEN** 依赖有效默认采样输入的测试遇到无效推理设置，或完整工具目录无法绑定
- **THEN** 用例在使用该输入前失败，能区分设置构造、采样输入构造和目录绑定三个阶段，不将后续请求或恢复拒绝计为通过

#### Scenario: Distinguish an explicit setting from an intentional default

- **WHEN** 正向用例显式选定的推理参数、缓存策略或技能目录构造失败，下游本可接受缺省配置或空目录
- **THEN** 仍在失败步骤终止该用例，不把回退后的请求与另一份同样回退的请求作等价证明
- **THEN** 明确省略配置的对照继续使用真实默认值，显式选择的有效参数仍原样传入采样与摘要路径

#### Scenario: Keep mode-specific rejection observable

- **WHEN** 用例刻意把完整目录交给 Plan、把受限目录交给默认模式，或用 Plan 输入请求仅允许默认模式的摘要
- **THEN** 用例在相应入口观察到拒绝，合法对照仍通过，不能用准备失败代替预期拒绝。正向摘要输入创建失败时不得继续执行后续断言

### Requirement: Provider recovery checks isolate each changed fact

复用工具历史时，两家适配器 SHALL 使用各自的原生样本与有效冻结证据，保留原有直接恢复、离线预览、预览后恢复、原生顺序、规范请求字节、指纹、窗口及固定样本断言。每次故障验证 MUST 从成功对照单独改变目标事实。用例间不得共享可变会话或历史。后续压缩 SHALL 使用通过正向恢复的原始事实。

#### Scenario: Restore independent evidence before rejecting a changed output

- **WHEN** 两家适配器分别验证含 Post 反馈的有效历史，再只改写目标输出正文
- **THEN** 有效历史通过恢复和请求对照。改写后的记录能成功构造，在读取原生历史时被拒绝。压缩续轮仍能读取原有反馈
- **THEN** 缺失或重复的冻结结果证据分别在构造对应恢复记录时被拒绝，不能用无关的装配失败代替这些判定

#### Scenario: Keep original calls distinct from effective inputs

- **WHEN** Pre 改写用例分别替换原生输出、用实际执行参数冒充原始调用，或续轮用例单独改写输入关联
- **THEN** 每次变体先通过对应记录的构造，再到达原定恢复拒绝点。前一个变体的改写不得使后一个断言提前通过
- **THEN** 相同调用下的正常对照仍保留各家原有的线程、缓存与续轮验证，压缩和恢复不消费故障副本

#### Scenario: Reject failed projections before comparing restored history

- **WHEN** 有效历史在压缩或恢复对照中无法生成 transcript 或上下文窗口
- **THEN** 即使两侧都返回空结果，也必须在投影失败时终止。成功时核对 transcript 内容和下一读取位置，保留上下文窗口及缓存指纹对照

### Requirement: Manual compaction fallback checks distinguish progress from timeout

手动压缩握手回退的 App 集成验证 SHALL 在同一恢复会话依次验证拒绝与放行。准备和每次操作各使用一次独立的有界等待，操作覆盖接纳直至确认空闲。前段成功退出不得缩短后段的等待或取消仍需使用的会话。收到事件、查询或握手回退 MUST NOT 刷新期限。仍须服从测试父取消和进程上限。不得以重试、迟到成功、放宽生产超时或削弱断言消除失败。

#### Scenario: Keep a denied operation independent of a later fallback
- **WHEN** 完成种子回合及恢复，第一次手动压缩被前置检查阻止，第二次获准后在生成请求写出前收到握手不支持响应
- **THEN** 每次接纳分别关联唯一请求、压缩身份和终态。第一次得到持久化的 `hook_denied`，相对种子不增加任何模型请求。确认该操作已空闲后才发起第二次
- **THEN** 第二次仅依次发生一次 426 握手和一次完整 HTTP/SSE 摘要。摘要携带原历史、用户指令与获准的重点，不引用前一响应。两次合计两次前置检查和一次安装后检查。安装后检查失败不撤销成功终态
- **THEN** 额外、乱序、无法读取或不合要求的请求均导致失败，包括额外普通请求和收尾期间才观察到的请求

#### Scenario: Bound setup without shortening a later decision
- **WHEN** 种子回合、关闭及恢复或首次拒绝在各自期限内完成，但累计耗时已接近原共享上限
- **THEN** 后续阶段获得独立预算。分别保留各段、退出和整体耗时，能与原共享期限对照。准备失败或命令未接纳不得算作预期业务拒绝

#### Scenario: Correlate each terminal and its subsequent idle observation
- **WHEN** 等待压缩终态或终态后查询控制状态
- **THEN** 只有成功接纳的查询及对应快照能证明空闲。通道提前关闭、拒绝查询、错配或重复终态、错误关联及超时均失败。无关通知不能证明进展，等待空闲不得吞掉额外终态

#### Scenario: Explain and release a stalled operation
- **WHEN** 准备、交付后等待命令结果、等待事件或确认空闲超时，或父上下文取消
- **THEN** 停止继续提交和阻塞投递，保留唯一资源持有者的最终回收和关闭检查。即使退出较晚或清理也失败，仍能识别原始失败阶段和独立的清理结果
- **THEN** 可区分操作次序、提交与接纳、最后相关事件或尚无事件、终态与空闲、耗时及受控请求计数。不得输出正文、历史、凭据、目录、原始事件或未脱敏错误

#### Scenario: Keep a failed integration run visible
- **WHEN** 普通阶段失败，随后定向诊断、交接对照或另一次运行通过
- **THEN** 按源码、平台、参数和实际执行范围分别报告，原失败及未运行的 race 保持可见。期限干扰对照与真正停滞的反例分别记录，不凭一次成功或并发变慢认定历史根因
