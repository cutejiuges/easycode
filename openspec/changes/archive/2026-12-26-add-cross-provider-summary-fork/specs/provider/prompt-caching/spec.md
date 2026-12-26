## MODIFIED Requirements

### Requirement: Summary requests use the same cache compiler without contaminating history

普通采样、输入候选预检、手动或自动压缩及分支摘要生成 SHALL 复用同一策略与最终请求编译规则。摘要请求断点 SHALL 覆盖可复用原生上下文，但不得落在仅本次摘要使用的指导后缀；摘要生成 provenance、初始摘要、checkpoint、原生历史和 Session envelope 不得加入缓存标记、key 或连接续写字段。成功压缩只替换有效窗口，不改变工具与项目指令的稳定内容 fingerprint；失败摘要不得推进普通 sample 的缓存基线。分支摘要请求使用源线程的实际冻结设置、目录、原生窗口及缓存策略。无论是否生成成功或最终发布分支，均不推进源端普通采样或已安装摘要的成功基线。发送摘要时仍按 WebSocket 摘要规则重置瞬态续写，不能因源端没有切换窗口而复用旧连接身份。

#### Scenario: Compile a guided summary
- **WHEN** 摘要请求追加独有保留重点
- **THEN** 最终请求仅在可复用前缀上标记，无重复或过期断点，指导不进入下一普通窗口

#### Scenario: Continue after a failed summary
- **WHEN** 摘要失败而旧窗口仍合法
- **THEN** 旧原生窗口、普通缓存成功基线和工具授权事实保持，下一请求重新按旧窗口编译

#### Scenario: 生成后回到源对话
- **WHEN** 源 Responses 线程原有增量续写资格，已发出分支摘要请求后用户放弃交接
- **THEN** 摘要和下一次源普通请求均使用 full，沿用原线程的 key 策略，无 previous_response_id。源已提交窗口、稳定内容及最近两类成功基线未被生成替换

#### Scenario: 复用已验证摘要
- **WHEN** 宿主本地取出可复用的摘要，用户审阅后取消
- **THEN** 没有摘要请求或新的缓存观测，单纯读取不改变源连接续写资格

## ADDED Requirements

### Requirement: 摘要分支使用独立的目标缓存策略

目标 SHALL 仅按新 ThreadID、目标配置和自身原生窗口建立缓存与传输状态。创建、接管和恢复均不预热或采样。不得带入源连接、增量资格、路由 key、缓存标记、成功观测、计量基线或对话请求收据。来源见证和授权身份不进入模型内容或稳定前缀。目标恢复按当前配置独立编译，首次实际生成前等待用户的新输入。

#### Scenario: 在 Responses 目标上开始和恢复
- **WHEN** 从 Messages 授权创建摘要分支，分别在接管后和重启恢复后提交相同输入，目标配置与实际上下文一致
- **THEN** thread 策略仅按新线程派生稳定 key，omit 省略该字段。首个 WebSocket 请求完整发送，无 previous_response_id。两路径的完整逻辑请求字节、原生顺序和指纹一致

#### Scenario: 在 Messages 目标上开始和恢复
- **WHEN** 从 Responses 创建摘要分支，在相同目标设置和有效历史下分别即时续写与恢复续写
- **THEN** 断点只选目标请求上的合法位置，禁用、5 分钟和 1 小时策略各自的断点、TTL、原生顺序、规范字节与指纹在对应两条路径一致，已保存的初始摘要字节不变
