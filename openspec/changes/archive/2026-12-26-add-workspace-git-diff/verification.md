# 工作区 Git 差异审阅验收

2026-12-26 在 macOS arm64、Go 1.24.13、Command Line Tools Git 2.54.0 上完成。基线 `f2563f67`，分支 `feat/workspace-git-diff`。以下耗时为本次实测，未作为性能承诺。

## 行为与边界

- [工作区规格](specs/workspace/git-diff/spec.md)　普通仓库、子目录、关联工作树以及当前工程实测可打开。独立仓库验证初始与分离 HEAD、A → B → A、同名删除与重现、冲突、Gitlink 和属性限制。替换仓库后刷新拒绝沿用旧路径。实测沙箱拒绝读取兄弟文件、私有管理文件，拒绝写入和本机 TCP 连接。Git 需要访问文件系统根和工作树根目录本身，可能看到目录项名称。
- [面板规格](specs/tui/workspace-git-diff/spec.md)　CLI 原生 PTY 走通打开、双向比较、手动刷新、审批抢占和拒绝后恢复、缩放、末项、取消及退出。空闲 Ctrl+C 只关闭，活动详情中 Ctrl+C 令唯一一次请求断开，终端显示 `user_cancelled` 后仍可输入。隔离样本索引字节与终端属性前后相同。
- [输入规格](specs/tui/input-completion/spec.md)　验证精确命令与缩写、最大草稿拒绝、同名技能、历史意图、文件参数与两种 headless 分派。[本地双协议对照](../../../../internal/app/completion_e2e_test.go)验证浏览没有新增请求或 Session 字节，后续和恢复请求的规范字节、原生顺序及指纹一致。精确的请求字节与指纹比较在本地模拟服务完成，真实服务证据另列。
- F05 用同基线 `feat/context-status-line` 的在途代码在临时副本做三方合流。TUI 相关测试通过，联合 CLI 的 PTY 验证聊天显示模型与上下文、面板保留模式行、审批优先且返回聊天恢复常驻行。未合并或修改另一工作树，后续变更不在本次证据范围内。

## 交叉审查与真实服务复验

- 首轮复现并修复标准子模块指向漏报、嵌套关联工作树被逐文件展开、属性规则缺失或含混仍能读正文、错误对象内容与请求编号不符。验证松散、压缩与分离引用，SHA-1 和 SHA-256 仓库，以及单独 `-text` 的正常展示。修复极小窗口误操作、转义裁剪与窄屏提示。临时构建注入清理失败后，重开仍拒绝，CLI 恢复终端并返回 1。
- 第二轮覆盖不带 `.gitmodules` 的外置 Gitlink、特殊名称、已跟踪文件后来进入嵌套仓库及子目录规则权限和替换。独立复测确认无法核验外部指向时只显示部分结果，不能据此断言干净。工作区子目录的规则不可核验时仅限制该条目。参见[真实仓库测试](../../../../internal/tool/builtin/git_status_darwin_test.go)和[文件规则复核](../../../../internal/tool/builtin/git_detail_rules_darwin.go)。
- 最终构建使用隔离 HOME、临时仓库、合成内容和真实 macOS PTY，经系统代理以端到端 TLS 连接 DeepSeek `deepseek-flash`，Responses、Messages 各完成三轮。首轮建立随机标记，第二轮在详情打开时接收 Write 审批，默认拒绝后回到原详情，第三轮用 `--resume` 冷恢复并回答原标记。每条协议仅有一次审批决定和一次工具结果，无工具执行启动、无标记文件。未调用 OpenAI 或 Anthropic 官方托管模型。
- 新建、首轮后、冷恢复后三个空闲窗口都浏览及刷新了子目录文件。每次观察期间客户端上行 TLS 字节增量为 0，Session 与索引字节未变，预览随机标记未进入会话。活动回合的网络与提交另计。早期 Messages 验收在退出和等待空闲时各有一次超时。最终观测到 `turn_completed` 落盘后首份 `/status` 仍可显示忙碌。按快照语义关闭重开，确认 Idle 再退出，两条协议均恢复终端。未把前两次超时计为通过。

## 代表性耗时与成本

| 原生 PTY 场景 | 操作至可见结果 | CLI 当时 RSS |
|---|---:|---:|
| 5,202 个未跟踪项，End 到最后一项 | 列表 148 ms | 41.0 MiB |
| 打开超过 1 MiB 的文件 | 元数据 233 ms | 31.4 MiB |
| 15,202 个未跟踪项，状态超过 2 MiB | 部分列表 420 ms | 46.3 MiB |

刷新中按 Esc，从发起刷新到返回聊天 33 ms。该数值仅计界面返回。进程退出后 `RUSAGE_CHILDREN` 记录的最大单进程 RSS 约 46.4 MiB，未统计进程树同时驻留总量。进程收口由准入取消、阻塞流、超时与宿主关闭测试另行验证。

[真实关联与隔离](../../../../internal/tool/builtin/git_repository_darwin_test.go)约 0.67 s，过滤、诊断与限额约 0.49 s，标准子模块约 0.41 s，嵌套工作树约 0.39 s。[详情复核](../../../../internal/tool/builtin/git_detail_darwin_test.go)约 3.29 s，覆盖基线中途变化和本地对象缺失。子目录规则权限及同内容替换约 0.61 s。[面板测试](../../../../internal/tui/workspace_diff_test.go)单项均低于 0.01 s，覆盖过期回执、两阶段退出、阅读锚点和焦点。复用双协议本地对照各约 0.5 s。以上是用例总耗时，未另增测试脚本或依赖。

## 质量门

- `make branch-check`、`make verify` 通过。验证运行器 80.915 s，含格式、vet、Staticcheck、架构、普通测试及受审计的 race 清单。Go 生产与测试 106,658 / 70,815 行，比例 1.5061:1。测试脚本 4,933 / 4,933 行，净增 0。另对 Git 准入、解析、仓库、清理和详情运行定向 race 测试，最终包用时 9.606 s。
- `make smoke` 在原生 macOS 通过 61 个既有场景，35.190 s。上面的 Git PTY 走查单独执行。Linux 与 Windows amd64 交叉构建通过，未运行相应原生终端，Git 审阅仅在 Darwin 开放。
- `openspec validate add-workspace-git-diff --strict` 与 `openspec validate --all --strict` 在主规格同步前通过，后者 88/88。同步后 `openspec validate --specs` 和归档后 `openspec validate --all --strict` 均为 89/89。`git diff --check` 通过。
- 交付复核时合入含 F05a 的 `main@9a9e8309`，两份路线图保留两项功能。首轮远端 Linux Staticcheck 报告仅 Darwin 使用的属性探测校验在通用文件中未被调用。移至 [Darwin 进程入口](../../../../internal/tool/builtin/git_process_darwin.go)后，以 Linux amd64 为目标的全仓 Staticcheck 及 Linux、Windows amd64 交叉构建通过。
