## ADDED Requirements

### Requirement: Dependency checks cover both ends of a package boundary

统一验证 SHALL 对全部受管生产文件按真实导入路径和完整包段判定依赖。来源或目标移入所属子包不得改变层级限制。核心领域与进程内协议层不得直接依赖网络、文件系统、数据库、进程或终端资源入口。中间层不得反向依赖 Runtime 或宿主。Runtime MUST NOT 直接绑定具体 Provider、传输或工具执行实现，展示层不得直连业务执行和持久化。命中规则时给出稳定的规则、仓库相对文件与实际导入路径。既有更严格的包限制、Provider 策略装配与分派检查、测试专用包禁入、占位及环检查 MUST 保持有效。

#### Scenario: Reject nested reverse and concrete imports
- **WHEN** 平台专用文件从中间层子包导入宿主子包、从 Runtime 子包导入具体传输或内建执行实现，或展示层直接导入会话产物存储
- **THEN** 即使本机未编译该文件，验证仍按每条实际违规导入报告来源位置和目标，不因别名、空白导入或点导入而遗漏

#### Scenario: Distinguish core resources from pure values
- **WHEN** 领域或协议文件直接引入网络、磁盘、进程、数据库或终端资源包，另一文件仅做路径词法判断和内存编解码
- **THEN** 拒绝前者。合法的纯路径计算、内存操作和受控 JSON 类型可用，现有 JSON 与占位规则继续独立生效

#### Scenario: Recognize resource use in a mixed package
- **WHEN** 核心层对同一受管路径包分别使用别名调用文件系统遍历、解析符号链接，或仅做 Clean、IsAbs 等词法处理
- **THEN** 按真实绑定报告访问资源的操作。合法的纯运算与无关同名局部方法不报错，不得以点导入绕开受限操作

#### Scenario: Keep valid implementation dependencies
- **WHEN** 装配层选择具体 Provider，Runtime 使用抽象的领域操作，产物存储在显式打开路径使用系统调用，或某个合法包名仅与受限包共享字符串前缀
- **THEN** 不得因这些合法依赖失败，也不得将外部导入加入内部环路或宿主可达性判断

#### Scenario: Scope transport use to the owning flow
- **WHEN** Provider 共享采样、压缩或适配器使用已允许的传输入口，另有 Runtime 子包直接导入同一入口
- **THEN** 前者通过，后者报告具体违规文件和路径。Provider 共享流程仍不得直接引入具体适配器或按家族重新分派

### Requirement: Constructor checks retain platform variants and actual call identities

静态门禁 SHALL 对全仓生产构造入口及可静态解析的调用路径检查已声明的资源 I/O 与隐藏协程，按文件名与显式构建条件保留各受管构建组合下的同名声明。受管文件未被任何组合覆盖或条件无法解析时 MUST 报告覆盖缺口。诊断 MUST 可定位到构造入口与产生副作用的文件及符号。不能把导入同名的局部值认作外部包。动态接口或实际资源退出语义仍由行为验证负责。

#### Scenario: Keep alternate implementations observable
- **WHEN** 同一个构造入口经包函数或具名接收者调用的助手在一种平台实现中有外部 I/O 或启动协程，在另一种实现中仅进行内存计算
- **THEN** 无论文件装载顺序如何，报告有问题的实现及相应入口，不得用后载入的声明覆盖前者

#### Scenario: Do not join mutually exclusive declarations
- **WHEN** 构造入口只在一个平台可用，其同平台助手为纯计算，另一平台的同名助手执行 I/O，或接收者字段声明仅存在于独立类型文件
- **THEN** 仅沿能同时选中的函数和类型建立路径，不拼接跨平台调用，不遗漏仅含类型的声明文件。对真实违规给出所属构建组合和可复核的调用位置

#### Scenario: Keep a fallback file visible
- **WHEN** 生产文件排除了所有常用目标平台，但在受管回退条件下可达的构造路径启动了协程
- **THEN** 必须定位该违规，不能因本机不编译回退文件或存在其他同名实现而通过

#### Scenario: Separate creation from explicit resource operations
- **WHEN** 构造路径通过真实导入别名发起文件读取或网络连接，另一个纯内存构造使用同名局部对象，资源操作仅在显式打开或运行阶段执行
- **THEN** 拒绝构造时的真实副作用，接受可辨认的局部同名操作和生命周期明确的合法路径，同一函数内的局部遮蔽不能导致外层真实调用漏检。不宣称已证明全部动态分派
