## ADDED Requirements

### Requirement: Retired connections preserve their final cleanup outcome

每个已登记的连接 SHALL 在退役时将其最终关闭失败交给所属客户端。无论先结束请求、重置续写、放弃候选、结束摘要或关闭整个客户端，最终关闭者都 MUST 等到原持有者完成。单连接观察者得到本连接的确定结果，客户端的所有等待者得到该实例生命周期内相同的汇总结论。重复等待不得再次执行物理关闭，不得为历史失败无限保留连接或原始错误。

#### Scenario: Observe a failure after reset and retirement

- **WHEN** 请求失败、候选丢弃或外层取消清除了续写资格，连接在客户端关闭前已经退役，物理关闭失败
- **THEN** 相关连接不得再次用于生成。即使活动表已空，客户端最终关闭仍报告清理失败。不改变原请求失败、取消、用量或已持久化的业务结果

#### Scenario: Close an independent summary connection

- **WHEN** 摘要独立连接在生成前失败或摘要结束时发生关闭错误
- **THEN** 该连接只关闭一次，不能成为普通续写基线。不能因清理失败转为 HTTP 重发或推翻已确认的摘要结果。原有握手降级条件保持不变

#### Scenario: Race a reset with shutdown

- **WHEN** 建连或交换尚未完全退出，重置、超时或并发关闭同时发生
- **THEN** 已登记的资源保持唯一持有者和最终完成信号。晚到连接也必须结算。所有最终等待者取得相同结论，仅暴露安全错误，不包含请求正文、地址凭据或底层错误

#### Scenario: Keep the failed retirement across later healthy exchanges

- **WHEN** 一条连接已退役且关闭失败，同一客户端后续显式请求使用另一条健康连接并成功提交
- **THEN** 新连接自己的关闭结果仍为成功，前一次错误不会被重置或重复累计。最终关闭该客户端时仍报告安全失败。其他客户端不受影响，不触发额外生成
- **THEN** 在资源关闭与请求失败同时发生时，仍保留原请求的业务结论和独立的最终清理结论，不把关闭错误伪装成握手失败

#### Scenario: Distinguish a peer close from a failed cleanup

- **WHEN** 对端已经完成关闭，底层确认等待结束且仅提示连接已关闭
- **THEN** 不产生虚假的宿主清理失败，也不复用旧连接。原交换是否成功仍由合法原生终态决定
- **WHEN** 等待原持有者失败或发生独立的真实关闭故障
- **THEN** 即使连接已失效也必须保留实际清理失败，不能因为错误同时包含已关闭信息而消除其他故障
