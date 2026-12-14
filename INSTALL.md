# cnki-search 安装指南

本仓库由两部分组成，**都需要装上才能在任意支持本地 CLI 的 Agent 中用自然语言触发知网参考文献检索与引用导出**：

1. **通用 Agent Skill**：纯 Markdown `skills/cnki-search/SKILL.md`（不绑定 OpenAI/Codex 或 Claude 专用格式），告诉 Agent 如何调用 CLI
2. **`cnki` CLI 二进制**：Go 程序，通过 HTTP 访问知网 `kns8s` 接口，免登录支持检索、详情/参考文献抓取及官方 GB/T 7714-2025 引用导出

当前版本不需要本地 Chrome、浏览器自动化或持久化会话目录，也没有登录初始化步骤。

## 一、安装通用 Skill

### 推荐方式：安装到用户目录 `~/.agents/skills/`（多 Agent 共享）

本机存在多套 Agent 环境（Antigravity、Codex、Claude Code、Cursor 等）时，统一放到用户目录的 `.agents/skills/` 下即可共享，无需分别重复安装：

```powershell
# Windows PowerShell
New-Item -ItemType Directory -Force -Path "$env:USERPROFILE\.agents\skills" | Out-Null
Copy-Item -Recurse -Force ".\skills\cnki-search" "$env:USERPROFILE\.agents\skills\cnki-search"
```

```bash
# macOS / Linux
mkdir -p ~/.agents/skills
cp -R ./skills/cnki-search ~/.agents/skills/cnki-search
```

也可以将 `skills/cnki-search/` 复制到单个项目的 `.agents/skills/cnki-search/` 下作为项目级 Skill。

### 可选：Claude Code 插件市场安装

如果只使用 Claude Code，也可通过插件市场加载：

```
/plugin marketplace add ExquisiteCore/cnki-search
/plugin install cnki-search@cnki-search
```

装完后执行 `/reload-plugins` 或重启 Claude Code。本地调试可使用：

```bash
claude --plugin-dir /path/to/cnki-search
```

## 二、安装 `cnki` CLI

Skill/Plugin 只负责告诉 agent 怎么调 CLI，CLI 本身必须装到系统 `PATH`。三种方式任选其一：

### 方式 A：下载预编译二进制（推荐）

去 [GitHub Releases](https://github.com/ExquisiteCore/cnki-search/releases) 下载对应平台归档：

- Windows：`cnki_windows_amd64.zip`
- macOS：`cnki_darwin_amd64.tar.gz`（Intel）/ `cnki_darwin_arm64.tar.gz`（Apple Silicon）
- Linux：`cnki_linux_amd64.tar.gz` / `cnki_linux_arm64.tar.gz`

解压后把 `cnki` 可执行文件放入 `PATH`。

验证：

```bash
cnki --version
```

### 方式 B：`go install`（需要 Go 1.26+）

```bash
go install github.com/ExquisiteCore/cnki-search/cmd/cnki@latest
```

二进制会被放到 `$(go env GOBIN)` 或 `$(go env GOPATH)/bin`，确保该目录在 `PATH` 里。

### 方式 C：源码构建

```bash
git clone https://github.com/ExquisiteCore/cnki-search
cd cnki-search
go build -o cnki ./cmd/cnki    # Linux/macOS
# Windows PowerShell: go build -o cnki.exe .\cmd\cnki
```

## 三、验证安装

```bash
# 1. CLI 工作
cnki search "测试" --size=3 --format=table
cnki search "测试" --size=3 --format=citation

# 2. 在任意已加载该 Skill 的 Agent 里说："帮我在知网上搜深度学习相关的论文 5 篇"
#    Agent 应该自动拼出 cnki 命令并把结果渲染成表格或引用列表
```

## 前置要求

- **网络访问**：需要能访问 `www.cnki.net` 和 `kns.cnki.net`
- **Go 工具链**：仅方式 B / C 需要，要求 Go 1.26 或更高版本

## 常见问题

### 报错：退出码 2 "captcha or anti-bot challenge detected"

触发了知网风控。HTTP 模式不会弹浏览器过验证码，建议降低请求频率、稍后重试，或更换合规网络环境。

### 报错：退出码 3 "no results"

关键词太严格、年份太窄、文献类型限制太多。建议放宽年份、把 `--field` 从 `title` 改为 `topic`，或去掉 `--type`。

### 来源筛选

`--source` 支持 `core`、`sci`、`ei`、`cssci`、`cscd`、`wjci` 和 `ami`，同一命令可重复指定多个类别。

### `go install` 失败：`unknown revision` 或 `module not found`

先确认 Go 版本：

```bash
go version
```

如果低于 1.26，用方式 A（下载预编译二进制）绕过。

### Skill 装好了但 Agent 不识别

1. 确认 `~/.agents/skills/cnki-search/SKILL.md`（或项目内 `.agents/skills/cnki-search/SKILL.md`）存在且 YAML frontmatter 包含 `name` 与 `description` 字段
2. 重启或新开会话让 Agent 重新扫描 Skill 目录
3. 若使用 Claude Code 插件市场安装，可运行 `/reload-plugins` 和 `/plugin` 检查启用状态
