## ADDED Requirements

### Requirement: A transcript selection remains coherent across page sources

主线、详情、已保存输出和可见正文补读 SHALL 按同一挂载内的有效内容身份展示。缓存命中、实时投影和异步查询 MUST 遵守同样的选择、可见范围、来源和内容校验。已失效的内容不得因再打开、预取或页面替换重新出现。分页选择与阅读锚点分开保存，正文更新不应以同一个数组下标代替原有条目身份。

#### Scenario: The same item is reached by cache hit and by reading

- **WHEN** 用户先后通过缓存和重新读取浏览带有多种正文、方向或输出流的同一条目
- **THEN** 展示与所选来源、页边界和权限一致的内容，缓存命中不重复读取，切换流或折返不复用另一内容，继承条目不读取来源线程的输出

#### Scenario: A refreshed list was reached in the reverse direction

- **WHEN** 用户向较新方向翻页，选择非首项，随后刷新当前列表
- **THEN** 除明确推进的边界外保留原方向、范围与游标。新结果按条目身份恢复选择，读取未完成时旧行不能用于操作新目标，失败不得把旧结果标成已刷新

#### Scenario: A Stop Hook detail is read backwards

- **WHEN** 从非零位置反向读取 Stop Hook 详情且已没有可回退的本地偏移记录
- **THEN** 使用与正向相同的关联序号、目标和计划摘要，按反向边界获取相邻内容。任何身份不匹配的页面均不能显示或缓存

#### Scenario: A committed update supersedes the selected content

- **WHEN** 新提交、Hook 更新或 SessionStart 完成改变可读范围或详情内容，用户正在回看
- **THEN** 相关页面按新边界失效或刷新，仍有效的条目按身份保持选中，已提交内容只显示一次，其他阅读位置按既有锚点规则保留或明确降级

#### Scenario: A tool changes without changing the list cursor

- **WHEN** 详情已关闭或正在阅读其他内容，某工具状态在原游标更新，旧列表也可能仍在读取
- **THEN** 相关缓存和已过期的在途结果不能恢复旧状态。重新打开时呈现当前有效内容，无关有效正文和锚点保留。不可见时不为每个进度更新发起查询

#### Scenario: The first pre-check changes the original input display

- **WHEN** 同一调用的原输入已缓存或随命令结果预取，首次前置检查提交改变了原输入的展示形式
- **THEN** 旧输入页及迟到的旧预取不再可用，正在阅读的输入从新表示首屏展示。后续只改变检查内容时不驱逐仍有效的原输入，不混淆原始请求和最终生效参数

#### Scenario: Committed reasoning is already available

- **WHEN** 选中的实时推理转为已提交，所需页面已在缓存或必须异步读取
- **THEN** 命中时立即采用已确认页，不再用旧预览覆盖它。未命中时只在等待期间允许保留既有交接画面，结束后按真实结果展示或明确降级

### Requirement: Reading and prefetch share a single bounded page budget

主线列表、详情列表、正文、命令附加内容、已保存输出与可见补读 SHALL 共享最多四个查询页的预算。自动补读不得驱逐阅读所需的受保护页或反复替换仍可见的正文。用户明确请求的页面优先于可选预取。空间不足时 MUST 按已有规则保留阅读位置并说明缺失内容，不通过额外展示副本突破预算。

#### Scenario: The last slot is contested

- **WHEN** 主线、阅读锚点和详情已占用缓存，命令正文与可选输入或输出一起返回
- **THEN** 有效主页面和受保护页优先，附加内容放不下时明确显示折叠或不可用，缓存不超过四页

#### Scenario: Replacing a protected page fails

- **WHEN** 预算已满，显式替换或自动补读在返回前被取消、校验失败或已无可用空位
- **THEN** 未成功安装的内容不占用展示页或淘汰仍有效的阅读页，保持一致的选择或明确降级，不得另挂第五份页面。后续命中仍能区分预算不足、不可用和存储截断，不额外读取以重建提示

#### Scenario: No replaceable page is available for hydration

- **WHEN** 仍有可见长正文但当前页面都受保护或正在使用，随后用户改变阅读位置
- **THEN** 自动补读不会在原窗口重复请求或挤出受保护页，新的有效位置可在取得预算后按锚点优先补读
