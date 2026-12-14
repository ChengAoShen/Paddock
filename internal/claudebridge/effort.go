package claudebridge

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// A turn the agent asks at another effort goes on in its run, the run told
// the level first (magpie's setEffort, setTUIEffort): it asks the next
// turn at it in output_config alone, the conversation it wrote to the
// cache untouched, where a run started anew is told it all in one message.
// A turn asking no effort (Claude Code's own) goes on only in a run started
// at none, its tap told none again: Claude Code's own level can't be asked
// in place of another, and a -p run is never told it. An interactive run
// whose Claude Code loads no tap can't be told any level.

// takesEffort says whether r can go on at effort e; r.mu is held.
func (r *run) takesEffort(e string) bool {
	if r.effort == e {
		return true
	}
	if tp, ok := r.proc.(*tuiProc); ok {
		return tp.streaming && tp.tap != nil && tp.tap.guard != "" && (e != "" || r.ownEffort == "")
	}
	return e != ""
}

// setEffort has r's next turn think at e: a -p run by a control request
// (apply_flag_settings, as Claude Code's SDK changes it), an interactive
// one by its tap's guard file.
func (r *run) setEffort(e string) error {
	r.mu.Lock()
	same := r.effort == e
	r.mu.Unlock()
	if same {
		return nil
	}
	var err error
	if tp, ok := r.proc.(*tuiProc); ok {
		if tp.tap == nil || tp.tap.guard == "" {
			return errors.New("its Claude Code has no tap to ask another effort")
		}
		err = writeGuard(tp.tap.guard, e)
	} else {
		line, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": "effort-" + randomToken()[:12],
			"request": map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"effortLevel": e}}})
		_, err = r.proc.Write(append(line, '\n'))
	}
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.effort = e
	r.mu.Unlock()
	return nil
}

// writeGuard replaces the guard file whole: the tap reads it as Claude
// Code makes a request, never half written.
func writeGuard(path, effort string) error {
	b, _ := json.Marshal(map[string]string{"effort": effort})
	f, err := os.CreateTemp(filepath.Dir(path), "guard-*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}
