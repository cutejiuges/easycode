## MODIFIED Requirements

### Requirement: A branch has a verifiable and self-contained lineage

分支 SHALL 使用源的 SessionID 和新 canonical ThreadID，父为命令接纳时的当前线程。读取切点前须按 runtime/input-control 冻结新后台任务、先排除未结算的受管 Shell 或后台委派，再取消并等待其他已准入任务清理和适用的持久化结算，确认交接许可可用。继承原生历史的最新分支的切点为此时源 writer 已确认的最后完整提交，包括最后的独立运行结算。历史分支的切点为所选回合开始前的最后完整批次。两种切点 MUST 位于完整 turn、工具调用、Stop 反馈、压缩和 SessionStart 生命周期之间，保留前缀内的 `hook_run_started` 必须已在该前缀内结算，前缀的最终归属为当前源线程。继承原生历史的分支 journal SHALL 包含截至切点的准确源 JSONL bytes，随后追加唯一用于本次派生的 `thread_forked` 记录。该记录绑定父、最后序号、前缀 SHA-256、子身份、初始标题、子线程服务及本次服务转换类型。普通 `/branch`、`/fork` 和历史 `/rewind` MUST 继承源线程在切点的有效服务并记录 `same_service`，不得借用祖先绑定或指定其他服务。普通恢复沿用现有追加和修复规则，保留被继承记录的身份、授权归属、checksum 和完整序号。原生历史分支的浏览、复制、发布和准备候选期间 SHALL 保持源 journal 及工作区字节一致，不派发 Hook。交接已接受后源实例退役的 SessionEnd 仅使用原实例的内存准入和安全诊断，不写入任何 journal 或改变目录排序。

分支及其再派生 SHALL 可在源忙或源文件不可用时独立预览和恢复。在任何修复或允许目标写入之前，系统 MUST 在目标的连续 lease 下验证整条链、当前身份、历史事实和 Provider 原生完整性。复制前缀的分支从切点后的分支标记继续编号。跨 Provider 摘要分支以独立的 `thread_summary_forked` 作为本地第 1 条记录，父线程切点序号仅用于核对来源。两类分支的新记录和改名都归所属线程。创建事实缺失、原生分支标记不能证明精确前缀或摘要起点证据不合法时，MUST 拒绝将其作为可用分支。

切点前缀 SHALL 结清每份后台命令及委派回执，禁止把运行身份、未结算义务或读取授权转交分支。

#### Scenario: Keep the exact prefix when a source later diverges

- **WHEN** 从 A 复制原生历史创建 B，在 A 和 B 分别继续，再从 B 复制原生历史创建 C
- **THEN** B 以 A 的切点为界，C 继承 B 的已提交切点和正确的 A→B→C 血缘，各条分支保留独立的标题、续写和活动时间

#### Scenario: Restore without opening the ancestor journal

- **WHEN** 分支创建成功后，父 journal 的 lease 由其他真实进程持有，或父路径已不可用
- **THEN** 仅依据分支 journal 验证、预览或恢复。复制原生历史的分支保持继承内容一致，摘要分支按自身已验证的原生起点继续。两者均可追加自己的记录

#### Scenario: 在已换服务的分支上回到历史切点

- **WHEN** 从服务 A 授权分支到 B，用户在 B 的首个合格本地回合前创建历史分支
- **THEN** 切点保留 B 的创建标记，新分支仍绑定 B。祖先 A 上的回合不可选，原有授权不能再次用于换服务

#### Scenario: Reject an unresolved prefix on replay
- **WHEN** 分支前缀含交接回执但不含其独立结算，即使父线程后来已有结论
- **THEN** 在目标恢复、写入及修复前拒绝，不向父线程查询并补齐结论

### Requirement: Inherited native history preserves continuation with fresh execution authority

复制源前缀的分支 SHALL 继承截至切点已提交的 Provider-native 历史、真实工具 call/output 配对、冻结用户输入和 Hook 反馈、有效 checkpoint、任务状态及可见历史预览。输入、历史事实、原生 item 与依赖证据使用原有字节和次序。继承事实供回放、显示和语境使用，包括此前已交付的 SessionStart、同步工具与输入反馈、async_hook_context 及 subagent_result_context。继承的运行与原生交付凭据按祖先线程逐段验证。异步检查仍核对历史 `activation_id`。委派报告须在原线程段内按已结算的来源查验，允许来源和交付之间发生显式恢复。新分支使用新 `activation_id`，不得消费祖先未交付的结果。祖先已结算但未进入原生历史的委派仅供原调用回看，其交付资格只留在原线程，禁止带入新分支的待交付位置或跨协议摘要。未交付的内存正文、排队任务、信任、审批委托和运行控制权不得继承。普通分支与历史分支沿用当前已激活配置，获准携带原生历史的跨服务分支使用本次获授权的冻结目标配置。分支以该配置、交接时最近一次成功加载的完整 Hook 快照和 Default 模式建立新控制实例，新样本的用量、进程内缓存诊断、临时审批、信任、文件读取资格、待审方案、effort 覆盖和输入队列从新实例开始。

复制前缀中的历史 artifact descriptor MUST 按原归属验证。分支当前的工具与宿主读取权限，以及 artifact 清理，MUST 只由当前段中属于该分支的 durable 引用建立。历史工具详情 SHALL 展示冻结预览、保存时的状态及完整的生成线程 ID。继承工具项的详情不显示本线程的原文分页入口，也不预取原文。宿主直接收到祖先条目的原文请求时仍须按条目归属拒绝。原文可从实际生成它的线程依照现有策略查看。分支不改变冻结模型 output 及预算结果，也不补偿、重跑或重新计费已收口的历史操作。

分支直接接管和显式恢复均沿用 SessionStart 的 `resume` 来源，首次符合条件的真实对话回合才可派发。给定相同的分支已提交历史、下一输入、上下文来源、捕获设置及该次 SessionStart 的确认结果和最终上下文字节，立即续写与重启后续写的请求 canonical bytes、原生顺序、footprint 和 fingerprint MUST 等价。两种 Provider 的首次普通分支采样 SHALL 使用届时完整的有效原生窗口及本次输入。复制前缀的切点前已有压缩时使用该切点上的有效 checkpoint 和其后保留的原生项，压缩前的归档正文只用于本地历史验证与展示。切点之后的 checkpoint、任务更新、Hook 事实、改名和原生项不属于新分支。历史分支的默认标题基于切点上的有效源标题，沿用最新分支的标题校验和兜底规则。OpenAI 首个分支 WebSocket 请求不使用源的 `previous_response_id`，按当前策略派生分支的 thread cache key。Anthropic SHALL 按目标已选配置的断点和 TTL 策略编译，既有原生历史不变。源 Provider 的关闭不得关闭分支后续请求所用的资源。分支元数据仅服务持久化和宿主，稳定内容仍以现有来源和原生事实计算。

复制原生历史的目标预算小于源预算时，创建与恢复 MUST NOT 截短历史或提前触发压缩。用户发起输入后遵循 `context/auto-compaction`。若先摘要，只向目标发送旧已提交窗口及适用任务，不混入待交付输入。按实际压缩结果执行普通预检，超限返还未保存输入。保留协议原有的同目标升级回退条件，不因目标拒绝历史而删除原生项、改投源服务或另行重试。

#### Scenario: 目标首轮先触发自动压缩

- **WHEN** A 的历史在 B 的较小窗口下触发自动压缩，满足摘要预算，用户首次提交新输入
- **THEN** 创建期间没有请求。第一份摘要仅向 B 发送已授权窗口和适用任务，不含新输入。成功后从新窗口重新准备原输入。若失败已持久收口且会话健康，则用旧窗口重新预检，仍超限时返还未提交输入，不再次摘要或回发 A

#### Scenario: Continue the same native history before and after restart

- **WHEN** 含原生推理、已配对工具调用和有效压缩 checkpoint 的分支，在相同设置和可选 SessionStart 上下文下即时续写或重启后续写
- **THEN** 两种 Provider 的分支请求分别满足等价要求。压缩前的原始事实可在本地历史读取，发送窗口由近期 checkpoint、checkpoint 后截至切点仍有效的原生项和新输入组成。OpenAI 首次完整请求使用本分支的路由身份和新连接续写状态

#### Scenario: Use historical evidence without granting mutation or artifact access

- **WHEN** 源有本地临时批准、成功的 workspace Read、历史 Plan offer 和已保存 artifact，用户在复制原生历史的分支尝试 Write 或读取源 artifact
- **THEN** 分支按当前 Write 读取证据与审批规则判定，源 artifact ID 不获分支访问权限，历史冻结预览可读，历史方案仍可在 transcript 阅读

#### Scenario: Apply independent task progress and compaction

- **WHEN** 源已有任务清单和 checkpoint，复制原生历史的分支更新任务、执行压缩并重启
- **THEN** 分支以继承的有效窗口和任务更新开始，后续 checkpoint 绑定真实分支证据，回放顺序一致，源在其原有切点继续拥有自己的状态

#### Scenario: Restore the effective history at an older cut

- **WHEN** 源线程在所选回合前已完成压缩，所选回合在初始输入提交前又安装了自动压缩 checkpoint 并保存相应的 SessionStart 事实，之后更新任务和标题
- **THEN** 历史分支的标题、任务和有效窗口按切点计算，保留切点前有效 checkpoint 和后续保留的原生项。所选回合的自动压缩、SessionStart 及其他后缀内容只留在源线程。两种 Provider 在相同条件下满足即时与重启续写等价，分支从独立的审批、信任与读取资格开始

### Requirement: Users can branch immediately before an eligible historical turn

历史分支 SHALL 允许用户在同一工作区和终端的健康、完全空闲源线程中浏览最近的合格回合，最多 200 个。明确确认其中一个后才创建并切换。浏览和创建均为本地操作，浏览 MUST 通过当前实例拥有的已确认提交快照读取，且不得创建分支暂存、追加事实、调度 Provider 请求、工具或 Hook。候选正文 MUST 取自已验证的原生输入投影。

候选 SHALL 是当前源线程段内已收口且具有已提交初始输入的回合。切点会留下悬空 hook_run_started 的回合不可选。宿主须明确提示未结算的检查使该切点不可用，不得自动移至其他切点。候选展示该回合的首条初始输入，切点为该回合的 `turn_started` 之前的最后完整批次。保留前缀 MUST 包含至少一条已提交输入，且在源为分支时 MUST 包含确立该源归属的 `thread_forked` 或 `thread_summary_forked` 记录。初始摘要不构成已提交输入。祖先段回合、没有已提交初始输入的回合和同轮追加输入均不得单独成为候选。所选回合的整段事实均不进入目标历史，包括本轮首条输入提交前已完成的自动压缩或 SessionStart 生命周期。

确认 SHALL 以独立请求身份绑定原浏览请求选出的当前源线程、已验证的提交快照、回合身份、初始输入身份及确切切点。确认时 MUST 复用同一浏览在源实例上取得的交接许可，验证上述绑定、当前空闲状态和整个源提交范围。同一浏览只能接纳一次确认。已确认提交范围发生合法推进、源实例已更换或选择不匹配时，MUST 拒绝本次创建并提示重新选择。系统不得回退到其他候选或最新切点。关闭或取消浏览、确认失败及宿主退出时 SHALL 结清本次许可与资源，清理获确认且源仍健康后才允许该源接收新操作。普通最新分支请求使用独立的许可。

若切点保留一份交接回执却不保留其独立结算，则该切点 MUST 不可选。须明确区分后台命令、委派和检查未结算的原因。

#### Scenario: Fork before a selected closed turn

- **WHEN** 用户选择并确认一个合格历史回合，且源提交快照仍有效，该回合包含初始输入和同轮追加输入
- **THEN** 新分支仅包含此前完整批次的原始字节和既有格式的 `thread_forked`，绑定源和所选切点。创建期间源 journal 及工作区字节保持一致，未向 Provider、工具或 Hook 发起调用。切换被接受后的源退役观察不新增事实

#### Scenario: Reject a historical cut through a late check
- **WHEN** 源回合 A 启动的异步检查在 B 的 `turn_started` 之后才结算，浏览时源已完全空闲
- **THEN** B 前的切点不可选并明确提示。不得移至结束记录之后、截断检查或复制待运行任务。最新切点仍按全部已结算的物理尾部确定

#### Scenario: Offer only cuts owned by the current thread segment

- **WHEN** 根线程包含首轮和后续回合，或当前线程从祖先派生并已有首个本地完整回合
- **THEN** 根首轮和继承的祖先回合不可选。在分支本地首轮前的保留前缀已含其分支标记及继承的已提交输入时，该回合可选

#### Scenario: Distinguish a stale selection from source corruption

- **WHEN** 用户确认后发现源已有新的合法提交，或发现选中切点之后、已确认提交范围内的源事实损坏
- **THEN** 两种情况均未发布目标。前者提示重新选择且健康源仍可续写，后者报告源损坏并停止源写入，不通过丢弃损坏后缀创建新分支

#### Scenario: Cancel one browse without affecting a subsequent branch

- **WHEN** 用户在历史浏览读取期间取消，源仍健康，之后请求从最新提交切点建立分支
- **THEN** 原浏览的许可已经释放，迟到的列表或确认结果不能启动创建。最新分支可走自己的空闲准入

#### Scenario: 从摘要分支回溯到第二轮之前

- **WHEN** 摘要分支先后提交了两个本地回合，用户浏览并选中第二轮
- **THEN** 第一轮之前没有真实输入，不提供该切点。第二轮前的分支完整保留摘要起点和第一轮记录，再追加本次 `thread_forked`。没有跨协议祖先回合可选

#### Scenario: Exclude only cuts that strand a running command
- **WHEN** 回合 A 中已交接命令，回合 B 开始后才结算，随后开始回合 C
- **THEN** B 前切点因命令未结算不可选，不能静默改选。其他条件满足时 C 前切点可选并保留完整原事实

#### Scenario: Cut between a receipt and its independent settlement
- **WHEN** 来源线程 A 回合交接，B 回合期间独立结算，C 回合才将结论送入历史
- **THEN** B 前的切点因委派未结算而不可选。满足其他条件时，C 前切点可保留结算用于回看但不得投递。包含已提交结果上下文的后续切点按原生顺序保留且不再送一次

#### Scenario: Branch twice from a settled but undelivered investigation
- **WHEN** 原线程结算后创建原生分支，再由分支派生另一个线程，原线程随后恢复并交付结论
- **THEN** 两级分支均只回看各自前缀中的冻结结论，不能取得控制、待交付资格或收到补弹通知。分支可独立交接自己的调查。原线程仅消费一次，分支的后续行为不改变原义务
