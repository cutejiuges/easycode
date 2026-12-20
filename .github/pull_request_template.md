## Scope and target // 范围与目标

Describe the purpose, implementation, OpenSpec changes, expected paths and verification results. // 说明目的、实现、OpenSpec 变更、预期路径与验证结果。

- Intended repository and branch, actual base and head repositories, branches and SHAs // 最终目标仓库和分支，实际 base 与 head 的仓库、分支及 SHA
- For stacked PRs, include the prerequisite PR, temporary target and retargeting plan. // 串联 PR 须列明前置 PR、临时目标和切回最终目标的安排。

## Before merge // 合入前

- [ ] The source branch follows the semantic naming policy. // 源分支符合语义命名规范。
- [ ] The title, description and each list item pair equivalent English and Chinese with a spaced double slash. // 标题、描述与每个列表项均采用语义一致的英文和中文，中间用两侧带空格的双斜线分隔。
- [ ] Local pre-commit passed the branch check, `make verify` and native macOS `make smoke` in order. // 本地 pre-commit 已依次通过分支检查、`make verify` 与原生 macOS `make smoke`。
- [ ] The final diff matches the approved scope, including removals, renames and file modes. // 最终差异与批准范围一致，已核对删除、改名及文件模式。
- [ ] Link the successful `branch-governance` and `verify` jobs for this PR, workflow attempt and tested base/head pair. Recheck after any change. // 附上本 PR 对应运行尝试及受测 base/head 的 `branch-governance` 与 `verify` 成功作业链接。任一版本或目标变化后重新核对。

Record unavailable checks, risks and actual branch protection separately. Administrators must explicitly require both checks and block unverified direct updates. // 单列无法执行的检查、风险及实际分支保护。管理员须显式要求两项检查并禁止未经验证的直接更新。

## After merge // 合入后

Follow the [delivery guide](https://github.com/cutejiuges/easycode/blob/main/docs/testing.md) to verify the actual target, integrated revision, expected content and subsequent changes on the remote branch. Report pending evidence separately. // 按[交付核验说明](https://github.com/cutejiuges/easycode/blob/main/docs/testing.md)核实实际目标、集成提交、远端分支上的预期内容及后续变更，单列待核实证据。
