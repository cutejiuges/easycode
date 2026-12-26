## ADDED Requirements

### Requirement: Root metadata binds the effective service

每份根日志的 `session_meta` SHALL 包含必填的 `service_id`。服务标识是有效 API 前缀的 UTF-8 字节的 SHA-256 摘要，表示为 64 个小写十六进制字符。前缀取自校验后的目标 URL，使用拼接协议端点前的转义形式，仅移除末尾的字面 `/`，保留编码斜杠和其余差异。协议端点、传输模式、配置名、凭据及其引用不参与计算。标识只供服务匹配，不证明服务器或用户身份。日志 MUST NOT 保存服务地址或配置名。

构造与读取 MUST 拒绝缺失、重复、空值、非字符串或格式非法的标识。既有开发日志缺失该字段时不得补写、推断服务或迁移。完整与元数据回放均须验证根绑定，不能由后续分支覆盖根错误。

#### Scenario: 区分字面斜杠和转义路径

- **WHEN** 两个目标仅末尾字面斜杠数、配置名或密钥不同，另一个目标将末尾斜杠编码为 `%2F`
- **THEN** 前两者的根服务标识相同，第三者不同。将 HTTP 改为 HTTPS，或改用其他主机、端口或 API 路径也产生不同标识

#### Scenario: 拒绝缺少有效绑定的根

- **WHEN** 日志含缺少 `service_id` 或使用非规范标识的根记录，后面另有完整分支标记
- **THEN** 校验失败，不从分支或当前配置补齐，不修改原文件

## MODIFIED Requirements

### Requirement: A branch journal preserves an exact committed prefix and a single owner chain

分支 journal SHALL 逐字节保留源线程从首行至分支切点的全部 committed JSONL bytes，包括每行末尾的 LF。每次创建 SHALL 在该前缀之后追加恰好一条新的 `thread_forked` 事实。继承前缀中的原始标识、序号、时间、batch、checksum 与 payload MUST 保持原样，包括此前的分支事实。分支标记不推进原生历史 ordinal、sample、usage、checkpoint 或任务序号。分支自己的后续事实使用当前线程标识并从标记的下一 seq 单调追加。

`thread_forked` SHALL 使用现有无版本 envelope，具备专属 typed constructor、strict decoder 和 validator。外层 `session_id` MUST 等于根 Session 标识，`thread_id` 为本链从未出现的有效子线程标识，`parent_thread_id` 为前一段的已提交线程标识，`timestamp` 为子线程创建的 UTC 时间，`turn_id` MUST 缺席。其完整行 MUST 声明独立单记录 batch，`batch_id=seq`、`batch_index=0`、`batch_size=1`，并遵守当前 16 MiB 行及 64 MiB batch 上限。

标记 payload SHALL 仅含五个必需字段 `source_seq`、`source_sha256`、`title`、`service_id` 和 `service_transition`。`source_seq` 为正整数，MUST 等于前一完整 batch 的最后 seq 且等于标记 seq 减一。`source_sha256` MUST 是紧邻标记之前全部原始 bytes 的 SHA-256，表示为 64 个小写十六进制字符。`title` MUST 满足 session/titles 的非空规范标题约束，未显式命名时的默认标题仍以同一字段写入。缺失必需字段、重复或未知字段、null、尾随 JSON 及错配证据 MUST 拒绝。标记 MUST NOT 保存原始配置、路径、会话内容副本、可复用的批准或权限、格式标记。

`service_id` SHALL 按根记录的相同规则标识子线程目标。完整回放和元数据回放 MUST 从根服务开始，逐段核对 `service_transition` 与前一段的有效服务。`same_service` 要求两个服务标识相同，`authorized_transfer` 表示创建分支时已明确授权换服务，要求两个标识不同。其他值或矛盾组合 MUST 拒绝。仅在整条标记验证成功后，子线程服务才成为该段的有效服务。后续改名、回合、压缩和恢复均不能改变它。标记不证明已有网络请求，也不授予再次转移历史的权限。

同一文件 SHALL 只有一条继承链。文件首 batch 仍是源根线程的唯一 `session_meta` 和 `thread_meta`。工作目录、Provider family、wire 和 model 沿用根 metadata，分支的创建时间和初始标题来自其自身标记。每个 `thread_forked` 只可从当时的已提交线程标识过渡到未见过的子线程标识。其他 records MUST 属于当前段的线程，并沿用其现有外层标识规则。验证 SHALL 按文件顺序检查整个链，只依赖当前 journal 中的事实，不读祖先 journal 或使用 Catalog 代替证明。验证整个链时对已读前缀的字节完整性检查 SHALL 随文件大小线性增长，不能随标记数反复扫描继承前缀。

#### Scenario: Retain the exact prefix through a recursive branch
- **WHEN** 根线程的分支追加完成的回合，此后从该分支继续派生
- **THEN** 新 journal 逐字节保留源分支的完整提交前缀及既有标记，仅追加一个新的合法标记，后续本地事实从其下一 seq 起写入
- **THEN** 即使祖先 journal 不可访问，当前 journal 仍可完整验证与恢复

#### Scenario: Reject a forged or misplaced fork marker
- **WHEN** 标记 checksum 正确，但父线程、Session、子线程唯一性、前缀 seq、batch 或 payload 不符，或普通行冒用其他线程身份
- **THEN** 在 repair、writer 接管和恢复副作用前拒绝，原 journal bytes 保持不变

#### Scenario: Verify the digest against exact bytes
- **WHEN** 继承记录的字节改动仍能通过单行 canonical checksum，但其原始行或 LF 与已保存的前缀摘要不符
- **THEN** 拒绝整个 journal，即使在末尾另外存在可识别的半行

#### Scenario: 逐段校验递归分支的有效服务

- **WHEN** 根线程使用服务 A，授权分支切换到 B，随后在 B 上普通派生，再独立授权返回 A
- **THEN** 完整回放和元数据回放依次得到 A、B、B、A。根记录和继承前缀保持原样，缺少祖先文件仍可验证整条链

#### Scenario: 拒绝伪造或缺失的服务转换信息

- **WHEN** 任一完整标记缺少服务字段、使用旧结构或未知转换值，或以同服务声明改变地址标识、以授权转移声明保留同一服务标识
- **THEN** 即使各行 checksum 和前缀摘要有效、后续有合法标记或待修半行，仍拒绝回放和索引该线程，禁止修复、接管或发起请求
