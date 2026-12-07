package main

import (
	"context"

	"paddock/app/client"
)

// Workflows beyond a one-off team (CONCEPTS.md §2.2): loops, implement +
// review loops, pipelines, schedules, triggers and watches. The mock source
// has them; the Hub's workflow engine (internal/workflow, docs/PLAN.md) is
// coming, so until then a live source says they are not supported.

func (p *Paddock) workflows() (client.Workflows, bool) {
	w, ok := p.source().(client.Workflows)
	return w, ok
}

// StartWorkflow starts a workflow: a team once, a loop, a pipeline, or a
// schedule, trigger or watch that starts runs of its own.
func (p *Paddock) StartWorkflow(ctx context.Context, spec client.WorkflowSpec) (*client.WorkflowInfo, error) {
	if w, ok := p.workflows(); ok {
		return w.StartWorkflow(ctx, spec)
	}
	switch spec.Kind {
	case "", client.WorkflowSingle, client.WorkflowLeadWorkers, client.WorkflowVersions:
		tmpl := map[string]string{client.WorkflowLeadWorkers: "lead-workers", client.WorkflowVersions: "variants"}[spec.Kind]
		if tmpl == "" {
			tmpl = "solo"
		}
		t, err := p.source().CreateTask(ctx, client.NewTask{Title: spec.Title, Prompt: spec.Prompt, Images: spec.Images, ProjectPath: spec.ProjectPath,
			Branch: spec.Branch, Template: tmpl, Members: spec.Members, Permission: spec.Permission})
		if err != nil {
			return nil, err
		}
		return &client.WorkflowInfo{ID: "wf-" + t.ID, Kind: spec.Kind, ProjectID: t.ProjectID, Title: t.Title, Status: t.Status, TaskID: t.ID, Created: t.Created}, nil
	}
	return nil, client.ErrUnsupported
}

// Workflows lists the schedules, triggers, watches and loops.
func (p *Paddock) Workflows(ctx context.Context) ([]client.WorkflowInfo, error) {
	if w, ok := p.workflows(); ok {
		return w.Workflows(ctx)
	}
	return nil, nil
}

// PauseWorkflow pauses a workflow (no new runs) or resumes it.
func (p *Paddock) PauseWorkflow(ctx context.Context, id string, paused bool) error {
	if w, ok := p.workflows(); ok {
		return w.Pause(ctx, id, paused)
	}
	return client.ErrUnsupported
}

// RunWorkflowNow starts a workflow's run now.
func (p *Paddock) RunWorkflowNow(ctx context.Context, id string) error {
	if w, ok := p.workflows(); ok {
		return w.RunNow(ctx, id)
	}
	return client.ErrUnsupported
}

// DisableWorkflow turns a workflow off or back on.
func (p *Paddock) DisableWorkflow(ctx context.Context, id string, disabled bool) error {
	if w, ok := p.workflows(); ok {
		return w.Disable(ctx, id, disabled)
	}
	return client.ErrUnsupported
}
