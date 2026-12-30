# EasyCode

[![Verify](https://github.com/cutejiuges/easycode/actions/workflows/verify.yml/badge.svg?branch=main&event=push)](https://github.com/cutejiuges/easycode/actions/workflows/verify.yml)
[使用指南](docs/usage.md) · [项目文档](docs/README.md) · [路线图](docs/roadmap/product-roadmap.md) · [MIT 许可证](LICENSE)

EasyCode 是一款用 Go 编写的开源终端编程助手。在项目目录里，你可以和它一起读代码、讨论改法，审阅方案后再批准具体的文件修改和命令执行。会话保存在本机，关掉终端后也能接着做。

EasyCode 支持 **OpenAI Responses** 和 **Anthropic Messages**。提示词和任务所需的代码上下文会发往你配置的模型服务。

在 macOS 和符合隔离条件的 Linux amd64、arm64 上，你可以逐次批准[前台命令](docs/usage.md#批准前台命令)，在当前工程里运行离线测试。Linux 需要普通用户和可用的内核隔离能力。命令可改写整个工作区，请先核对命令和目录。

普通模式可以把跨文件调查和代码审阅交给[只读子代理](docs/usage.md#委派只读调查和审阅)。它在独立上下文中读取当前项目，使用同一模型服务，会产生额外请求和费用。一项独立调查耗时较长时，可按提示用 Ctrl+B 转到后台，继续对话。用 Ctrl+O 选中正在运行的委派，按 `x` 可确认只停止这一项。

## 快速开始

Linux amd64、arm64 还有[用户安装和 Debian 包](docs/usage.md#linux-安装与更新)两种方式。只有取得可信签名的制品后才使用下载流程。当前开发版用源码构建。Ubuntu 24.04 默认镜像上，配置模型后可聊天、读项目并批准修改文件，本机 Shell 的实测被拒绝。可以用同一副本的 `sandbox check` 单独确认，不影响开始聊天。

从源码构建需要 Git、Make 和 Go 1.24+。推荐在 macOS 上体验，其他平台请先查看[支持范围](docs/roadmap/capability-status.md#配置存储与平台)。

```bash
git clone https://github.com/cutejiuges/easycode.git
cd easycode
make
export PATH="$PWD/bin:$PATH"
easycode --version
```

首次使用时，复制[示例配置](config.example.json)到个人目录。已有配置可直接沿用。

```bash
mkdir -p ~/.config/easycode
config="$HOME/.config/easycode/config.json"
if [ ! -e "$config" ]; then
  install -m 600 config.example.json "$config"
fi
```

在 `~/.config/easycode/config.json` 中填入模型名 `model`。单目标配置的密钥可以写入 `api_key`，也可以通过环境变量 `EASYCODE_API_KEY` 提供。使用其他服务时，按[配置指南](docs/usage.md#连接模型服务)调整 `provider` 和 `base_url`。请勿把密钥提交到仓库。

运行 `easycode doctor` 可以[离线检查配置](docs/usage.md#离线检查配置)，不会请求模型。需要验证基础文本生成时，另行运行 [`easycode provider probe`](docs/usage.md#在线验证基础文本生成)。这一步会联网，可能产生费用。

## 试着读懂这个仓库

在刚克隆的目录中运行 `easycode`，输入 `/plan` 进入只读模式。可以从一个具体问题开始。

> 从 `cmd/easycode/main.go` 开始，追踪一次 `easycode --print` 调用。请求失败时，哪里决定进程的退出码？请列出关键文件和函数。

换到自己的项目目录也可以这样开始。输入 `/help` 查看交互帮助，工作时用 `/changes` [审阅本轮修改和命令](docs/usage.md#审阅本轮修改和命令)。在 macOS 上用 `/diff` [查看工作区 Git 差异](docs/usage.md#查看工作区-git-差异)。下次回到同一目录，运行 `easycode --continue` 继续最近的兼容会话。要[查找更早的会话](docs/usage.md#查找更早的会话)，运行 `easycode resume` 后直接输入标题、模型或目录中的关键词。

在 macOS 上，输入 `/mcp` 可连接本地服务、选择向模型共享的工具，并逐次审阅调用。见[配置示例与权限说明](docs/usage.md#连接本地-mcp-服务)。

## 使用多个模型服务

按[命名配置示例](docs/usage.md#配置多个目标)把常用设置分别放在 `profiles` 中。假设其中一项叫 `daily`，先用 `easycode doctor --profile daily` 检查，再用 `easycode --profile daily` 启动。选择顺序为 `--profile`、`EASYCODE_PROFILE`、文件中的 `default_profile`。每项只用自己的密钥。

用 `/model current` 核对当前设置。空闲时用 [`/model`](docs/usage.md#在聊天中选择模型) 选择其他配置，确认新建会话后继续使用当前工作区，原对话留在原会话中。协议和模型相同、服务不同的情况下，可以单独审阅并[授权创建携带历史的分支](docs/usage.md#授权跨服务分支)。在 Responses 和 Messages 之间切换时，可[审阅摘要并创建独立分支](docs/usage.md#跨协议使用摘要)。恢复会核对 API 前缀。同一前缀下更换密钥仍可续写，请自行确认账号与租户。

**升级提示** 旧开发版中缺少服务标识的会话无法恢复。EasyCode 保留原日志，不自动迁移。

## 参与贡献

欢迎通过 [Issues](https://github.com/cutejiuges/easycode/issues) 分享使用场景或报告问题。报告故障时，请附上系统、EasyCode 版本和最小复现步骤，移除密钥及私有代码。

准备提交改动时，请先阅读[贡献约束](AGENTS.md)和[测试与交付指南](docs/testing.md)。涉及行为或契约的变更，先用 [OpenSpec](openspec/specs/) 说明预期行为和验收方式。
