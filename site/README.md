# Paddock 官网

纯静态页面，没有构建步骤：`index.html`（英文，默认）、`zh/index.html`（中文）、`style.css`、`site.js`、`img/`。

- 截图全部深色，来自应用的示例工作区：`cd app && MATERIAL_SHOTS=<dir> go test ./nui -run TestMaterialShots -count=1`（`app/nui/materials_shots_test.go`）。`site-*` 是首页的图（2880×1800，JPEG 质量 82，中文的文件名不带 `-en`），`docs-*` 缩到宽 1800 放进 `img/docs/`（质量 80），`phone-*` 是首页手机里的图（秘书那张缩到宽 900），`readme-*` 是 GitHub README 的浅色图（`docs/images/`，PNG）。
- 实时演示（`demo/`）：应用自己的原生界面编译成 WebAssembly，跑示例工作区；`app/cmd/paddock-web/build.sh` 重新生成（wasm 按内容命名并拆成不超过 25 MiB 的几段，`_headers` 设好类型与缓存）。
- 本地预览：直接打开 `index.html`，或 `python3 -m http.server -d site`。
- 部署：Cloudflare Workers 的静态资源，`npx wrangler deploy -c deploy/site/wrangler.jsonc`（`/catalog/v1.json` 是扩展目录，`_headers` 设了它的类型和缓存）。
- 文档（`docs/`、`zh/docs/`）由 `docs-src/{en,zh}/*.md` 生成：改完在仓库根目录运行 `go run ./site/tools/docgen`，生成的页面一起提交（`go test ./site/tools/docgen` 检查它们是最新的）。侧栏顺序在 `docs-src/nav.txt`；样式 `docs.css`，搜索、侧栏抽屉和“本页内容” `docs.js`；文档里的截图在 `img/docs/`。
- 更新日志（`docs/changelog/`，`/changelog` 跳转到它）由 `release/notes/notes-*.md` 生成：`go run ./site/tools/changelog -notes <release/notes 的路径>`，再运行 docgen。
- 链接检查：`go test ./site/tools/linkcheck` 检查站内每个链接、图片和 #id，以及 README 里的相对链接。
