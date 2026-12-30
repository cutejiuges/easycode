## Why

[近期计划 F13](../../../../docs/roadmap/feature-development-plan.md#中期候选与进入条件) 要让主模型把代码调查交给独立线程。现有工具循环已经支持有序执行和离线恢复，但搜索原文仍会进入主对话，普通会话分支还要求源线程空闲并转移控制权。

## What Changes

- 普通交互和 headless 的主模型可用 Messages `Agent` 或 Responses `run_agent` 同步委派一次 Explore 或 Review。两者只读当前工作区，仅能读取、查找、搜索及分段读取自身保存的输出。Review 可以分析任务中明确给出的修改材料，无权自行执行 Git。
- 复用已选服务、模型、本回合推理选择和冻结的项目指令，子输出按独立额度收紧。父模型需要提供自足的问题、范围与预期证据，子结论不会授予权限。子线程从独立任务开始，单独持有原生历史、日志、缓存、用量和取消信号。每次委派会产生额外模型请求，受固定单次及父回合累计预算限制。
- 主线按调用折叠显示准备、读取、搜索、用量及耗时，Ctrl+O 查阅委派和结论。只交付可核对的终答，失败不借用中途的助手文字。子线程只交付一次有界结果，父模型按原调用位置继续。进程中断时先核对缺失位置所需的父子证据，再修复或补写。完整结果只交付一次，子任务不占用户会话列表或自动恢复入口。
- 委派等待本会话未结算的后台命令，保持无普通审批。父取消、子超时和关闭均能中断子连接，前台名额保留到真实清理完成。仅进程内发送可丢弃的子进度，父调用终态走原有可靠提交路径。
- 新增 `SubagentStart` 与 `SubagentStop` 两种预审后才执行的本地观察。保留现有平台与信任边界。
- **BREAKING** 调整内置工具及运行时封闭联合、Hook 事件集合、Session 调用证据与独立起点。直接更新唯一当前规格、固定样本和目录指纹。外部 JSONL v1 不新增事件。无历史格式分派或迁移。
- 保持 Plan 七项工具、探测和摘要禁用工具选择的规则。排除 F14 后台或并行协作、递归、跨服务、父历史复制、子代理写入和命令、用户自定义角色及 G29 配额扫描实现。

## Capabilities

### New Capabilities

- [`tool/foreground-subagent`](specs/tool/foreground-subagent/spec.md) 规定两家入口、只读角色、严格参数、完成信封和错误分类。
- [`runtime/foreground-subagent`](specs/runtime/foreground-subagent/spec.md) 规定子任务准入、隔离、累计预算、取消、资源归还与唯一结论。

### Modified Capabilities

- [`architecture/single-current-contract`](specs/architecture/single-current-contract/spec.md) 规定退出 P7 占位，约束依赖方向、按需绑定及真实 Hook 事件集。
- [`tool/invocation-loop`](specs/tool/invocation-loop/spec.md) 规定十一项内置目录、四项子目录、整批校验、独占位置与恢复例外。
- [`tool/result-budget`](specs/tool/result-budget/spec.md) 规定子任务预览上限、动态裁剪与原位置一次结算。
- [`context/planning`](specs/context/planning/spec.md) 规定按实发目录与固定角色指令计算估算、来源和缓存身份。
- [`provider/anthropic-messages-text`](specs/provider/anthropic-messages-text/spec.md) 规定 `Agent` 的声明与原生配对，子请求的 system 和四项工具。
- [`provider/openai-responses-text`](specs/provider/openai-responses-text/spec.md) 规定 `run_agent` 的严格 function 与配对，独立子请求和续写。
- [`provider/history-projection`](specs/provider/history-projection/spec.md) 规定按终结采样提取唯一可交付正文。
- [`provider/native-history-persistence`](specs/provider/native-history-persistence/spec.md) 规定父子各自的原生证据、离线验证与续写等价。
- [`runtime/chat-turn`](specs/runtime/chat-turn/spec.md) 规定父回合的输入、取消、进度及提交顺序。
- [`session/jsonl-store`](specs/session/jsonl-store/spec.md) 规定私有子日志起点、完成凭据及父调用的强类型关联。
- [`session/resume`](specs/session/resume/spec.md) 规定凭完整子证据补交，缺口保守结算，禁止重跑。
- [`session/catalog`](specs/session/catalog/spec.md) 规定子日志与普通发现、继续及索引重建隔离。
- [`extension/command-hooks`](specs/extension/command-hooks/spec.md) 规定两个事件的配置、角色匹配与独立预审。
- [`extension/lifecycle-hooks`](specs/extension/lifecycle-hooks/spec.md) 规定实际启动和终态的观察时机、最小输入与期限。
- [`extension/async-hooks`](specs/extension/async-hooks/spec.md) 规定允许异步观察，禁止反馈、唤醒与恢复重放。
- [`tui/hooks`](specs/tui/hooks/spec.md) 规定展示新增事件与实际披露范围。
- [`tui/tool-transcript`](specs/tui/tool-transcript/spec.md) 规定折叠进度、历史详情、定位和过期通知处理。
- [`headless/text-output`](specs/headless/text-output/spec.md) 规定执行期间保持父输出、用量与现有公开协议边界。

## Impact

[设计](design.md)以 `26db11ff` 为基线。App 装配独立执行资源，Runtime 复用现有采样、独占调度和提交路径，Subagent 只控制预算与生命周期。启动保留、子执行资源与持久结果分别有唯一责任方，使用现有单回合采样骨架。Session 沿用单写者和安全发布，Provider 各自解释原生终答。无新增外部运行依赖。默认目录变化会影响首次请求、压缩预检、缓存和既有 golden，子日志与子产物增加本地存储成本。

[任务](tasks.md)覆盖双协议、崩溃补偿、资源清理、真实终端与现有质量门。实测范围和结果见[验收记录](verification.md)。
