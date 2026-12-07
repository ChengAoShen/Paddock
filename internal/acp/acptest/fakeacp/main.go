// Command fakeacp is acptest's scripted ACP agent as a program of its own,
// for trying the whole app (new task, board, approvals, deliverables)
// without a real agent or account: add it to agents.json as any ACP agent.
// "work" as the prompt streams, asks a permission, writes hello.txt and runs
// a command; see package acptest for the rest.
package main

import "paddock/internal/acp/acptest"

func main() { acptest.Main() }
