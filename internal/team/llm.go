package team

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/llm"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// llm calls models through the gateway (internal/llm) with the Hub's
// options.
func (h *Hub) llm() *llm.Client {
	return &llm.Client{Gateway: h.opts.Gateway, HTTP: h.opts.HTTP,
		CheapModel: h.opts.CheapModel, VisionModel: h.opts.VisionModel, ImageModel: h.opts.ImageModel}
}

// Model is the gateway's Model for a purpose: "cheap", "vision" or "image".
func (h *Hub) Model(purpose string) string { return h.llm().Model(purpose) }

// Complete asks a model through the gateway.
func (h *Hub) Complete(ctx context.Context, model, system, user string, img *llm.Image) (string, error) {
	return h.llm().Complete(ctx, model, system, user, img)
}

func Truncate(s string, n int) string { return llm.Truncate(s, n) }

// generateImage uses the Responses API's image_generation tool through
// the gateway (ChatGPT / Codex subscriptions serve it), saves the PNG in
// the session's directory and presents it.
func (h *Hub) generateImage(ctx context.Context, me store.Session, prompt, size, path string) (mcpbus.Result, error) {
	if strings.TrimSpace(prompt) == "" {
		return mcpbus.Errorf("give a prompt"), nil
	}
	if h.opts.Gateway == "" {
		return mcpbus.Errorf("image generation needs Paddock's gateway"), nil
	}
	model := h.Model("image")
	if model == "" {
		return mcpbus.Errorf("no image-capable subscription in the pool (add a ChatGPT/Codex login or an OpenAI key to the gateway)"), nil
	}
	img, revised, err := h.llm().GenerateImage(ctx, model, prompt, size)
	var fail *llm.Failure
	if errors.As(err, &fail) {
		return mcpbus.Errorf("%s", fail.Msg), nil
	}
	if err != nil {
		return mcpbus.Result{}, err
	}
	data, err := base64.StdEncoding.DecodeString(img)
	if err != nil {
		return mcpbus.Errorf("image data: %v", err), nil
	}
	if path == "" {
		path = filepath.Join(".paddock", "images", fmt.Sprintf("image-%d.png", time.Now().Unix()))
	}
	var full string
	if remote(me) {
		// Written on the session's machine, through its agentd.
		if err := h.m.WriteFile(me.ID, path, data); err != nil {
			return mcpbus.Errorf("%s: %v", path, err), nil
		}
		full = path
		if !filepath.IsAbs(full) {
			full = filepath.Join(me.Dir, path)
		}
	} else {
		if full, err = acp.Confine(me.Dir, path); err != nil {
			return mcpbus.Errorf("%s: %v", path, err), nil
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return mcpbus.Result{}, err
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			return mcpbus.Result{}, err
		}
	}
	d, err := h.dlv.deliverFile(me, full, FirstLine(prompt, 60), "image")
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	rel := full
	if root, err := filepath.EvalSymlinks(me.Dir); err == nil {
		if r, err := filepath.Rel(root, full); err == nil {
			rel = r
		}
	}
	text := fmt.Sprintf("Saved %s (%d bytes, model %s); presented as deliverable %s.", rel, len(data), model, d.ID)
	if revised != "" {
		text += "\nRevised prompt: " + revised
	}
	r := mcpbus.Text(text)
	if len(data) < 4<<20 {
		r.Content = append(r.Content, mcpbus.Content{Type: "image", Data: img, MimeType: "image/png"})
	}
	return r, nil
}

func (h *Hub) vision(ctx context.Context, me store.Session, image, question string) (mcpbus.Result, error) {
	if image == "" || question == "" {
		return mcpbus.Errorf("give an image and a question"), nil
	}
	data, mt, url, err := h.imageArg(me, image)
	if err != nil {
		return mcpbus.Errorf("image: %v", err), nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	ans, err := h.Complete(ctx, h.Model("vision"), "Answer questions about the image precisely and concisely.", question, &llm.Image{Data: data, Mime: mt, URL: url})
	if err != nil {
		return mcpbus.Errorf("vision: %v", err), nil
	}
	return mcpbus.Text(ans), nil
}
