package claudebridge

// runCost is the memory one run's Claude Code process holds: measured on a
// Mac (Claude Code 2.x, December 2026) at 160-470 MB resident, about 320 MB
// on average.
const runCost = 320 << 20

// A run waiting between its agent's tool calls is the normal state of
// every working conversation, so N conversations working at once need about
// N places: the cap is what the machine's memory holds, not a fixed few.
const (
	minRuns = 4
	maxRuns = 64
)

// DefaultMaxRuns is the most Claude Code processes the bridge runs at once
// when Options.MaxRuns (config max_runs) doesn't say: from physical memory.
func DefaultMaxRuns() int { return maxRunsFor(physicalMemory()) }

// maxRunsFor: half of physical memory over runCost, within [minRuns, maxRuns]; 8 when memory is unknown.
func maxRunsFor(mem uint64) int {
	if mem == 0 {
		return 8
	}
	return min(max(int(mem/2/runCost), minRuns), maxRuns)
}
