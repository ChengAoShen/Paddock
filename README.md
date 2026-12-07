<div align="center">

<!-- Logo：定稿后替换 design/logo/final 里的图标 -->
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="design/logo/final/paddock-icon-dark.png">
  <img src="design/logo/final/paddock-icon-light.png" width="112" alt="Paddock">
</picture>

# Paddock

### All Plan, All Agent, All Device is here.

**我们现在有了许多马（LLM），有了驯服它们的 Harness，<br>但我们还缺少一个 Paddock 来一起管理这些马。**

[![License](https://img.shields.io/badge/license-MIT-111111)](LICENSE)
![Go](https://img.shields.io/badge/Go-00ADD8?logo=go&logoColor=white)<br>
![macOS](https://img.shields.io/badge/macOS-000000?logo=apple&logoColor=white)
![Windows](https://img.shields.io/badge/Windows-0078D4?logo=windows&logoColor=white)
![Linux](https://img.shields.io/badge/Linux-FCC624?logo=linux&logoColor=black)
![iOS](https://img.shields.io/badge/iOS-000000?logo=apple&logoColor=white)
![Android](https://img.shields.io/badge/Android-3DDC84?logo=android&logoColor=white)

**[下载](#)** &nbsp;·&nbsp; **[概念](docs/CONCEPTS.md)** &nbsp;·&nbsp; **[界面布局](docs/LAYOUT.md)** &nbsp;·&nbsp; **[路线图](docs/PLAN.md)**

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/board-dark.png">
  <img src="docs/images/board-light.png" width="900" alt="Paddock 团队看板：多个项目里的 Agent 关系图、右侧审批列表、底部订阅额度">
</picture>

</div>

<br>

## 亮点

1. **统一 Token 额度池**：Claude、ChatGPT、Gemini、GitHub Copilot、Grok 等订阅，Kimi、智谱 GLM、MiniMax、百炼、火山方舟、OpenCode Go 等编程套餐，OpenRouter、Vercel、Groq 等聚合平台与按量付费的 API Key，以及 Ollama、LM Studio 本地私有模型，全部放进一个池子。一个账户额度用完，自动切到下一个；路由分组按额度重置时间、轮换、用量或匀速分配请求，把每一份额度用到最满。
2. **统一 Agent 管理**：支持 Claude Code、Codex、Antigravity、DeepSeek Harness、OpenCode、Qwen Code、Kimi Code、Copilot CLI、Pi、Hermes、OpenClaw、Cursor CLI、Cline、Grok Build、Qoder、Goose 等。关系图、时间线、看板列、审批列表，一眼看到每个 Agent 在做什么。多种 Agent 协作方式一键开启，一段对话还能**拆分**成几条并行的线，做完再汇合回来。
3. **设备集合**：个人电脑、公司电脑、学校服务器上的 Agent 联动协作。SSH 一键部署或配对码加入，服务器上无需安装，让每一处的算力都联合起来。
4. **手机远程**：iOS、Android 加入你的 Agent 网络，随时查看进度、处理审批、继续对话，随身携带一个强大的 Agent 团队。
5. **Go 语言原生开发**：后端、网关、桌面与手机客户端都用 Go 编写，用最低的内存占用实现最多的功能；界面支持热更新。

## 许可

[MIT](LICENSE)
