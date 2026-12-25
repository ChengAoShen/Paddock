# 扩展推荐目录：生成与刷新

`go run ./site/tools/catalog`（在仓库根目录运行）把精选清单变成发布用的目录：

| 输出 | 用途 |
|---|---|
| `site/catalog/v1.json` | 发布在 `https://paddock.ing/catalog/v1.json`，各 Hub 每天最多取一次 |
| `site/catalog/v1.meta.json` | 生成时间、条目数、字节数和 SHA-256，供人和发布检查对照 |
| `app/client/sample/sample_catalog.json` | 和 `v1.json` 一模一样，App 的示例数据（官网演示）用它 |
| `app/nui/pages/library/icons/` | 每个条目所有者的 GitHub 头像（64 像素，文件名是小写的所有者名），打包进 App，打开扩展页不用再联网 |

头像在 `-refresh` 时补上缺的、删掉不再用的；`-avatars` 全部重新抓一遍，不需要令牌。合计超过 1 MB 就报错。没有仓库的条目在 `overrides.json` 里用 `icon` 写明用谁的头像；抓不到的显示首字母。

前三个文件一起提交，头像有变化也一起提交。只生成，不部署；部署官网时它随 `site/` 一起上去。

## 输入

- `-in`（默认 `site/tools/catalog/data`）：精选清单 `curated_skills.json`、`curated_mcp.json`。它们来自调研产物（`release/research/catalog`，不在 git 里，字段说明见那里的 `README.md`），只留下生成和刷新用到的字段，另加三项：`head`（上次刷新时默认分支的提交）、`archived`、`review`（等人复核的内容，见下）。要加一个条目就在清单里照着已有的写一条：类别、中英文说明（技能写 `summary_*`，合集另写 `description_*`）、`pin.commit`（读过 SKILL.md 的那个完整 SHA），`added` 留空（刷新或生成时记为当天）。缺了哪一项，生成就停下并列出缺什么。`-import <调研目录>` 会用调研产物整个替换清单，只在调研重做后用。
- `zh.json`（本目录）：调研数据里只有英文的短句（技能和 MCP 的“需要什么”、MCP 环境变量的说明、登录方式、注意事项）对应的中文。生成时任何一句英文找不到中文就报错停下，中文界面不会缺字。新数据带来新句子时，把它们翻译后加进来（平实的话，命令、包名、路径、变量名原样保留）。
- `overrides.json`（本目录）：按条目名称的修正。MCP：`command`/`args` 改写启动命令、`params` 声明要用户填的值（命令或地址里写成 `{name}`）、`use` 指定装本地还是托管、`manual` 表示没有可装的命令、`caveat` 安装前要显示的提醒（中英文）、`page` 没有仓库时打开的页面。技能仓库（按 `owner/repo`）：`license` 自定义许可的说明。
- `-previous`（默认就是现有的 `site/catalog/v1.json`）：上一版目录。

## 生成时做的事

- 技能：一个仓库一条；只有一个技能的仓库直接是那个技能，多个的是“合集”，每个技能带自己的文件夹路径。都固定在调研时的提交（完整 SHA）。
- MCP：有托管地址、又不需要必填密钥的，装托管地址；需要密钥且有固定版本命令的，装本地命令（`pinned_command`，版本已固定）。没有固定版本命令的（`command` 里没写版本、写的是安装步骤或说明文字）不装，详情里写“请按仓库手动设置”。环境变量只列必填的和看起来是密钥的可选项，其他可选设置留给仓库说明。
- 许可证：只用来显示，不决定收不收。技能数据没有现成的中英文说明，按类别生成（开源许可：MIT／仅限非商业使用……），自定义许可在 `overrides.json` 里手写。
- `added`：和上一版比，按 `id` 保留原来的日期；新条目记为当天。上一版的生成时间成为这一版的 `previous`，App 用它显示“本周新增”（`added` 晚于 `previous` 的条目）。
- 归档：作者归档了的仓库照常收录、可以安装，条目的 `flags` 带 `archived`，`notes` 里写「已归档」。（App 还没有用上：「热门」行没有按这个标记跳过它们，技能的详情也不显示 `notes`；要在 `app/nui/pages/library` 里改。）
- 检查：`id` 不能重复，格式版本是 `library.CatalogSchema`（现在是 1）。目录的格式定义在 `internal/library/catalog.go`，生成器和 Hub 用同一份类型。

## 每周刷新

`go run ./site/tools/catalog -refresh` 用 `GITHUB_TOKEN` 重新读清单里每个仓库的事实，改写清单，再生成目录，并写出 `REPORT.md`（本目录）。没有 `GITHUB_TOKEN`（或加 `-dry`）时只说它会请求什么，不发任何请求、不改任何文件。

预算写在 `fetch.go` 开头。超了就停下（能预先算出的在发请求之前），清单、目录、报告都不写：

| 通道 | 每次上限 | 说明 |
|---|---|---|
| GitHub GraphQL | 20 次查询、60 点；令牌剩余低于 100 点就停 | 每次查询 40 个仓库（现在 220 个 = 6 次），读 stars、最近推送、是否归档、许可证、默认分支 HEAD、最新 release；HEAD 变了的仓库再按 100 个文件夹一次列出各技能文件夹在固定提交和 HEAD 的文件（最多 1,044 个 = 11 次） |
| GitHub REST（core、search） | 0 | 不用 |
| raw.githubusercontent.com | 300 个文件 | 不占配额；只取 SKILL.md 有变化的技能在两个提交的 SKILL.md。超过的在报告里说没取，下周再取 |
| npm / PyPI | 80 次 | 每个固定了版本的包问一次最新版（现在 65 个） |

自动更新的：`stars`、`last_push`、`archived`、GitHub 报的许可证（变了写进报告，类别要人读 LICENSE 后改）、`head`。仓库不存在了（GraphQL 报 NOT_FOUND）就从清单删掉，报告里写一行。新条目的 `added` 记为当天。

**固定的提交和版本从不自动移动。** HEAD 变了的技能仓库进报告：每个列出的技能文件夹新增、删除、改动了哪些文件，SKILL.md 增减了几行，新加的行里有没有调研用来标记风险的写法（下载后交给 shell、运行下载的代码、运行时才下载的包、照运行时取到的指令行事、解码后运行、很长的编码串、看不见的字符、要求忽略之前的指令）。只是仓库别处有改动、列出的技能文件夹都没变的，单独列在一起。MCP 包有新版本、docker 镜像有新 release 的，也只进报告。

接受（移动固定）：`go run ./site/tools/catalog -accept 'owner/repo@<完整SHA>, 服务名@<版本>'`，写法照报告里「接受」后面给的抄（多个用逗号隔开，或分成几个参数）。技能仓库的固定提交换成这个 SHA，MCP 把 `pinned_command` 里的版本换成这个版本。只写 `owner/repo` 或服务名、不带 `@` 的，用清单里记着的上次刷新结果（只在 PR 分支上有）。HEAD 里没有了的技能要先从清单删掉或改路径。接受不发网络请求，改完清单就重新生成目录。`overrides.json` 里另写了启动命令的服务，接受时会提醒你一并检查那里的版本。

### 自动运行

`.github/workflows/catalog.yml` 每周一（UTC 04:41）跑一次，也可以在 Actions 里手动运行：

1. `refresh` 任务用工作流自己的令牌（只读）跑 `-refresh` 和本工具的测试。
2. `pull-request` 任务把改动的文件放到分支 `catalog/weekly-refresh`，打开或更新一个 PR「catalog: weekly refresh」，PR 正文就是 `REPORT.md`。没有改动就不开。它从不推到 `main`，也不部署。

仓库设置里要打开 Settings › Actions › General › “Allow GitHub Actions to create and approve pull requests”。用工作流令牌开的 PR 不会自动触发 CI；需要 CI 结果时在 PR 里关掉再打开，或推一个提交。

### 维护者每周要做的

1. 打开 PR「catalog: weekly refresh」，读正文（`REPORT.md`）。
2. 「要复核：列出的技能有改动」：点比较链接看改动，特别是「新增的风险行」。可以接受的，记下名字；不能接受的不管它，固定提交不动，下周它还会在报告里。技能没了的，先在清单里删掉或改路径。
3. 「HEAD 变了，列出的技能文件夹都没变」和「MCP 有新版本」：一般可以直接接受（报告里有现成的写法，「全部接受」一行可以整段复制）。
4. 接受：把要接受的写法（`owner/repo@SHA`、`服务名@版本`，逗号隔开）填进 Actions › Catalog › Run workflow 的 `accept`，它从 `main` 重新刷新一遍、先移动这些固定，再更新同一个 PR；或者在本机检出 PR 分支，运行 `-accept`，提交并推到这个分支。
5. 看一眼「许可证」「归档」「已移除」「值得留意」「问题」；许可证类别、说明文字要改的在清单里改。生成报错说缺中文的，把句子加进 `zh.json`。
6. 合并 PR（当周合并：下周的刷新从 `main` 重新开始，会覆盖这个分支上没合并的改动）。
7. 部署官网，目录随 `site/` 一起上去。

App 从不直接请求 GitHub API：Hub 只读发布在本站的目录文件；安装技能时从 codeload.github.com 下载固定提交的压缩包，预览 SKILL.md 时从 raw.githubusercontent.com 读，这两个都不占 API 配额。

## 自托管目录

Hub 读目录的地址依次取：环境变量 `PADDOCK_CATALOG_URL`、数据目录里 `extensions.json` 的 `catalog_url`（`paddock extensions source <URL>` 设置，`paddock extensions source default` 恢复），最后是 `https://paddock.ing/catalog/v1.json`。自托管只需把生成的 `v1.json` 放到自己的 HTTPS 地址上。
