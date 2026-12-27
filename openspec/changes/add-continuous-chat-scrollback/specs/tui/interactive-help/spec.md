## ADDED Requirements

### Requirement: Help explains scrolling and native selection

速查与完整帮助 SHALL 区分主线回看和 Ctrl+O 详情。空间允许时速查提示翻屏与返回，完整帮助的 General 提供实际可用的键盘替代、滚轮区域、直达首尾、回到原提问、详情方向与退出层级、暂停跟随与选字方式。提示和真实可用动作保持一致，窄屏沿用原有帮助高度与焦点规则，不新增常驻栏。

#### Scenario: Discover scrolling without losing the current place
- **WHEN** 用户在旧消息处打开速查或完整帮助、浏览并关闭
- **THEN** 能了解主线 PgUp 向早、PgDn 向新、Ctrl+Home 到最早可见位置、Ctrl+L 或 Ctrl+End 返回最新，以及可用时的点击操作。帮助说明首个未读提示及发送或排队成功后的回到最新行为
- **THEN** 帮助按键和滚轮不移动背景聊天，不清除新内容提示，不启动历史补读或改变草稿

#### Scenario: Explain keyboard fallback on a narrow terminal
- **WHEN** 鼠标不可用或关闭，且窗口过窄无法展示完整速查行
- **THEN** 可通过完整帮助找到纯键盘导航，不将鼠标操作显示为必需步骤或保证所有终端能发送组合键。关闭后仍保持草稿、编辑光标和阅读状态

#### Scenario: Explain the question link and keep shortcut ownership
- **WHEN** 用户浏览 General 后返回聊天，打开空稿速查，再按 Esc、问号或其他有效按键
- **THEN** 帮助说明只有显示可定位的置顶问题时才可点击或按 Ctrl+↑ 回到原提问。组合键不可用时可逐屏回看。普通 ↑ 保留召回和队列操作
- **THEN** 速查本身的 Esc 或问号只关闭速查。普通首键按原规则关闭后交给对应层处理一次，粘贴不解释成快捷键。速查里的滚轮和点击不透传给主线

#### Scenario: Explain selection and resuming without a jump
- **WHEN** 当前终端允许鼠标报告，或用户已用 Ctrl+] 关闭报告
- **THEN** 帮助说明 Ctrl+] 交还终端选字、暂停跟随与重新启用的条件，期间仍能键盘浏览。出现新内容后重新启用不会自动跳到末尾，Ctrl+L 可直接返回
- **THEN** 仅描述终端自身支持的选择和复制方式，不声称能在应用内跨页拖选或自动写剪贴板

#### Scenario: Explain local movement within transcript details
- **WHEN** 用户查找 Ctrl+O 的阅读方式
- **THEN** 帮助解释倒序列表向下为更早、正文向下为后文，滚轮与翻屏先移动本层可见行，再读相邻范围。Enter 查看当前条目，Esc 逐层返回，Ctrl+O 直接关详情，详情按键不移动背景
