# Orca 对照：分支、工作目录、多 Agent（0.0.20）

owner："各种分支多agent管理多看orca"。工作目录生命周期（归档/删除/钉住/规则/不删条件/预览/记录/`.worktreeinclude`）第 1 批已照 Orca 做完（`internal/team/wtlife.go`），本次没有重做。

## Orca 怎么做
- **命名**：名字来源顺序是 用户填的名字 → `pr-<n>`/`issue-<n>` → 提示词的 slug → 仓库内唯一的备用名（海洋生物名）→ `workspace`。slug 的做法：折叠拉丁重音、小写、非 `[a-z0-9._-]` 变 `-`，最长 48；中文或 emoji 清空后走备用名（`src/shared/workspace/naming/workspace-name.ts`、`lib/workspace/creation/new-workspace.ts`）。
- **分支**：可设置的前缀加工作区名；撞名时加 `-2`、`-3`…，最多 100 次；有"退役名"登记（`main/workspaces/creation/worktree-create-candidates.ts`）。
- **多 Agent**：协调者把任务派给子 Agent，并行时每个子 Agent 自己的工作区和分支，"so parallel implementation stays reviewable"；派发前查基线是否过旧（`runtime/orchestration/coordinator/dispatch/*`）。
- **列表**：侧栏工作区卡片，显示分支、PR 状态、改动、Agent 状态，有悬停详情，可拖动排序（`sidebar/workspace-card/*`）。
- **清理**：删除时默认保留分支并弹提示；批量删除有复核框；还有子进程在跑的拒绝删（`sidebar/workspace-actions/deletion/*`）。
- **初始化**：建工作区后跑 `orca.yaml` 里的 setup，需要先批准。

## Paddock 现在怎么做
- **分支** `paddock/<slug>-<短 id>`（`internal/worktree/naming.go`）：取标题或第一条消息，只留 ASCII，最长 40；中文退回短 id；撞名用完整 id；文件夹仍是会话 id，老分支不动。
- **多版本**：每个版本一个工作目录和分支（原有）。新增并排比较和「保留这个」：合并进组长分支，其他版本归档，分支和对话都保留；会丢东西或有冲突就拒绝、什么都不改（`internal/team/versions.go`，界面 `app/nui/versionsheet.go`）。
- **项目 ⋯ › 工作目录…**：Paddock 和 Claude Code 的工作目录全部列出，带状态、分支、↑↓、未提交数，可打开/归档/删除/钉住（`internal/team/projwt.go`，`app/nui/projectsheet.go`）。
- **初始化命令**：在同一个 Sheet 里编辑，并显示上次运行（上次运行只存在 Hub 内存里，Hub 重启后要等下一次运行才有）。

## 故意没照搬的
- **海洋生物备用名、`-2` 后缀、退役名登记**：分支名带会话短 id，本来就唯一，也能从分支直接找回对话。
- **可设置的分支前缀**：自动合并、推送、取回的安全检查只认 `paddock/` 前缀。
- **文件夹按名字命名**：重建、清理规则、Claude Code 的区分都按路径识别，改名风险大。
- **PR 状态、拖动排序、侧栏卡片**：侧栏已定为 项目→任务→成员 的树（SPEC §1），列表放进项目 Sheet。
- **setup 先批准**：命令由人在 Paddock 里填写，不从仓库文件读取。
- **基线过旧检查**：各版本出自同一个组长快照，保留前先用 `git merge-tree` 查冲突。
- **事后用 AI 改分支名**：会打断正在这个分支上工作的 Agent。
