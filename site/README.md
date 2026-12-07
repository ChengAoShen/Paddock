# Paddock 官网

纯静态页面，没有构建步骤：`index.html`（中文，默认）、`en/index.html`（英文）、`style.css`、`site.js`、`img/`。

- 截图来自应用的示例工作区（浅色 / 深色各一张，随系统切换）；重拍后放进 `img/`，宽 1800、JPEG 质量 80。
- 本地预览：直接打开 `index.html`，或 `python3 -m http.server -d site`。
- 部署：Cloudflare Pages，`npx wrangler pages deploy site --project-name paddock`；域名在 Cloudflare 里绑定。
- 下载按钮在首个公开版本发布后接到发布地址（`#download` 一节）。
