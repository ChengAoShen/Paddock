// agentdText: agentd's library messages (notes, reasons, secret notices,
// errors) are English sentences; this maps the known ones to Chinese when
// the app is in Chinese. Unknown text passes through as it is.

import { language } from "./i18n";

const exact: Record<string, string> = {
  "disabled in the source": "在来源中已停用",
  "has both a command and a URL: the URL is kept": "同时有命令和 URL：保留 URL",
  "no skills of their own in those agents' folders": "这些 Agent 的文件夹里没有自己的技能",
  "not contacted: the transport is guessed from the URL": "未连接：传输方式按 URL 推断",
  "runs a container image (docker run …)": "运行容器镜像（docker run …）",
  "runs a shell command line": "运行一条 shell 命令",
  "SKILL.md names no skill: named after its folder": "SKILL.md 没有写技能名：按文件夹命名",
  "replaces the library's server by this name": "替换资料库中同名的服务器",
  "replaces the library's skill by this name": "替换资料库中同名的技能",
  "the library has a different server by this name (replace to overwrite)": "资料库已有一个不同的同名服务器（选择替换以覆盖）",
  "the library has a different skill by this name (replace to overwrite)": "资料库已有一个不同的同名技能（选择替换以覆盖）",
  "the source configured OAuth for it: sign in again in each agent": "来源为它配置了 OAuth：需在每个 Agent 中重新登录",
  "it asks for a sign-in (HTTP 401)": "需要登录（HTTP 401）",
  "it has neither a command nor a URL": "既没有命令也没有 URL",
  "leave credentials out of the URL: give them as a header": "不要把凭据写在 URL 里：请放到请求头",
  "leave the password or token out of the address: git signs in with its credential helper or your SSH key": "不要把密码或令牌写在地址里：git 会用凭据助手或 SSH 密钥登录",
  "git isn't installed: install it to import skills from a repository": "未安装 git：从仓库导入技能需要先安装",
  "git transports (…::) aren't accepted: give the https or SSH address": "不接受 git 传输写法（…::）：请给 https 或 SSH 地址",
  "a repository's address can't start with -": "仓库地址不能以 - 开头",
  "imported from an upload: nothing to pull from": "从上传导入：没有可拉取的来源",
  "its source no longer has it": "来源中已经没有它",
  "changed in its source": "来源中已改动",
  "a newer version from its source": "来源中有更新的版本",
  "edited in the library since it was imported (force to overwrite)": "导入后在资料库中改过（强制以覆盖）",
  "no MCP servers found: expected mcpServers, servers, [mcp_servers.*] or a server entry": "没有找到 MCP 服务器：应包含 mcpServers、servers、[mcp_servers.*] 或单个服务器条目",
  "no MCP servers to import": "没有要导入的 MCP 服务器",
  "no skills to import": "没有要导入的技能",
  "no skill found: a skill is a folder with a SKILL.md": "没有找到技能：技能是带 SKILL.md 的文件夹",
  "no repository address": "没有仓库地址",
  "nothing imported to update": "没有可更新的导入项",
  "the config is empty": "配置为空",
  "not a server entry": "不是服务器条目",
  "SKILL.md has no description: agents choose a skill by it": "SKILL.md 没有描述：Agent 靠描述选择技能",
  "SKILL.md has no front matter (--- name, description ---)": "SKILL.md 没有前置信息（--- name, description ---）",
  "SKILL.md's description is longer than 1024 characters": "SKILL.md 的描述超过 1024 个字符",
  "SKILL.md's front matter isn't closed with ---": "SKILL.md 的前置信息没有用 --- 结束",
  "script lost its exec bit": "脚本丢失了可执行权限",
  "left out the link": "略过了链接",
};

const patterns: [RegExp, string][] = [
  [/^env (\S+): moved out of the config; set (\S+) in your environment$/, "环境变量 $1：已移出配置；请在环境中设置 $2"],
  [/^header (\S+): moved out of the config; set (\S+) in your environment$/, "请求头 $1：已移出配置；请在环境中设置 $2"],
  [/^downloads and runs the npm package (.+)$/, "下载并运行 npm 包 $1"],
  [/^downloads and runs the Python package (.+)$/, "下载并运行 Python 包 $1"],
  [/^its folder is "(.+)": imported as "(.+)", the name SKILL\.md gives$/, "文件夹名是 “$1”：按 SKILL.md 中的名字导入为 “$2”"],
  [/^(\d+) more findings not listed$/, "另有 $1 处发现未列出"],
  [/^left out the link (.+)$/, "略过了链接 $1"],
  [/^left out the special file (.+)$/, "略过了特殊文件 $1"],
  [/^the source runs it in (.+)$/, "来源在 $1 中运行它"],
  [/^another server by this name comes from (.+)$/, "另一个同名服务器来自 $1"],
  [/^another skill by this name comes from (.+)$/, "另一个同名技能来自 $1"],
  [/^the same server is also in (.+)$/, "同一服务器也在 $1 中"],
  [/^the same skill also comes from (.+)$/, "同一技能也来自 $1"],
  [/^the library has it as (.+)$/, "资料库中名为 $1"],
  [/^the library has the same files as (.+)$/, "资料库中已有相同文件：$1"],
  [/^it asks for a sign-in \(HTTP (\d+)\)$/, "需要登录（HTTP $1）"],
  [/^didn't answer as an MCP server \(HTTP (\d+)\): check the URL$/, "没有以 MCP 服务器的方式应答（HTTP $1）：请检查 URL"],
  [/^couldn't reach it \((.+)\)$/, "无法连接（$1）"],
  [/^its source no longer has it[:(] ?(.+?)\)?$/, "来源中已经没有它：$1"],
  [/^unknown agent "(.+)", or it has no skills folder$/, "未知 Agent “$1”，或它没有技能文件夹"],
  [/^unknown agent "(.+)"$/, "未知 Agent “$1”"],
  [/^the source has no folder "(.+)"$/, "来源中没有文件夹 “$1”"],
  [/^no MCP server "(.+)" in the library$/, "资料库中没有 MCP 服务器 “$1”"],
  [/^no skill "(.+)" in the library$/, "资料库中没有技能 “$1”"],
  [/^the zip has (\d+) entries, more than (\d+)$/, "zip 有 $1 个条目，超过 $2 个"],
  [/^the zip is larger than (\d+) MiB$/, "zip 大于 $1 MiB"],
  [/^the zip unpacks to more than (\d+) MiB$/, "zip 解压后超过 $1 MiB"],
  [/^the zip's entry "(.+)" points outside its folder: refused$/, "zip 条目 “$1” 指向文件夹之外：已拒绝"],
  [/^more than (\d+) files$/, "超过 $1 个文件"],
  [/^more than (\d+) MiB$/, "超过 $1 MiB"],
  [/^not valid JSON: (.+)$/, "不是有效的 JSON：$1"],
  [/^neither JSON nor TOML: (.+)$/, "既不是 JSON 也不是 TOML：$1"],
  [/^not a zip: (.+)$/, "不是 zip 文件：$1"],
  [/^TOML line (\d+): (.+)$/, "TOML 第 $1 行：$2"],
  [/^a secret was written:\n([\s\S]+)$/, "配置中写有密钥：\n$1"],
];

export function agentdText(s: string): string {
  if (language() !== "zh" || !s) return s;
  const k = s.trim();
  if (exact[k]) return exact[k];
  for (const [re, zh] of patterns) if (re.test(k)) return k.replace(re, zh);
  return s;
}
