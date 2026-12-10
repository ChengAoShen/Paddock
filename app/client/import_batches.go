package client

import (
	"context"
	"strings"
	"time"
)

// ImportBatchSize is how many conversations one import request carries.
// One request for a hundred of them read every history file in turn and
// outlasted the connection's wait ("network problem"); a few at a time each
// answer in seconds, and what is imported stays imported if a later batch
// fails.
const ImportBatchSize = 10

// ImportProgress is told after each batch how many of the total chosen
// conversations have been dealt with.
type ImportProgress func(done, total int)

// BatchImporter is a source that imports in batches and tells its
// progress; the import dialog uses it where there is one, else Import.
type BatchImporter interface {
	// ImportBatched imports ids a batch at a time. On a failure it returns
	// the sessions made so far with the error (an *ImportStopped), never
	// dropping them.
	ImportBatched(ctx context.Context, ids []string, progress ImportProgress) ([]string, error)
}

// ImportStopped is an import that ended before all were done: Done of
// Total were dealt with (Imported made new conversations), then Err.
type ImportStopped struct {
	Done, Total, Imported int
	Err                   error
}

func (e *ImportStopped) Error() string { return e.Err.Error() }
func (e *ImportStopped) Unwrap() error { return e.Err }

// importInBatches runs one over ids in batches of size, telling progress
// after each. A batch that fails stops the import, keeping what the batches
// before it made; one that only had problems (a history no longer there) is
// noted and the rest go on. If nothing was imported and there were
// problems, they are the error.
func importInBatches(ctx context.Context, ids []string, size int, progress ImportProgress,
	one func(ctx context.Context, batch []string) (sessions []string, problems []string, err error)) ([]string, error) {
	if size <= 0 {
		size = ImportBatchSize
	}
	var out, problems []string
	total := len(ids)
	for done := 0; done < total; {
		if err := ctx.Err(); err != nil {
			return out, &ImportStopped{Done: done, Total: total, Imported: len(out), Err: err}
		}
		end := min(done+size, total)
		got, probs, err := one(ctx, ids[done:end])
		out = append(out, got...)
		if err != nil {
			return out, &ImportStopped{Done: done, Total: total, Imported: len(out), Err: err}
		}
		problems = append(problems, probs...)
		done = end
		if progress != nil {
			progress(done, total)
		}
	}
	if len(out) == 0 && len(problems) > 0 {
		return nil, &importError{strings.Join(problems, "; ")}
	}
	return out, nil
}

// importBatchWait is how long one batch may take to be answered.
const importBatchWait = 90 * time.Second
