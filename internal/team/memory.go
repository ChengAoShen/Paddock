package team

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/store"
)

// Project memory lives in <project-repo>/.paddock/MEMORY.md and is kept out
// of git by default via .git/info/exclude.

const projectMemoryRel = ".paddock/MEMORY.md"
const maxProjectMemoryBytes = 256 << 10 // 256 KB

// ProjectMemoryResult is the JSON payload for GET/PUT /v1/projects/{id}/memory.
type ProjectMemoryResult struct {
	ProjectID string    `json:"project_id"`
	Path      string    `json:"path"`
	Content   string    `json:"content"`
	Updated   time.Time `json:"updated,omitzero"`
}

func (h *Hub) projectMemoryPath(projectID string) (repo, memPath string, err error) {
	p, err := h.db.ProjectByID(projectID)
	if err != nil {
		return "", "", NotFound(err)
	}
	repo = strings.TrimSpace(p.Repo)
	if repo == "" {
		return "", "", errors.New("project has no local repository path")
	}
	cleanRepo := filepath.Clean(repo)
	memPath = filepath.Join(cleanRepo, projectMemoryRel)
	return cleanRepo, memPath, nil
}

// ProjectMemory reads <repo>/.paddock/MEMORY.md (returning empty content when
// not yet created).
func (h *Hub) ProjectMemory(projectID string) (ProjectMemoryResult, error) {
	_, memPath, err := h.projectMemoryPath(projectID)
	if err != nil {
		return ProjectMemoryResult{}, err
	}
	res := ProjectMemoryResult{ProjectID: projectID, Path: memPath}
	fi, err := os.Stat(memPath)
	if errors.Is(err, os.ErrNotExist) {
		return res, nil
	}
	if err != nil {
		return ProjectMemoryResult{}, err
	}
	b, err := os.ReadFile(memPath)
	if err != nil {
		return ProjectMemoryResult{}, err
	}
	res.Content = string(b)
	res.Updated = fi.ModTime().UTC()
	return res, nil
}

// SaveProjectMemory writes <repo>/.paddock/MEMORY.md and adds it to
// .git/info/exclude (when repo has a .git directory) so project notes stay
// out of git by default.
func (h *Hub) SaveProjectMemory(projectID, content string) (ProjectMemoryResult, error) {
	if len(content) > maxProjectMemoryBytes {
		return ProjectMemoryResult{}, errors.New("project memory exceeds 256 KB limit")
	}
	repo, memPath, err := h.projectMemoryPath(projectID)
	if err != nil {
		return ProjectMemoryResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(memPath), 0o755); err != nil {
		return ProjectMemoryResult{}, err
	}
	if err := os.WriteFile(memPath, []byte(content), 0o644); err != nil {
		return ProjectMemoryResult{}, err
	}
	ensureGitExclude(repo, projectMemoryRel)
	return h.ProjectMemory(projectID)
}

func ensureGitExclude(repo, entry string) {
	gitInfo := filepath.Join(repo, ".git", "info")
	fi, err := os.Stat(filepath.Join(repo, ".git"))
	if err != nil || !fi.IsDir() {
		return
	}
	if err := os.MkdirAll(gitInfo, 0o755); err != nil {
		return
	}
	exclPath := filepath.Join(gitInfo, "exclude")
	b, _ := os.ReadFile(exclPath)
	for _, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) == entry {
			return
		}
	}
	prefix := ""
	if len(b) > 0 && b[len(b)-1] != '\n' {
		prefix = "\n"
	}
	_ = os.WriteFile(exclPath, append(b, []byte(prefix+entry+"\n")...), 0o644)
}

func (h *Hub) memoryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/projects/{id}/memory", func(w http.ResponseWriter, r *http.Request) {
		res, err := h.ProjectMemory(r.PathValue("id"))
		Reply(w, res, err)
	})
	mux.HandleFunc("PUT /v1/projects/{id}/memory", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Content string `json:"content"`
		}
		if !Decode(w, r, &req) {
			return
		}
		res, err := h.SaveProjectMemory(r.PathValue("id"), req.Content)
		Reply(w, res, err)
	})
}

func (h *Hub) eventRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/events", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var f store.DeadlineFilter
		f.ProjectID = q.Get("project")
		f.Status = q.Get("status")
		if from := q.Get("from"); from != "" {
			f.From, _ = time.Parse(time.RFC3339, from)
		}
		if to := q.Get("to"); to != "" {
			f.To, _ = time.Parse(time.RFC3339, to)
		}
		list, err := h.db.Deadlines(f)
		Reply(w, list, err)
	})
	mux.HandleFunc("POST /v1/events", func(w http.ResponseWriter, r *http.Request) {
		var ev store.Deadline
		if !Decode(w, r, &ev) {
			return
		}
		created, err := h.db.CreateDeadline(ev)
		Reply(w, created, err)
	})
	mux.HandleFunc("PATCH /v1/events/{id}", func(w http.ResponseWriter, r *http.Request) {
		var patch struct {
			Title           *string    `json:"title"`
			Description     *string    `json:"description"`
			DeliverableSpec *string    `json:"deliverable_spec"`
			Materials       *[]string  `json:"materials"`
			StartPolicy     *string    `json:"start_policy"`
			DeadlineAt      *time.Time `json:"deadline_at"`
			BufferMinutes   *int       `json:"buffer_minutes"`
			Status          *string    `json:"status"`
			RiskReason      *string    `json:"risk_reason"`
			AutoApprove     *bool      `json:"auto_approve"`
			TargetDevice    *string    `json:"target_device"`
			ProjectID       *string    `json:"project_id"`
			SessionID       *string    `json:"session_id"`
		}
		if !Decode(w, r, &patch) {
			return
		}
		ev, err := h.db.UpdateDeadline(r.PathValue("id"), func(e *store.Deadline) {
			if patch.ProjectID != nil {
				e.ProjectID = *patch.ProjectID
			}
			if patch.SessionID != nil {
				e.SessionID = *patch.SessionID
			}
			// A failed event given a new time or target waits to fire again.
			if e.Status == store.DeadlineFailed && patch.Status == nil && (patch.DeadlineAt != nil || patch.SessionID != nil || patch.StartPolicy != nil) {
				e.Status, e.Error = store.DeadlinePending, ""
			}
			if patch.Title != nil {
				e.Title = *patch.Title
			}
			if patch.Description != nil {
				e.Description = *patch.Description
			}
			if patch.DeliverableSpec != nil {
				e.DeliverableSpec = *patch.DeliverableSpec
			}
			if patch.Materials != nil {
				e.Materials = *patch.Materials
			}
			if patch.StartPolicy != nil {
				e.StartPolicy = *patch.StartPolicy
			}
			if patch.DeadlineAt != nil {
				e.DeadlineAt = *patch.DeadlineAt
			}
			if patch.BufferMinutes != nil {
				e.BufferMinutes = *patch.BufferMinutes
			}
			if patch.Status != nil {
				e.Status = *patch.Status
			}
			if patch.RiskReason != nil {
				e.RiskReason = *patch.RiskReason
			}
			if patch.AutoApprove != nil {
				e.AutoApprove = *patch.AutoApprove
			}
			if patch.TargetDevice != nil {
				e.TargetDevice = *patch.TargetDevice
			}
		})
		Reply(w, ev, NotFound(err))
	})
	mux.HandleFunc("DELETE /v1/events/{id}", func(w http.ResponseWriter, r *http.Request) {
		err := h.db.DeleteDeadline(r.PathValue("id"))
		if err != nil {
			Reply(w, nil, NotFound(err))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("PATCH /v1/deliverables/{id}/event", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			EventID string `json:"event_id"`
		}
		if !Decode(w, r, &req) {
			return
		}
		err := h.db.SetDeliverableDeadline(r.PathValue("id"), req.EventID)
		Reply(w, map[string]string{"id": r.PathValue("id"), "event_id": req.EventID}, NotFound(err))
	})
}
