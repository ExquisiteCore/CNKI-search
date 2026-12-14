# cnki-search

`cnki` 是一个用于查找参考文献的 CNKI CLI。核心目标是快速检索论文、查看详情/参考文献，并直接导出 GB/T 7714 风格引用。

- **`cnki` CLI**：Go 写的独立二进制，通过 HTTP 访问知网 `kns8s` 接口执行检索，支持 JSON 和直接引用格式输出，可被任何工具/脚本调用。
- **通用 Agent Skill**：纯 Markdown `skills/cnki-search/SKILL.md`，不绑定特定厂商或平台 API，适用于所有支持本地 CLI 调用的 Agent（Antigravity / Codex / Claude Code / Cursor / OpenCode 等），自动将自然语言转为 `cnki` 命令并格式化输出。

相比 v2 的无头浏览器实现，当前版本不再依赖本地 Chrome、浏览器自动化或持久化会话目录。

## 功能

- **多字段检索**：主题 / 关键词 / 篇名 / 作者 / 摘要 / 全文 / DOI
- **筛选**：时间范围、文献类型（期刊/硕博/会议/报纸/年鉴）、来源类别（北大核心/SCI/EI/CSSCI/CSCD/WJCI/AMI）
- **排序**：相关度 / 发表时间 / 被引 / 下载
- **元数据抽取**：标题、作者、单位、摘要、关键词、DOI、分类号、基金、被引、下载
- **参考文献导出**：GB/T 7714 格式，可导入浏览器登录态以优先调用 CNKI 官方导出接口
- **多种输出**：JSON（默认）/ table / citation / markdown
- **自动翻页**：按需抓取指定数量结果

说明：`--source` 支持 `core`、`sci`、`ei`、`cssci`、`cscd`、`wjci` 和 `ami`，可重复指定多个来源类别。单独指定 `--type=phd` 或 `--type=master` 时使用对应的学位论文库。

说明：`--format=citation` 会优先按最多 20 条一批调用 CNKI 官方 GB/T 7714 导出接口；导出结果不可用时会回退到旧导出接口和详情页。CLI 支持导入已登录浏览器的 cookie，但不会内置账号密码登录、验证码识别或点选验证绕过。

## 架构

```
┌─────────────────┐   CLI args      ┌─────────────────────┐
│   Any Agent     │ ───────────────▶│  cnki (Go binary)   │
│  (SKILL.md)     │ ◀─── JSON ───── │  HTTP client        │
└─────────────────┘                 └──────────┬──────────┘
                                               │ HTTPS
                                               ▼
                                     ┌───────────────────┐
                                     │  kns.cnki.net     │
                                     └───────────────────┘
```

## 安装

详见 [INSTALL.md](INSTALL.md)。简单来说：

```bash
# 1. 装通用 Skill（推荐安装到用户目录的 ~/.agents/skills/，所有 Agent 共享）
# 将仓库中的 skills/cnki-search/ 复制到 ~/.agents/skills/cnki-search/
# （Windows: %USERPROFILE%\.agents\skills\cnki-search\）

# 2. 装 CLI（任选一种）
# A. 下载 Release：https://github.com/ExquisiteCore/cnki-search/releases
# B. go install：
go install github.com/ExquisiteCore/cnki-search/cmd/cnki@latest
# C. 源码构建：
git clone https://github.com/ExquisiteCore/cnki-search && cd cnki-search && go build -o cnki ./cmd/cnki
```

## 使用

### 作为 CLI 直接用

```bash
# 基础检索（默认 JSON）
cnki search "深度学习" --size=10

# 按被引排序，近五年
cnki search "大语言模型" --from=2020 --to=2025 --sort=cited --size=30

# 按来源类别过滤
cnki search "人工智能" --source=core --source=sci --size=20

# 精确检索博士学位论文
cnki search "大语言模型" --type=phd --size=20

# 人类可读表格
cnki search "Transformer" --size=10 --format=table

# GB/T 7714 引用格式
cnki search "知识图谱" --size=20 --format=citation

# 使用浏览器已登录会话后再导出引用（推荐）
cnki --cookie-file cookies.txt search "知识图谱" --size=20 --format=citation

# 或使用 JSON cookie / 原始 Cookie 头
cnki --cookie-file cookies.json search "知识图谱" --size=20 --format=citation
cnki --cookie "Ecp_LoginStuts=...; cnkiUserKey=..." search "知识图谱" --size=20 --format=citation

# 论文详情 + 参考文献
cnki detail "https://kns.cnki.net/kcms2/article/abstract?v=..." --with-refs --format=markdown

# 作者检索
cnki search "张钹" --field=author --size=15
```

### 作为通用 Agent Skill 用

装好之后在任意支持 `~/.agents/skills/` 的 Agent 里直接用自然语言触发：

```
帮我在知网上搜索"深度学习 图像识别"相关论文，2020年以后的，按被引排序

在知网检索作者"张钹"的论文

帮我查一下知网上关于"大语言模型"的最新研究，需要 30 篇，给我 GB/T 7714 引用格式
```

agent 会自动拼 `cnki` 命令、解析 JSON、格式化输出。

## 命令速查

### 全局 flag

| Flag | 说明 | 默认 |
|------|------|------|
| `--format` | json / table / citation / markdown | json |
| `--timeout` | 单次命令整体超时 | 90s |
| `--user-agent` | HTTP User-Agent | 模拟 Chrome |
| `--cookie-file` | 浏览器导出的 cookie 文件，支持 JSON / Netscape cookies.txt；也可用环境变量 `CNKI_COOKIE_FILE` | 无 |
| `--cookie` | 原始 Cookie 请求头；也可用环境变量 `CNKI_COOKIE` | 无 |

### 登录态 / 官方导出

`cnki` 本身不直接处理账号密码登录。需要官方导出效果时，先在浏览器里正常登录 CNKI，再用浏览器扩展或开发者工具导出 cookie：

- 推荐导出为 Netscape `cookies.txt`，或常见浏览器扩展的 JSON cookie 数组。
- 运行：`cnki --cookie-file cookies.txt search "知识图谱" --size=20 --format=citation`
- 如果仍返回验证码/验证页，说明 CNKI 当前会话还需要网页端完成客户端验证；CLI 会继续回退到详情页或搜索列表引用格式。

### `cnki search <query>`

| Flag | 可选值 | 默认 |
|------|--------|------|
| `--field` | topic / keyword / title / author / abstract / fulltext / doi | topic |
| `--from` / `--to` | 年份 | 不限 |
| `--type` | journal / master / phd / conference / newspaper / yearbook（可重复） | 全部 |
| `--source` | core / sci / ei / cssci / cscd / wjci / ami（可重复） | 无 |
| `--sort` | relevance / date / cited / downloads | relevance |
| `--size` | 1-500 | 20 |

### `cnki detail <url>`

| Flag | 说明 |
|------|------|
| `--with-refs` | 同时抽取参考文献 |

### `cnki refs <url>`

只抽参考文献。

## 退出码

| 码 | 含义 |
|----|------|
| 0 | 成功 |
| 1 | 一般错误（网络 / HTTP / 解析） |
| 2 | 验证码或反爬拦截 |
| 3 | 无结果 |
| 4 | 参数非法 |

## 项目结构

```
cnki-search/
├── cmd/cnki/                  # Go CLI 入口
├── internal/                  # Go 内部包
│   ├── cli/                   #   cobra 命令定义
│   ├── cnki/                  #   HTTP client + 知网业务逻辑
│   ├── model/                 #   数据结构
│   └── render/                #   json/table/citation/markdown 渲染
├── skills/cnki-search/        # 跨 Agent 通用的纯 Markdown Skill（SKILL.md + references）
├── .codex-plugin/             # 可选：Codex 插件元数据
├── .claude-plugin/            # 可选：Claude Code 插件元数据
├── .github/workflows/         # CI / Release
├── .goreleaser.yaml
├── go.mod / go.sum
├── INSTALL.md
├── README.md
└── LICENSE
```

## License

MIT
