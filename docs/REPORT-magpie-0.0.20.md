# Gateway, routing and pool vs magpie (0.0.20)

Magpie was read at `c9e5f8c` (2026-12-14) and not modified. I started from the 0.0.10 audit (`release/research/MAGPIE-AUDIT-0.0.10.md`); its 18 fixes are already in Paddock. All checks ran against httptest fakes; no real account was used.

**Files changed:**
- `internal/pool/pool.go`, `internal/pool/refusal.go` (new)
- `internal/gateway/attempt.go`, `route.go`, `difficulty.go`, `allowance.go`, `groups.go`
- `app/client/routing.go`, `app/nui/pages/routing/porting.go`, `app/nui/zh_native_resources.go`

## Table

M = magpie `internal/gateway`; P = Paddock `internal/`.

| # | Item | Magpie | Paddock before | Same? | Action |
|---|---|---|---|---|---|
| 1 | Account order | per-provider routing (`weigh`) | strategies smart/order/rotate/usage/pace/cheap | same idea, different shape | none |
| 2 | Pause | paused login is skipped while another is on; 503 says why (`pausedError`); timed `OffUntil` | paused account left out of the plan; all paused gives a 503 naming the group, the accounts and the Quotas page | same | none (no timed pause) |
| 3 | Priority | login order | first/normal/last within one target, after the strategy; stickiness still wins | same in effect | none |
| 4 | Stickiness | affinity per vendor cache TTL, saved on disk | 1 h in memory; gives way to resting, spent, ≥98 % and group thresholds | close | none |
| 5 | 429 with no time given | 1 min doubling to 30; count kept while still resting; forgotten 30 min after the rest ends | doubled on every failure, even when a resting account was asked again | **no** | **fixed** |
| 6 | 429 with a time given | vendor's time up to 1 h, never shorter than the current step | could be as short as 1 s | **no** | **fixed** |
| 7 | Reset headers | float Retry-After(-Ms) or date; any `*ratelimit*reset*` header (RFC3339, "6m0s", epoch); unified-* only when rejected | integer Retry-After, date, unified epoch only | **no** | **fixed** (`resetFrom`) |
| 8 | Quota (window spent) | said reset, else the full window's reset, else 15 min; up to 8 days | same | same | none |
| 9 | Out of credit | plan: 30 min; API key: 30m→2h→8h→24h→3d→7d; "try again soon" stays at 30 min | the ladder never climbed (streak cleared after 30 min), so flat 30 min | **no** | **fixed** |
| 10 | Overloaded (529, 5xx "overloaded", "high demand") | only that model rests on the account: 30 s doubling to 10 min, ±20 %, Retry-After up to 10 min | whole account rested 30–60 s | **no** | **fixed**: per-model rest (`RestFor`/`RestingFor`) used by the plan, dry run, sticky check and allowance hold |
| 11 | Other 5xx | 1 min doubling to 10 min, count kept while resting | 30 s doubling to 60 s | **no** | **fixed** |
| 12 | No reply (EOF, reset, TLS, dial) | nobody rests; same account asked again after 1 s; the provider's other accounts are skipped | account rested 30 s, then every account in turn | **no** | **fixed** |
| 13 | Token refresh host not reached | treated as no reply, no rest | 5 min "sign-in" rest | **no** | **fixed** |
| 14–16 | 401 / 403 region / 400 credit words | as in the 0.0.10 audit | same since 0.0.10 | same | none |
| 17 | Error in a stream before content | status read from its words (`streamStatus`) | everything except overflow treated as a 429 | **no** | **fixed**: `pool.StreamStatus`; an invalid request goes back to the agent and nobody rests |
| 18 | Relayed stream cut after content | agent gets an error event | stream just ended; logged 200, account marked good | **no** | **fixed** for Anthropic and Responses relays (Chat may end without `[DONE]`) |
| 19 | Final 429 after every account refused | carries the known reset | no Retry-After | **no** | **fixed** |
| 20–22 | Far reset, quota windows per model, Codex credits | — | ported in 0.0.10 | same | none |
| 23 | Translation between formats | — | 0.0.10 port | mostly same | none this pass |
| 24 | Compaction routing | stays on the model asked (`codexCompactTo`) | counted as background, so light tier, no stickiness, and sent to the titles group | **no** | **fixed** |
| 25 | Transport | 10 min header wait, HTTP/2 health ping (`calm.go`) | 5 min header wait, no ping | no | **not changed** (needs magpie's HTTP/2 connection pool) |
| 26 | Claude bridge | room 2 min, run 30 min | own room/queue, 503 with Retry-After 30 when busy | different design | none |
| 27–28 | Usage accounting, client cancel | — | — | same | none |

## Routing features kept, and where they differ from magpie

- **Thresholds:** kept. `FailStreak` is now a separate count of failures of any kind in a row; the rest ladder's step is tracked per kind, as magpie does.
  - Unlike magpie, an overload counts toward a group's "switch after N errors".
  - A "no reply" failure does not count.
- **默认给谁用:** kept. The only change is that compactions are no longer treated as titles.
- **最便宜:** unchanged.
- **Candidates as model + account:** routing unchanged.

## Reviewer gaps

1. **Compactions no longer go to the 标题摘要 group.** They route like the conversation's own turns: same group, tier rules, sticky account and prompt cache. This covers `compaction_trigger`, Codex's checkpoint prompt and Claude Code's `/compact` prompt.
2. **Import with accounts not on this machine:** those candidates are dropped and listed in the preview under `no_account`. The UI shows "Candidates left out: their account is not on this machine" / "这些候选不导入：账号不在这台机器上". A group left with no candidates is "Left out" as before, and the rest imports.

## Tests added (each covers one change; not re-run against the old code)

- pool: `TestCreditLadderClimbsForKeys`, `TestServerFailureLadder`, `TestOverloadRestsTheModel`, `TestRateRestHasAFloor`, `TestResetHeaders`, `TestStreamStatus`, `TestOverloaded`
- gateway: `TestCompactionGoesWithItsConversation`, `TestImportDropsCandidatesOfAbsentAccounts`, `TestUnreachedRestsNobody`, `TestOverloadRestsTheModelOnly`, `TestRelayedCutIsTold`
- `difficulty_test.go`: the Codex compaction case is now expected to be standard tier, not light.

---

**Done:**
- Item-by-item comparison of the areas you listed.
- Ported magpie's handling of:
  - rate limits: the ladder step stays the same while still resting, and a said time is never shorter than the step
  - reset headers
  - the credit ladder for API keys
  - overloads: per-model rest
  - 5xx: 1 to 10 min
  - no-reply failures: nobody rests
  - errors inside a stream
  - relayed streams cut after content
  - the final 429's Retry-After
- Compaction routing fix.
- Import fix, with its zh entry.
- TODO rows updated.

**Not done:**
- **The report file:** the harness blocked the write; the content is above.
- **HTTP/2 health ping and idle-stream timeout:** needs magpie's own HTTP/2 connection pool, which is too large and risky for this batch.
- **Timed pause:** a feature magpie has, not a bug in Paddock.
- **Overload rests are not saved across a Hub restart.**
- **The 0.0.10 audit's remaining provider risks** (Codex models per account, Copilot premium, xAI, Kimi, DeepSeek) are unchanged.
- **Claude bridge:** compared only briefly, not audited in depth.
- **Not run in the real app:** no dev.sh check against a temp Hub.
## 复查后追加（89860792）
- 402 带 Retry-After 时一律休 30 分钟；重置时间已过不再算负数。
- 毫秒时间戳的重置头按毫秒读。
- Responses 流以 response.done 结束不再算截断。
- Chat 流中途断开后补发 [DONE]。
