## MODIFIED Requirements

### Requirement: Complete assistant text has structured Markdown presentation

TUI SHALL 对完整助手正文展示标题、段落、强调、删除线、引用、有序和无序列表、任务列表、行内代码、围栏和缩进代码块、链接及表格。代码 SHALL 保留可见内容、缩进和空行，超宽内容按显示列换行。有色模式 SHALL 为 Go、JSON、Python、JavaScript/TypeScript、Shell、C、C++ 提供基础语法高亮。未知语言保持纯文本，已支持语言高亮失败或超预算时保留正文并显示原因。无色模式不得丢失内容。用户正文、工具输入/结果和审批 diff MUST 保持各自原文展示，不因包含 Markdown 标记改变语义。HTML、图片、数学和 Mermaid SHALL 保留可读文字或代码表示，不执行或加载外部内容。

标题 SHALL 按真实级别以短层级标记、字重和强调属性区分，无色时仍能辨认级别。正文、引用、行内代码、链接、代码块及其父级样式须在换行和嵌套后保持正确层级，行末关闭受控样式，不污染下一条消息、编辑器或状态区。样式与装饰不得改变字素边界、文字内容或原文锚点。

#### Scenario: Read a coding answer
- **WHEN** 助手回复同时包含标题、任务列表和带语言标签的代码块
- **THEN** 用户能辨认标题、任务状态和代码结构，代码内容不被删除或执行
- **THEN** 同样文本出现在工具结果或用户输入中时保持原文展示

#### Scenario: Preserve unsupported rich content visibly
- **WHEN** 助手正文包含 HTML、图片引用或 Mermaid 围栏
- **THEN** 显示可读原文、替代文本和目标或代码块，不下载图片、不执行 HTML、不启动外部程序

#### Scenario: Read heading levels and code in either terminal mode
- **WHEN** 答复含一级、二级和更深标题、强调、引用、链接、行内代码和多行 C++，随后有另一条消息
- **THEN** 有色时能区分标题层级和词法类别，无色仍能辨认标题、缩进与代码边界，两种模式正文折行和来源一致
- **THEN** 无串色或额外终端指令，切换安全原文后仍可定位原始标题或代码

### Requirement: Code highlighting uses isolated and bounded lexical scanning

高亮 SHALL 使用实例持有的有限语言词法扫描器，覆盖 Go、JSON、Python、JavaScript、TypeScript、Shell、C、C++ 的基础词法分类，包括关键字、标识符、数字、字符串、注释及运算符/标点。JSON 额外区分属性名，Shell 额外区分变量。支持合法字符串前缀、跨行字符串/注释、模板与 Shell 展开及 here-document 的有界状态处理。基础词法着色不承诺类型推断或完整语法分析。未知语言 SHALL 保留安全纯文本，未闭合 Markdown 围栏 SHALL 在闭合或消息收口后才高亮。支持语言的典型合法样例 MUST 实际产生正确类别和样式，不能以全部纯文本回退代替语言实现。

扫描器 MUST 无 I/O、goroutine、定时器、外部进程及全局可变配置，不依赖回溯正则或全局超时时钟。每次扫描 SHALL 隔离词法状态，token MUST 使用连续、无重叠、完整覆盖输入且处于合法 UTF-8 边界的源区间，拼接后逐字节等于扫描输入。净化展示副本的偏移 MUST 通过映射关联原文，不改变持久化字节或查询偏移。

扫描 MUST 对输入字节读取/比较、lookahead、状态转换及 token 发射计费，步骤不超过 `128 × (n + 1)`，n 为展示输入字节数且最多 256 KiB。嵌套栈和待处理 here-document 队列各最多 64 项，scratch 最多 16 KiB。token 与解析节点共享 32768 节点预算，token 数组、scratch 与源映射容量计入既有 2 MiB 派生预算，临时与已缓存数据同时存在时也 MUST 计入。分配前检查，禁止先生成再截断预算。

预算耗尽或扫描失败 SHALL 丢弃未发布的部分高亮、返回明确类型原因并保留安全纯文本。正文仍受原有布局及分页规则保护。成功与失败结果 SHALL 按来源、内容和语言复用，重复 View、resize、r 和同一来源完成通知 MUST NOT 重扫未变代码。预算失败不得逐帧重试。页面淘汰 SHALL 释放全部 token 与源引用。

围栏首个语言字段 SHALL 忽略大小写，`c` 使用 C，`cpp`、`c++`、`cxx` 和 `cc` 使用 C++。两者须区分预处理指令、关键字、标识符、数字、字符串、字符字面量、注释与运算符或标点，支持跨行注释、转义及常用字面量前缀。C++ 须有界处理合法定界符的原始字符串。新语言与其他语言共用相同资源、隔离、降级和来源约束，MUST NOT 运行编译器、预处理器或用户代码。

#### Scenario: Distinguish code from strings and comments
- **WHEN** 各受支持语言的代表代码按语言特性包含关键字、数字、注释标记、转义引号和多行字符串，模板或 Shell 展开还含嵌套括号
- **THEN** 固定词法样例得到预期类别和区间，字符串中的注释标记不结束字符串，块间不泄漏状态
- **THEN** 有色及无色显示保留相同代码字符、缩进和空行，控制序列仍被安全展示

#### Scenario: Stop at a deterministic budget
- **WHEN** 输入触及步骤、token、派生容量、嵌套深度或 here-document 队列限额
- **THEN** 在超额读取或分配前停止并显示高亮不可用原因，不发布部分 token、不丢失原文或改变会话成功状态
- **THEN** 后续重复绘制不会重复执行同一失败扫描，输入与取消仍满足原有响应目标

#### Scenario: Isolate instances and blocks
- **WHEN** 两个实例交错处理不同语言，或同一实例连续处理未闭合字符串与正常代码块
- **THEN** 每块词法状态独立，结果与单独扫描相同，无全局资源、后台工作或跨实例可变状态

#### Scenario: Reuse highlighting after streaming completion
- **WHEN** 同一代码块以不同合法 UTF-8 delta 划分到达，随后闭合或消息收口，再发生 resize、r 和重复 View
- **THEN** 未闭合阶段不重复高亮，收口结果与一次性扫描相同，未变代码不再扫描
- **THEN** 新代码块到达或文档引用定义改变不导致已有未变代码块重新高亮

#### Scenario: Highlight a C and a C++ example
- **WHEN** 完整围栏包含预处理指令、循环、整数、转义字符、布尔关键字、中文注释和字符串中的注释符
- **THEN** 支持的语言别名得到对应词法类别和可见不同样式，标识符、运算符、缩进、空行和中文原字节可还原
- **THEN** 未知语言保持纯文本，无色展示无样式序列且不启动高亮扫描

#### Scenario: Bound C++ raw strings and partial streaming
- **WHEN** 原始字符串跨越多个增量，内部包含引号、换行及注释符，随后正常闭合并出现其他代码
- **THEN** 闭合后分类与一次性输入一致，后续代码不受字符串污染，未闭合围栏按既有收口规则处理
- **THEN** 同一代码在阶段明确、resize、原文切换或重复 View 时不重扫，遇到预算不足仍有安全纯文本和失败提示
