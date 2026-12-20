## MODIFIED Requirements

### Requirement: Storage is private and verified on opened handles

目录和文件 SHALL 分别使用 0700/0600 私有权限，并在实际打开的每级目录/文件句柄上验证权限、类型和 containment；不得跟随 symlink、接受非普通对象或外来硬链接。保存对象 SHALL 不覆盖已有对象。读取 SHALL 在同一 FD 上验证长度与完整 digest 后才返回正文，禁止单独 Lstat 后按不可信路径 Open。缺失返回 unavailable，内容不匹配返回 corrupt；诊断、错误与 fixture MUST 不含真实输出或配置凭据。

模型和宿主每次向存储请求新窗口 SHALL 先依据当前线程已提交的引用授权。读取正文之前和交付窗口之前 MUST 分别确认当前 Session 存储路径指向原私有存储根，产物根和线程目录仍对应所持句柄，本次打开的调用目录与单链接普通文件仍对应各自父目录下的同名项。校验涵盖实际句柄及不跟随链接的目录项的类型、属主、权限和身份。不得追踪移走的目录、重试替换项、补建或修复。已交付窗口的内存渲染和冻结结果的回放不触发新读取。

已授权后，在交付前的安全点观察到取消 SHALL 保留取消语义。未取消时，若无法确认归属或必要元数据，或发生读取 I/O 错误，MUST 返回 unavailable。只有能确认归属且保存长度或完整摘要不符时才返回 corrupt。存储读取失败 MUST 返回零值窗口。读取路径直接取得的临时句柄 SHALL 各归还一次，独立关闭失败交由所属 Store 最终报告，不改变读取结论、既有授权和历史事实。

#### Scenario: Reject a swapped path
- **WHEN** 故障注入在目录遍历期间将组件替换为 symlink 或非普通文件
- **THEN** 操作拒绝或继续使用已持有的安全句柄，根外文件不被读取或修改
- **THEN** 对新增读取，即使仍持有可读句柄，无法确认当前归属时也不得交付正文

#### Scenario: Detect modified content
- **WHEN** 保存对象内容被更改但长度相同
- **THEN** 回读返回 corrupt 且不返回任意正文，原 journal 与 native history 不变

#### Scenario: Resolve authority before probing storage
- **WHEN** 产物根已不再私有，未取消的有效模型请求引用未知或其他线程的对象，或宿主请求试图读取其他线程的结果
- **THEN** 返回统一的 unauthorized，不探查对象、不暴露路径、存在性或正文。宿主合法结果本身没有已保存描述符时，沿用 unavailable，不触发文件读取

#### Scenario: Refuse a detached or nonprivate directory before reading
- **WHEN** 同一已授权对象曾正常返回指定范围，随后 Session 存储根、产物根、线程目录或调用目录不再私有，或持有的产物根或线程目录已被移走并在原名放入安全空目录
- **THEN** 模型与宿主的新读取均在读取正文前拒绝，返回 unavailable。旧对象、替换目录和既有引用保持原状。恢复原件及安全属性后，可按同一授权重新请求

#### Scenario: Withhold a verified window when ownership changes
- **WHEN** 已开始读取且原文件仍有正确长度和 digest，但交付前发现调用目录或对象已被同名项替换、权限放宽、链接数失效或上层归属丢失
- **THEN** 即使请求的是空 EOF 页或替换项内容相同，也返回 unavailable，丢弃本次候选窗口，不返回部分正文或新游标，不重新查找另一个对象

#### Scenario: Distinguish lost evidence from corrupt content
- **WHEN** 读取中已发现长度或摘要不符，随后在交付前重新确认归属和元数据
- **THEN** 未取消时，若已失去归属或取不到必要的元数据，返回 unavailable。若归属和元数据均可确认，返回 corrupt。两者都不能留有可渲染的窗口

#### Scenario: Keep valid ranges and cancellation distinct
- **WHEN** 私有目录和已授权对象保持稳定，读取命令流或搜索结果，或在交付前观察到取消
- **THEN** 正常页仍按实际消费字节推进，保留 UTF-8 边界、保存末尾、采集覆盖和预算语义。保存长度正确时，超出末尾的 offset 仍返回 invalid_range，等于末尾仍须完成完整性和归属校验。已观察到取消按原取消语义结束且不交付正文

#### Scenario: Report release separately from the read decision
- **WHEN** 读取完成，或打开后校验拒绝，归还本次临时句柄时发生独立关闭失败
- **THEN** 保留原读取结论，继续归还其余资源。最终宿主取得稳定的安全关闭错误，不重试关闭或读取，不把普通读取失败记作关闭错误

#### Scenario: Separate frozen output from a fresh read after restart
- **WHEN** 已持久化读取结果，随后移走根并创建同名空目录，当前进程和成功恢复的进程分别发起新的读取
- **THEN** 在原对象缺失且引用仍有效的条件下，两次独立新读取都返回 unavailable。历史结果和需要补齐的原生输出仍使用已冻结字节，不重读对象、不重跑工具、不改写原日志前缀
