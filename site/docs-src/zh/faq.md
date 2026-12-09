# 常见问题

## Paddock 收费吗？ {#free}

不收费。它以 MIT 许可证开源。你只需要像平时一样付钱给模型厂商。

## 需要注册 Paddock 账号吗？ {#account}

不需要，没有任何要注册的东西。你登录自己的模型厂商，或者让 Agent 程序用它们自己的登录。

## Paddock 会取代 Claude Code 或 Codex 吗？ {#replace}

不会。Paddock 是运行它们的。程序自己能做的（它的目标、审查命令、子 Agent、网页搜索），Paddock 只转达和显示。Paddock 做的是跨程序的事：团队、额度池、交接和你的设备。

## 支持哪些 Agent 程序？ {#programs}

Claude Code、Codex、OpenCode、Qwen Code、Kimi Code、GitHub Copilot CLI、Goose、Pi、Hermes Agent 和 Codewhale 可以作为 Paddock 的对话运行；其他程序可以接入额度池，在它们自己的窗口里用。见 [Agent 程序](agents#table)页上的表。

## 把几个账号放进一个额度池，允许吗？ {#terms}

这取决于每个厂商自己的条款。有些 Coding Plan 写明只能在受支持的编程工具里交互使用。Paddock 转发的是 Agent 的交互请求，但轮换账号这种用法是否符合你的套餐条款，需要你自己判断。

## 能只用我自己的 Claude Code 或 Codex 登录吗？ {#own}

能。在 **订阅** 页上打开这个登录的 **加入额度池**；或者在 **Agent 程序** 页上把程序设成用自己的登录，它就直接连厂商，不走额度池。

## 电脑睡眠了会怎样？ {#sleep}

它上面的 Agent 跟着暂停。规则在 Hub 上运行，所以 Hub 那台机器要醒着。替 Hub 跑 Agent 的机器上，Agent 在你合上笔记本后照常运行。

## 一定要用中继吗？ {#relay}

只有从别的网络连 Hub 时才需要。在同一局域网，或者经 Tailscale 这样的私有网络，设备会直接连接。见[手机](phone#relay)。

## 能不装就先试试吗？ {#demo}

能：官网首页的[实时演示](/zh/#manage)在你的浏览器里运行真正的 App 和一个示例工作区。什么都不会离开这个页面。

## 去哪里报告 bug 或提需求？ {#bugs}

[GitHub Issues](https://github.com/ChengAoShen/Paddock/issues)，附上[排查问题](troubleshooting#diagnostics)里说的诊断信息。动态发在 [X](https://x.com/Paddock_ADE) 上。
