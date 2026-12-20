# engineering/branch-governance Specification

## Purpose

定义仓库分支名称的语义化强约束和一致执行入口，使新增功能、Bug 修复及其他工程变更能够从分支名称识别意图，并在本地与 GitHub 合并门禁中得到相同判定。

## Requirements

### Requirement: Branch names use an approved semantic prefix

普通开发分支名称 MUST 匹配 `^(feat|fix|refactor|docs|test|ci|build|perf|chore|revert)/[a-z0-9]+(-[a-z0-9]+)*$`。新增用户或系统能力 MUST 使用 `feat/`；Bug、安全缺陷或契约违规修复 MUST 使用 `fix/`；其余变更必须使用与实际意图一致的已登记前缀。后缀 MUST 是小写 kebab-case，禁止下划线、空后缀、连续或首尾连字符、用户名/工具前缀和仅 ticket 编号而无语义的名称。

#### Scenario: Accept a feature branch

- **WHEN** 新功能分支名为 `feat/add-session-picker`
- **THEN** 分支检查通过并识别其语义为新增功能

#### Scenario: Accept a bug-fix branch

- **WHEN** Bug 或安全修复分支名为 `fix/session-symlink-race`
- **THEN** 分支检查通过并识别其语义为修复

#### Scenario: Reject a non-semantic branch

- **WHEN** 分支名使用 `codex/`、用户名、`feature/`、下划线、裸 ticket 编号、`main` 或其他未登记格式
- **THEN** 分支检查失败并输出不含仓库 secret 的英文修复提示

### Requirement: Local hooks and CI share one branch validator

仓库 SHALL 提供单一可测试的分支校验入口，由 pre-commit 和 GitHub Actions 复用；仓库 MUST 移除重复的 pre-push hook，不增加同职责的转发入口。校验器 SHALL 优先使用显式参数或可信 CI source-branch 变量，并在本地从 symbolic ref 获取分支名；本地 detached HEAD 或无法确定 source branch 时 MUST fail closed。分支校验不得替代 `make verify`，pre-commit 仍 SHALL 依次执行完整 `make verify` 与原生 `make smoke`，任一失败均阻止提交。安装入口 MUST 仅引用现存 hook，并保留仓库自己的 hooksPath 设置。

#### Scenario: Validate the pull request source branch in CI

- **WHEN** GitHub Actions 在 pull request merge ref 或 detached checkout 上运行
- **THEN** 校验器使用受信任的 pull request source branch 名称而不是临时 merge ref
- **THEN** 相同名称在本地脚本和 CI 中得到相同结果

#### Scenario: Reject a local detached HEAD

- **WHEN** 开发者在 detached HEAD 上尝试通过 pre-commit 门禁且未提供明确 source branch
- **THEN** 分支校验失败并提示先切换到符合规则的语义分支

#### Scenario: Preserve the full verification gate

- **WHEN** 合法命名分支执行 pre-commit
- **THEN** 分支检查通过后依次执行一次完整 `make verify` 和 `make smoke`；前一步失败不执行后一步，任一失败均阻止提交
- **THEN** 随后的 push 不通过仓库 pre-push 再次运行相同验证

#### Scenario: Keep CI enforcement after removing the push hook

- **WHEN** 提交后分支被改成不合法名称并发起 pull request
- **THEN** CI 分支检查仍拒绝该名称，即使本地 push 不再执行 hook
- **THEN** 仓库不声称已运行被移除的本地 push 检查，也不通过安装脚本清理用户自己的外部 hooks

### Requirement: Main branch requires the governance checks

主分支 SHALL 通过 GitHub ruleset 或等价保护设置禁止直接合并未通过分支命名检查和 `make verify` 的变更。仓库内文档 MUST 记录需要管理员启用的 required checks；仓库文件无法自行设置的托管平台配置不得被错误声明为已经自动生效。

#### Scenario: Block a pull request with an invalid branch name

- **WHEN** pull request source branch 不符合语义命名规则
- **THEN** required branch-governance check 失败且主分支不能合并该变更

#### Scenario: Document external ruleset activation

- **WHEN** 维护者安装或审计仓库门禁
- **THEN** 文档明确列出 required checks 和主分支保护步骤
- **THEN** 自动化测试只声称验证仓库内可执行部分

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
