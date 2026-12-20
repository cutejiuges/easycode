## ADDED Requirements

### Requirement: Delivery is verified on the intended target branch

仓库交付说明 SHALL 区分变更归档、PR 已创建、检查通过、合并到中间分支和已交付主线。声称完成主线交付前 MUST 核实目标仓库和分支、实际合并版本及变更内容，覆盖已批准范围中的实现、回归、主规格、归档与文档。允许串联 PR，但中间分支合并、预合并成功或源分支删除均不能单独证明主线已交付。 交付说明 SHALL 将受测版本、实际合入内容与平台强制状态分开判断，任何一项证据缺失均须注明影响范围。

#### Scenario: Detect a late merge into an intermediate branch
- **WHEN** 前置 PR 先合入主线，后续 PR 才合入前置开发分支
- **THEN** 后续交付保持未完成。核对主线缺失范围后按授权向最终目标补交，保留已有归档和合法提交，不重复实施或仅依据两个已合并标记更新状态

#### Scenario: Recheck the final revision
- **WHEN** PR 更换目标分支、检查后又推送内容，或待合入的基线已推进
- **THEN** 重新确认实际差异与当前集成候选。仅认可对应目标和最终版本的分支检查与完整验证成功，旧提交、其他目标、手动诊断或跳过的作业均不能替代

#### Scenario: Do not borrow a successful run from another target
- **WHEN** 同一 head 提交用于不同来源分支、目标或 PR，运行记录的关联 PR 列表缺失或不完整
- **THEN** 结合目标仓库、PR 检查详情、实际工作流、事件、运行尝试、两个作业及受测集成版本核实归属。仅有相同提交或两个同名绿色作业不能证明本 PR 已通过
- **THEN** 无法绑定当前目标与受测基线时将对应检查标为待核验，说明缺少的证据。不能据此覆盖已单独核实的主线内容，不能假定改目标自动得到新检查

#### Scenario: Verify equivalent content after history changes
- **WHEN** 交付通过普通合并、压缩或变基完成，目标分支随后仍有其他合法提交
- **THEN** 核实目标包含实际集成结果并逐项比对约定的变更内容。允许经核实的无关差异，原始提交不在祖先链时仍能用实际内容证明等价。缺项或无法解释的覆盖须保持待核实

#### Scenario: Separate planning and pre-merge claims from delivery
- **WHEN** change 已完成仓内验收或归档，但自身 PR 尚未合入，或回写文档又改变了待合并版本
- **THEN** 仅记录当时可证实的状态。新版本重新核验，合入后由交付者回读实际目标与内容，开放的 PR 不得预先要求确认完成主线交付

### Requirement: Hosting enforcement is reported separately from successful CI

交付说明 SHALL 区分仓库内运行的检查和托管平台对目标分支的实际强制条件。核对受保护分支的有效规则、两项必需检查、直接推送限制、审批及绕过范围，不得以模板、绿色 CI 或无权查询推定保护已生效。修改外部保护需要明确授权及可持续的维护路径。

#### Scenario: Observe successful but optional jobs
- **WHEN** 最终 PR 两项检查通过，但有效规则未要求相应作业、存在绕过路径或无权确认配置
- **THEN** 分别记录验证通过和平台缺口或未知状态。已知未满足的主线保护要求保持未解决，记录待办责任与复查条件，不能以仓库变更代替平台配置或将风险接受写成已经强制

#### Scenario: Protect a sole maintainer's delivery path
- **WHEN** 维护者拟启用强制检查或调整现有审批及豁免
- **THEN** 先核对可用审批人、受影响主体、原配置与恢复路径。未获授权或将阻断唯一合法交付路径时只报告方案，实际变更后须回读生效结果
