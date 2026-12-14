---
name: cnki-search
description: 在中国知网（CNKI）上检索学术论文、获取论文详情与参考文献并导出 GB/T 7714 引用。Use from any Agent that can run local CLI tools when finding CNKI papers, searching Chinese academic literature, retrieving paper metadata/details/references, or producing GB/T 7714 citations from queries mentioning 知网, CNKI, 中国知网, 文献检索, 论文搜索, 参考文献, 期刊论文, 学位论文, or 会议论文.
---

# cnki-search

这是面向所有支持本地 CLI 调用的 Agent 的纯 Markdown `SKILL.md` 工作流说明，仅依赖本地 `cnki` Go 二进制与网络访问，不绑定特定厂商或平台的插件 API。

核心定位：快速查找中国知网（CNKI）学术参考文献、抽取详情与参考文献列表，并直接导出官方 **GB/T 7714-2025** 引用（非全文下载器）。

## Preconditions

先确认本地 CLI 已安装并在 `PATH` 中可用：

```bash
cnki --version
```

若不可用，请提示用户从 [GitHub Releases](https://github.com/ExquisiteCore/cnki-search/releases) 下载对应平台二进制放入 `PATH`，或使用 Go 1.26+ 安装：

```bash
go install github.com/ExquisiteCore/cnki-search/cmd/cnki@latest
```

`cnki` 需要联网访问 `www.cnki.net`、`kns.cnki.net` 和 `recsys.cnki.net`。在受限沙箱环境中若命令因网络拦截失败，请申请联网权限后重跑，切勿静默编造文献结果。

## Search Workflow

1. 将用户的自然语言需求映射为 `cnki search` 参数。
2. 需要筛选、统计、二次加工或继续获取论文详情链接时，优先使用 `--format=json`。
3. 用户直接需要参考文献列表时，直接使用 `--format=citation`（免登录即可批量调用 CNKI 官方 GB/T 7714-2025 导出接口，每批最多 20 条，自动重写连续序号）。
4. 输出简洁、可核查的结果；仅在用户需要摘要、单位、分类号或参考文献列表时再调用 `detail` / `refs`。

默认检索命令：

```bash
cnki search "<query>" --field=topic --sort=relevance --size=20 --format=json
```

常用示例：

```bash
# 免登录直接导出官方 GB/T 7714-2025 引文
cnki search "知识图谱" --size=20 --format=citation

# 按被引排序 + 年份区间 + 来源筛选（北大核心/CSSCI/SCI/EI/CSCD/WJCI/AMI）
cnki search "大语言模型" --from=2020 --to=2025 --sort=cited --source=core --source=cssci --size=30 --format=json

# 精准检索博士论文或硕士论文
cnki search "深度学习" --type=phd --sort=cited --size=15 --format=table

# 按作者检索
cnki search "张钹" --field=author --size=15 --format=table
```

## Flags

| 需求 | Flag | 可选值与说明 |
|---|---|---|
| 检索词 | positional `<query>` | 必填；多词主题以空格连接 |
| 检索字段 | `--field` | `topic`（默认）、`keyword`、`title`、`author`、`abstract`、`fulltext`、`doi` |
| 年份区间 | `--from`, `--to` | 四位年份（含起止年） |
| 文献类型 | `--type` | `journal`、`master`、`phd`、`conference`、`newspaper`、`yearbook`（可重复；单选 `phd` / `master` 走独立博士/硕士库） |
| 来源类别 | `--source` | `core`、`sci`、`ei`、`cssci`、`cscd`、`wjci`、`ami`（可重复，多个来源按 OR 合并） |
| 排序方式 | `--sort` | `relevance`（默认）、`date`、`cited`、`downloads` |
| 数量上限 | `--size` | `1-500`（默认 `20`）；探索性检索建议使用 `10-30` |
| 输出格式 | `--format` | `json`（默认）、`table`、`citation`、`markdown` |
| 超时 | `--timeout` | 默认 `90s` |
| 登录态（可选） | `--cookie-file` / `--cookie` | 可导入已登录浏览器的 JSON / Netscape `cookies.txt` 或 Cookie 请求头（也支持环境变量 `CNKI_COOKIE_FILE`、`CNKI_COOKIE`），用于突破匿名参考文献翻页限制等场景 |

如果用户未提供检索主题，先提出一个简短澄清问题；否则采用保守默认参数直接检索。

## Details And References

仅对 `cnki search` 返回的原始 `url` 调用 `detail` 或 `refs`；知网详情页 URL 带有会话签名参数，切勿手动拼接构造。

```bash
cnki detail "<paper url>" --format=json
cnki detail "<paper url>" --format=citation
cnki detail "<paper url>" --with-refs --format=markdown
cnki refs "<paper url>" --format=json
```

说明：
- `detail` 自动解析 2026 kcms2 详情页元数据（标题、作者、单位、摘要、关键词、分类号、刊名、年/卷/期/页码、被引、下载）并优先拉取官方 GB/T 7714 引文。
- `refs` 与 `detail --with-refs` 通过知网 `citation-api` 抓取结构化参考文献。匿名会话通常可获取每类参考文献第 1 页（前 10 条），翻页遇 `403` 时会保留已获取结果；若需全量翻页，可由用户提供浏览器导出的登录态 Cookie。
- 若详情页触发安全验证，如实向用户反馈拦截并保留已获取的搜索结果，不得编造详情字段。

## Output Guidance

- 用户要参考文献列表：直接运行 `--format=citation` 输出标准 GB/T 7714 条目，可直接衔接论文写作/排版流程（如配合 `thesis-docx` 写入论文参考文献章节）。
- 用户要筛选或对比文献：使用 `--format=json` 或 `--format=table`，整理精简表格：

```markdown
| # | 标题 | 作者 | 来源 | 年份 | 被引 |
|---|---|---|---|---:|---:|
```

- 处理 JSON 输出时，`.results[]` 关键字段为：`seq`、`title`、`url`、`authors`、`doc_type`、`source`、`year`、`issue`、`cited`、`downloads`（`--format=citation` 模式下另含 `citation`）。

## Errors

`cnki` 退出码约定：

| 退出码 | 含义 | 处理建议 |
|---:|---|---|
| `0` | 成功 | 解析并呈现结果 |
| `1` | 一般网络 / HTTP / 解析错误 | 汇报 stderr，仅在原因明确时重试 |
| `2` | 验证码或反爬拦截 | 告知用户请求被知网拦截，降低频率或稍后重试 |
| `3` | 无匹配结果 | 放宽检索词、年份、字段、文献类型或来源筛选 |
| `4` | 参数非法 | 修正非法 flag 后重新执行 |

命令失败时切勿输出臆测或捏造的文献数据。

## Rate And Scope

- 串行执行 `cnki` 命令，避免短时间并发大量实时检索触发风控。
- 探索性检索保持 `--size=10` 到 `--size=30`，仅在用户明确需要时放大数量。
- 不内置账号密码登录、验证码识别/绕过或 CAJ/PDF 全文下载；仅在用户主动提供时通过 `--cookie-file` / `--cookie` 复用已登录浏览器会话。
- 仅在排查 CNKI HTTP 接口变化或反爬行为时读取 `references/cnki.net.md`。
