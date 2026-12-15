package client

import (
	"context"
	"path"
	"strings"
)

// DeliverableEdit changes what Paddock shows of a deliverable; nil fields
// stay. Neither renames nor deletes the file.
type DeliverableEdit struct {
	// Title is the name shown in Paddock ("" goes back to the agent's).
	Title *string
	// Hidden removes it from the list, or puts it back.
	Hidden *bool
}

// typeExt groups file extensions as the Hub does (store.TypeOf), for
// deliverables that come without a type (the sample).
var typeExt = map[string]string{}

func init() {
	for t, exts := range map[string]string{
		"doc":   "md markdown pdf txt text rtf doc docx odt pages ppt pptx key odp rst tex adoc org epub",
		"data":  "csv tsv xls xlsx ods numbers json jsonl ndjson parquet sqlite db arrow avro",
		"image": "png jpg jpeg gif webp svg bmp tif tiff heic ico avif",
		"web":   "html htm xhtml",
	} {
		for _, e := range strings.Fields(exts) {
			typeExt["."+e] = t
		}
	}
}

// DeliverableType is a deliverable's group for the page's filter: doc |
// code | image | data | web | other.
func DeliverableType(d Deliverable) string {
	if d.Type != "" {
		return d.Type
	}
	switch d.Kind {
	case "image":
		return "image"
	case "html", "url":
		return "web"
	case "diff":
		return "code"
	case "pdf", "markdown":
		return "doc"
	}
	if t := typeExt[strings.ToLower(path.Ext(d.Path))]; t != "" {
		return t
	}
	if d.Kind == "code" {
		return "code"
	}
	return "other"
}

func (l *Live) EditDeliverable(ctx context.Context, id string, e DeliverableEdit) error {
	err := oldHub(l.agentd.EditDeliverable(ctx, id, e))
	l.notify(Change{Kind: "workspace"})
	return err
}
