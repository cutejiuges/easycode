## ADDED Requirements

### Requirement: Replay hands off exactly one current turn recovery decision

Session 在完整回放成功后 SHALL 对消费者交付唯一、有类型约束的主回合恢复结论。合法结论为无活动回合、普通中断、当前工具组恢复或 Stop 恢复。仅所选分支可以携带其对应的已验证证据。消费者 SHALL 只读取得该结论，修改取出的可变副本不得影响后续读取、原历史或其他消费者。回放失败时的空结果没有“已验证且无活动回合”的含义。调用方 MUST NOT 自由组合多个主计划、从历史工具或 Stop 投影重新推断当前义务，或将无效计划降级为普通中断。

完整回放和元数据回放 SHALL 对同一已加载前缀的 Session 批次、作用域、关联及主恢复结论的合法性作出一致判定。元数据结果不得包含可执行的恢复计划或历史正文。该一致性不取代在线恢复或预览专有的 Provider 原生、配置和检查点验证。预览、目录、历史切点检查与在线恢复分别遵守既有读写权限。

未完成的压缩及其相邻检查、激活检查、提示提交检查和独立 Hook 运行 MUST 按各自语法保留。无活动回合不保证所有独立工作已经结束。只有在线恢复可在完整验证及适用的尾部修复之后按依赖顺序补偿。主回合之前应结算的同步事实必须先确认持久化，未结束的独立异步运行在主回合收口后逐一结算。必需的前置提交失败或结果不确定时 MUST 停止后续补偿，不交付可用会话。再次恢复在新租约下重读实际前缀，只补尚缺失的事实。

#### Scenario: Distinguish a pending group from paired outputs

- **WHEN** 同一组调用的前缀先停在结果已齐但尚未提交原生输出处，再停在已配对且仅追加合法的工具后异步上下文或 steering 输入处
- **THEN** 前者只交付带有原序调用的工具恢复结论，后者只交付不带可重编码调用的已配对结论，并保留原组确定或不确定的归因。两个前缀都不交付普通中断或 Stop 计划

#### Scenario: Move from a completed group to a newer obligation

- **WHEN** 已配对组后提交了完整无调用异步续轮，之后分别停在下一采样之前、新工具组、或新 Stop 计划处
- **THEN** 只交付普通中断、该新工具组或该 Stop 对应的唯一结论。旧组仅保留历史作用，同一回合仍拒绝先前使用过的 Provider 调用 ID
- **THEN** 若续轮批次仅有合法可修复的残缺前缀，主结论取自其前一完整边界，不消费未提交反馈或用量

#### Scenario: Retain a delivered Stop until sampling or termination

- **WHEN** 工具输出之后出现 Stop，续轮反馈尚待交付，或交付已完成但下一采样尚未提交
- **THEN** 两者均只交付 Stop 恢复结论。前者按已保存证据处理待交付反馈，后者不重送。下一合法采样按自身结果确定主结论，回合终态清除当前回合的恢复义务

#### Scenario: Separate manual compaction from turn recovery

- **WHEN** 空闲时的手动压缩已提交检查点和对应的 compact 激活检查计划，检查尚未关闭，日志没有活动回合
- **THEN** 主结论为无活动回合，完整回放仍保留这项激活检查。在线恢复仅按其已保存事实结算，不追加回合终态，不合成新输入，不重跑检查。只读调用方不能据此执行补偿或跳过切点约束

#### Scenario: Keep independent evidence and stop on an unconfirmed write

- **WHEN** 已配对的工具组之后，新采样与 Stop 计划已同批保存，随后提交了 Stop 继续决定和纠正输入的检查前缀，恢复在关闭该检查时无法确认提交结果
- **THEN** 主结论仍为 Stop。此次不交付反馈、不写回合终态、不重复工具输出。重新加载后仅按实际缺失事实继续，未提交的用户纠正不能进入原生历史

#### Scenario: Preserve independent work through a second interruption

- **WHEN** 同一激活实例的较早回合已准入一个尚未结束的异步运行，后续回合的初始提示提交检查尚未关闭，期间没有穿插受禁止的独立记录
- **THEN** 前置检查先于该回合补偿。若回合终态已提交而独立运行尚未收尾时再次中断，重开只补该运行，主结论为无活动回合。再次重开不产生额外终态、输出或执行

#### Scenario: Return no recovery decision from a corrupt prefix

- **WHEN** 继承段边界存在未关闭义务、已配对输出被重复提交、残批中已读完整行违反现行提示提交或异步交付关联规则，或当前调用证据无法形成合法恢复计划
- **THEN** 完整与元数据语义回放都拒绝该前缀，不交付可用计划或有效目录投影，不触发修复、补偿或新执行
