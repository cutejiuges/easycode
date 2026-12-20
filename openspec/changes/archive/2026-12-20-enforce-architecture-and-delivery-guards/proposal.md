## Why

[G28](../../../../docs/roadmap/architecture-governance.md) 补齐 G04 架构规则的可执行范围，并解决治理成果的交付判据缺失。[现有检查](../../../../internal/architecture/architecture_test.go)主要比较部分根包，核心层副作用导入与跨平台同名构造路径存在漏检风险；[PR #72](https://github.com/cutejiuges/easycode/pull/72) 合入旧分支后未进入主线，直到 [#73](https://github.com/cutejiuges/easycode/pull/73) 才完成补交。

## What Changes

- 复用逐文件导入和内部图，统一判定包段边界。区分 Runtime 越过抽象直达传输与 Provider 共享流程合法使用传输的情况，保留既有更严限制。
- 分开核心层禁止导入的资源包、混合包的实际副作用调用和所有生产构造入口。按可共同构建的文件集合解析调用路径，覆盖文件名后缀、显式构建条件和同名声明，提供可定位的正反例。
- 分开 PR 目标、最终检查所属运行、预合并内容和实际主线结果。同一提交用于不同 PR 时不得借用绿色记录，覆盖串联、改目标、压缩合并、后续覆盖与证据不足。
- 区分仓内可执行门禁与托管保护。核对生效的必需检查、绕过路径和单人维护约束，未经明确授权不修改远端设置。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `architecture/single-current-contract` 补充依赖树和纯内存构造的静态检查范围、诊断与正反例。
- `engineering/branch-governance` 补充交付到目标分支所需的证据和平台保护审计口径。

## Impact

- 调整 [依赖边界](../../../../internal/architecture/architecture_test.go)、[合同检查](../../../../internal/architecture/contract_boundaries_test.go)、[构造器检查](../../../../internal/architecture/current_contract_test.go)、[示例](../../../../internal/architecture/contract_examples_test.go)、[测试说明](../../../../docs/testing.md)和 [PR 模板](../../../../.github/pull_request_template.md)。与现有 Provider 流程检查单独核对分工，沿用提交钩子、全仓预算和两个验收作业。
- 不改变产品实现、运行时依赖、占位清单或托管配置。[G27](../../../../docs/roadmap/architecture-governance.md#g27g34-治理计划) 是合法边界的真实对照。G28 只核对其依赖方向和交付证据，不以源码符号、内部文件布局或某条配额用例作为通用门禁。
