## ADDED Requirements

### Requirement: Startup identifies the first actionable configuration failure

系统 SHALL 依次完成路径选择、同一打开句柄的类型与大小检查、严格结构解码、文件内独立约束、含密钥文件的权限检查，再用非空环境变量逐字段覆盖。独立约束包含显式输出上限、窗口与预留的合法性、显式自动压缩对窗口的要求及摘要预算。合并值 SHALL 依次检查 `provider`、`base_url`、`api_key`、`model`，再检查依赖最终 Provider 的推理、缓存、传输及预算关系。首个失败 SHALL 返回 `invalid_configuration` 与安全英文原因，基础字段错误指明应修复的字段及可用配置入口。失败 MUST NOT 包含传入值、路径、URL、密钥或底层错误原文，亦不得改变 headless 协议。

#### Scenario: Report the first missing field

- **WHEN** 在支持安全打开的平台上默认配置不存在且四项环境变量均为空，用户普通启动
- **THEN** 退出 1，先指出缺失 `provider` 及修复方式，不报告推理配置错误，不创建会话或发起请求

#### Scenario: Distinguish missing values from invalid ones

- **WHEN** 最终 Provider 非空但不受支持，或合法 Provider 的 URL 非法且密钥和模型均缺失
- **THEN** 前者提示允许的 Provider，后者先提示 `base_url` 的约束。两者均不披露实际值

#### Scenario: Reject an empty query or fragment before startup

- **WHEN** 其余字段齐全，生效的 `base_url` 以未转义的 `?` 或 `#` 结尾
- **THEN** 即使查询或片段内容为空，启动也 SHALL 在创建会话或发起请求前报告 `base_url` 错误。一次性 JSON 模式仅输出一条配置错误。路径中的 `%3F` 和 `%23` 仍是合法的路径数据

#### Scenario: Keep source checks ahead of overrides

- **WHEN** 显式文件不可读、JSON 结构非法或含密钥文件权限过宽，即使环境变量齐全
- **THEN** 报相应文件错误，不回退到默认路径，不以缺字段或策略错误覆盖文件错误

#### Scenario: Reject malformed structure before independent constraints

- **WHEN** 同一文件既有字段类型错误或未知成员，又有取值非法的 thinking、空推理选项或越界输出上限
- **THEN** 启动 SHALL 先报告结构错误，结果不受成员排列或遍历顺序影响，不执行权限之后的合并和策略解析。同一阶段内不指定多个错误的先后

#### Scenario: Keep independent file constraints ahead of merged checks

- **WHEN** 缺少 Provider 的文件只含 `{"auto_compact":true}` 或只含 `{"max_output_tokens":0}`
- **THEN** 前者先报告缺少窗口，后者先报告无效的输出配置。两者都不先报缺少 Provider，未通过文件检查时不进入合并校验

#### Scenario: Resolve the effective family and preserve JSONL framing

- **WHEN** 一次性 `--json` 合法提交 prompt，环境覆盖使基础字段齐全，但与文件的 Provider 专属策略冲突
- **THEN** 退出 1，stdout 可写时仅产生一个既有 `error` 事件，携带安全配置错误，无附加提示行或伪造的线程和回合事件
