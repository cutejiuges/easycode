## ADDED Requirements

### Requirement: Delegation restores two independent native histories

父子 SHALL 分别保存原生输入、助手内容、用量、调用及输出，以唯一当前角色、实际工具定义摘要和关联事实完成验证。实发定义及请求属性参与在线校验。不得为恢复新增完整请求、工具目录副本、项目指令正文、缓存收据或连接游标。独立重放核对原始参数、绑定、顺序、终答引用及冻结正文。父已有完整结果后依其自身记录恢复，普通父恢复不依赖私有文件。不得以语义历史、显示文本或子原生项重建父请求。

#### Scenario: Compare both request boundaries
- **WHEN** 对两家分别恢复含 Agent 调用的父前缀与含读取配对的子前缀
- **THEN** 显式提供相同的冻结输入、目录和有效设置时，各自下一完整逻辑请求 canonical bytes、原生项顺序和 fingerprint 与未中断路径一致。离线核对不触发请求，不继承连接增量资格

#### Scenario: Restore an already delivered result
- **WHEN** 父工具结果已保存，子日志已不可用，父原生输出尚未提交
- **THEN** 仅用父冻结预览与原调用身份补齐一次，保留原生推理、phase 和等价请求所需的原生前缀，不访问子文件

#### Scenario: Reject substituted evidence
- **WHEN** 子请求带父目录，或原生参数、工具输出、角色、采样关联及结果字节与应验证的证据不同
- **THEN** 在修复或安装前拒绝该前缀，禁止按当前运行配置重新解释旧调用

#### Scenario: Verify without current workspace instructions
- **WHEN** 父尚有需要补交的子凭据，项目文件已变化且没有原连接
- **THEN** 按已有原生历史和冻结关联核验，不重读项目文件、解析当前插件、访问服务或以新配置补造先前请求
