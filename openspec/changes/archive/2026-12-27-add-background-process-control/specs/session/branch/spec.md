## MODIFIED Requirements

### Requirement: A branch has a verifiable and self-contained lineage

分支 SHALL 使用源的 SessionID 和新 canonical ThreadID，父为命令接纳时的当前线程。读取切点前须按 runtime/input-control 冻结新后台任务、先排除未结算的受管 Shell，再取消并等待其他已准入任务清理和适用的持久化结算，确认交接许可可用。继承原生历史的最新分支的切点为此时源 writer 已确认的最后完整提交，包括最后的独立运行结算。历史分支的切点为所选回合开始前的最后完整批次。两种切点 MUST 位于完整 turn、工具调用、Stop 反馈、压缩和 SessionStart 生命周期之间，保留前缀内的 `hook_run_started` 必须已在该前缀内结算，前缀的最终归属为当前源线程。继承原生历史的分支 journal SHALL 包含截至切点的准确源 JSONL bytes，随后追加唯一用于本次派生的 `thread_forked` 记录。该记录绑定父、最后序号、前缀 SHA-256、子身份、初始标题、子线程服务及本次服务转换类型。普通 `/branch`、`/fork` 和历史 `/rewind` MUST 继承源线程在切点的有效服务并记录 `same_service`，不得借用祖先绑定或指定其他服务。普通恢复沿用现有追加和修复规则，保留被继承记录的身份、授权归属、checksum 和完整序号。原生历史分支的浏览、复制、发布和准备候选期间 SHALL 保持源 journal 及工作区字节一致，不派发 Hook。交接已接受后源实例退役的 SessionEnd 仅使用原实例的内存准入和安全诊断，不写入任何 journal 或改变目录排序。

分支及其再派生 SHALL 可在源忙或源文件不可用时独立预览和恢复。在任何修复或允许目标写入之前，系统 MUST 在目标的连续 lease 下验证整条链、当前身份、历史事实和 Provider 原生完整性。复制前缀的分支从切点后的分支标记继续编号。跨 Provider 摘要分支以独立的 `thread_summary_forked` 作为本地第 1 条记录，父线程切点序号仅用于核对来源。两类分支的新记录和改名都归所属线程。创建事实缺失、原生分支标记不能证明精确前缀或摘要起点证据不合法时，MUST 拒绝将其作为可用分支。

切点前缀 SHALL 结清每份后台命令回执，禁止把运行身份、未结算义务或读取授权转交分支。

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

### Requirement: Users can branch immediately before an eligible historical turn

历史分支 SHALL 允许用户在同一工作区和终端的健康、完全空闲源线程中浏览最近的合格回合，最多 200 个。明确确认其中一个后才创建并切换。浏览和创建均为本地操作，浏览 MUST 通过当前实例拥有的已确认提交快照读取，且不得创建分支暂存、追加事实、调度 Provider 请求、工具或 Hook。候选正文 MUST 取自已验证的原生输入投影。

候选 SHALL 是当前源线程段内已收口且具有已提交初始输入的回合。切点会留下悬空 hook_run_started 的回合不可选。宿主须明确提示未结算的检查使该切点不可用，不得自动移至其他切点。候选展示该回合的首条初始输入，切点为该回合的 `turn_started` 之前的最后完整批次。保留前缀 MUST 包含至少一条已提交输入，且在源为分支时 MUST 包含确立该源归属的 `thread_forked` 或 `thread_summary_forked` 记录。初始摘要不构成已提交输入。祖先段回合、没有已提交初始输入的回合和同轮追加输入均不得单独成为候选。所选回合的整段事实均不进入目标历史，包括本轮首条输入提交前已完成的自动压缩或 SessionStart 生命周期。

确认 SHALL 以独立请求身份绑定原浏览请求选出的当前源线程、已验证的提交快照、回合身份、初始输入身份及确切切点。确认时 MUST 复用同一浏览在源实例上取得的交接许可，验证上述绑定、当前空闲状态和整个源提交范围。同一浏览只能接纳一次确认。已确认提交范围发生合法推进、源实例已更换或选择不匹配时，MUST 拒绝本次创建并提示重新选择。系统不得回退到其他候选或最新切点。关闭或取消浏览、确认失败及宿主退出时 SHALL 结清本次许可与资源，清理获确认且源仍健康后才允许该源接收新操作。普通最新分支请求使用独立的许可。

若切点保留一份交接回执却不保留其独立结算，则该切点 MUST 不可选。须明确区分后台命令和检查未结算的原因。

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
