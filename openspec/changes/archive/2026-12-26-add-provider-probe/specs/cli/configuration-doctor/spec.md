## MODIFIED Requirements

### Requirement: Report only what the offline check established

有效配置报告末尾 SHALL 静态提示可另行执行 `easycode provider probe [--config PATH]`，注明需沿用同一配置选择、会联网且可能计费。不代入实际路径，不自动执行，不将建议列为已检查项。

命令 SHALL 向 stdout 输出有界英文文本，依次说明离线范围、文件选择、四项基础字段来源及状态、已核实的 Provider 与协议、传输及缓存策略、推理及输出设置、上下文预算、自动压缩可用性与平台能力。未核实部分 MUST 明示 `not checked`。配置有效时返回 0。配置失败时保留已核实结果，stderr 给出首个安全 `invalid_configuration` 原因和修复建议并返回 1。输出写入失败或短写 SHALL 返回 1，不重发报告。

#### Scenario: Explain effective policy without claiming connectivity

- **WHEN** 用户用合法 OpenAI 配置选择 `websocket_auto`，或使用合法 Anthropic 配置
- **THEN** 分别展示 Responses 及所配置的传输策略，或 Messages 及其 HTTP/SSE 路径。明确未测试连接、鉴权、模型和服务能力，不声称实际使用了 WebSocket、命中缓存或工具可执行

#### Scenario: Separate an optional limit from a broken budget

- **WHEN** 其余配置有效，未配置窗口且未显式开启自动压缩，或窗口不足以容纳默认摘要预留
- **THEN** 返回 0，分别展示窗口未配置或摘要预留不足，不推测模型上限。显式启用自动压缩却缺少窗口时则报告配置错误并返回 1

#### Scenario: Show configured limits

- **WHEN** 用户配置合法窗口、输出预留、安全余量和显式关闭的自动压缩
- **THEN** 展示窗口、两项预留、有效输入上限、普通输出与独立摘要输出上限及关闭状态，不将未指定的普通输出上限打印为零

#### Scenario: Preserve a useful partial result

- **WHEN** 文件已通过检查，非空环境变量覆盖模型，最终 Provider 有效但基础 URL 无效
- **THEN** 显示文件已加载、模型来源为环境覆盖、Provider 及对应协议、URL 检查失败。密钥与模型仍可标来源，未校验的项目与后续策略注明 `not checked`。报告保留平台说明，stderr 指明应修复的字段，退出 1

#### Scenario: Separate a rejected file from a policy conflict

- **WHEN** 配置文件本身缺少显式自动压缩所需的窗口，或文件合法但环境覆盖后的 Provider 与推理选项冲突
- **THEN** 前者报告文件约束失败且不展示字段来源，后者保留已验证的基础项与来源并指出推理策略失败。两者均给出相应修复方向，构建支持说明仍可见

#### Scenario: Stop on a failed report write

- **WHEN** 帮助、报告或诊断写入失败或短写
- **THEN** 退出 1，不重发内容、不切换输出通道补发报告、不启动聊天

#### Scenario: Close or cancel a real pipe

- **WHEN** macOS 或 Linux 上，帮助、报告或诊断的标准管道失去读端，或在写入受阻期间收到 SIGINT 或 SIGTERM
- **THEN** 无法交付时 SHALL 退出 1，归还描述符及原阻塞标志，不用等待对端恢复，不重发或改道。未取消的正常慢写不设额外超时

#### Scenario: Suggest an explicit next step after offline success

- **WHEN** 用户以显式路径运行 `doctor` 且配置有效
- **THEN** 报告保留未验证远端的说明，并提示使用相同配置主动检查。路径原值不可见，服务端观察到零次连接，退出 0

#### Scenario: Avoid recommending a rejected configuration

- **WHEN** 所选配置无效
- **THEN** 只提示修正首个错误，不引导用户用当前无效配置发送请求
