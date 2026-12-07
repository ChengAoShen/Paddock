package main

import (
	"context"

	"paddock/app/client"
)

// Importing MCP servers and skills into the library (CONCEPTS.md §4,
// Library). Every import is a plan first: PreviewImport is the dry run the
// pages show, ImportLibrary takes the names picked, SyncLibrary gives the
// library to the agents. A live source goes through agentd's Library API
// (docs/PLAN.md); the mock answers in the same shapes.

func (p *Paddock) importer() (client.LibraryImporter, error) {
	if li, ok := p.source().(client.LibraryImporter); ok {
		return li, nil
	}
	return nil, client.ErrUnsupported
}

// ImportSources lists where the Hub's agents keep MCP servers and skills.
func (p *Paddock) ImportSources(ctx context.Context, project string) (*client.ImportLocations, error) {
	li, err := p.importer()
	if err != nil {
		return nil, err
	}
	return li.ImportSources(ctx, project)
}

// PreviewImport plans an import and writes nothing.
func (p *Paddock) PreviewImport(ctx context.Context, src client.ImportSource, o client.ImportOptions) (*client.ImportPlan, error) {
	li, err := p.importer()
	if err != nil {
		return nil, err
	}
	return li.PreviewImport(ctx, src, o)
}

// ImportLibrary imports what o.Only names from src.
func (p *Paddock) ImportLibrary(ctx context.Context, src client.ImportSource, o client.ImportOptions) (*client.ImportPlan, error) {
	li, err := p.importer()
	if err != nil {
		return nil, err
	}
	return li.ImportLibrary(ctx, src, o)
}

// SyncLibrary gives the library to the agents (every one present when
// agents is empty).
func (p *Paddock) SyncLibrary(ctx context.Context, dryRun bool, agents []string) (*client.SyncReport, error) {
	li, err := p.importer()
	if err != nil {
		return nil, err
	}
	return li.SyncLibrary(ctx, dryRun, agents)
}
