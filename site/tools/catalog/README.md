# 扩展推荐目录：生成与刷新

`go run ./site/tools/catalog`（在仓库根目录运行）把调研数据变成发布用的目录：

| 输出 | 用途 |
|---|---|
| `site/catalog/v1.json` | 发布在 `https://paddock.ing/catalog/v1.json`，各 Hub 每天最多取一次 |
| `site/catalog/v1.meta.json` | 生成时间、条目数、字节数和 SHA-256，供人和发布检查对照 |
| `app/client/sample_catalog.json` | 和 `v1.json` 一模一样，App 的示例数据（官网演示）用它 |

三个文件一起提交。只生成，不部署；部署官网时它随 `site/` 一起上去。

## 输入

- `-in`（默认 `release/research/catalog`，不在 git 里）：调研产物 `curated_skills.json`、`curated_mcp.json`。字段说明见那里的 `README.md`。
- `zh.json`（本目录）：调研数据里只有英文的短句（技能和 MCP 的“需要什么”、MCP 环境变量的说明、登录方式、注意事项）对应的中文。生成时任何一句英文找不到中文就报错停下，中文界面不会缺字。新数据带来新句子时，把它们翻译后加进来（平实的话，命令、包名、路径、变量名原样保留）。
- `overrides.json`（本目录）：按条目名称的修正。MCP：`command`/`args` 改写启动命令、`params` 声明要用户填的值（命令或地址里写成 `{name}`）、`use` 指定装本地还是托管、`manual` 表示没有可装的命令、`caveat` 安装前要显示的提醒（中英文）、`page` 没有仓库时打开的页面。技能仓库（按 `owner/repo`）：`license` 自定义许可的说明。
- `-previous`（默认就是现有的 `site/catalog/v1.json`）：上一版目录。

## 生成时做的事

- 技能：一个仓库一条；只有一个技能的仓库直接是那个技能，多个的是“合集”，每个技能带自己的文件夹路径。都固定在调研时的提交（完整 SHA）。
- MCP：有托管地址、又不需要必填密钥的，装托管地址；需要密钥且有固定版本命令的，装本地命令（`pinned_command`，版本已固定）。没有固定版本命令的（`command` 里没写版本、写的是安装步骤或说明文字）不装，详情里写“请按仓库手动设置”。环境变量只列必填的和看起来是密钥的可选项，其他可选设置留给仓库说明。
- 许可证：只用来显示，不决定收不收。技能数据没有现成的中英文说明，按类别生成（开源许可：MIT／仅限非商业使用……），自定义许可在 `overrides.json` 里手写。
- `added`：和上一版比，按 `id` 保留原来的日期；上一版的生成时间成为这一版的 `previous`，App 用它显示“本周新增”。
- 检查：`id` 不能重复，格式版本是 `library.CatalogSchema`（现在是 1）。目录的格式定义在 `internal/library/catalog.go`，生成器和 Hub 用同一份类型。

## 每周刷新（现在要手动做的）

爬虫还没写。按调研 `README.md` 第 8 节的设计，每周手动做一遍，GitHub 请求不超过 core 10 次、search 6 次、GraphQL 20 次：

1. 开始前和每批之前查 `rate_limit`；core 剩余低于 3,000 就停。
2. 用 GraphQL 批量（每次 40 个仓库）重新读 `stargazerCount`、`pushedAt`、`isArchived`、`licenseInfo`、默认分支的 HEAD SHA、根目录列表，更新 `stars`、`last_push`。
3. **`added` 不动**：已有条目保留原日期（生成器会按上一版自动保留）；新条目用刷新当天。
4. **重新固定提交要先重读**：HEAD 变了的仓库，用 raw.githubusercontent.com（不占配额）按新 SHA 取回列出的每个 SKILL.md、LICENSE、README，**读完有变化的 SKILL.md** 后，才把 `commit`、`pin.commit` 换成新 SHA；没变的仓库不取任何文件。npm/PyPI 包每个只问一次注册表，更新 `pinned_command` 的版本。
5. 产出差异报告：许可证类别变化、stars 掉 30% 以上、被归档、超过 12 个月没推送、SKILL.md 路径消失、README 出现 deprecated/archived。有差异的条目人工复核后再发布。
6. 运行生成器，补 `zh.json` 里新出现的句子，看一眼 `v1.meta.json` 的数量，提交，部署官网。

App 从不直接请求 GitHub API：Hub 只读发布在本站的目录文件；安装技能时从 codeload.github.com 下载固定提交的压缩包，预览 SKILL.md 时从 raw.githubusercontent.com 读，这两个都不占 API 配额。

## 自托管目录

Hub 读目录的地址依次取：环境变量 `PADDOCK_CATALOG_URL`、数据目录里 `extensions.json` 的 `catalog_url`（`paddock extensions source <URL>` 设置，`paddock extensions source default` 恢复），最后是 `https://paddock.ing/catalog/v1.json`。自托管只需把生成的 `v1.json` 放到自己的 HTTPS 地址上。
