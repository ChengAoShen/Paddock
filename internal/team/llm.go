package team

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// Models used through the gateway. Options and the environment
// (PADDOCK_CHEAP_MODEL, PADDOCK_ASK_MODEL, PADDOCK_VISION_MODEL,
// PADDOCK_IMAGE_MODEL) pick them; otherwise one is chosen from the
// gateway's model list by name.
var modelHints = map[string][]string{
	"cheap":  {"haiku", "mini", "luna", "flash", "lite", "nano", "small"},
	"ask":    {"sonnet", "sol", "gpt-5", "gpt-6", "pro", "large"},
	"vision": {"sonnet", "sol", "gpt-5", "gpt-6", "gemini", "vl", "vision"},
	"image":  {"sol", "gpt-5", "gpt-6", "terra", "astra"},
}

func (h *Hub) model(purpose string) string {
	var set string
	switch purpose {
	case "cheap":
		set = firstNonEmpty(h.opts.CheapModel, os.Getenv("PADDOCK_CHEAP_MODEL"))
	case "ask":
		set = firstNonEmpty(h.opts.AskModel, os.Getenv("PADDOCK_ASK_MODEL"))
	case "vision":
		set = firstNonEmpty(h.opts.VisionModel, os.Getenv("PADDOCK_VISION_MODEL"))
	case "image":
		set = firstNonEmpty(h.opts.ImageModel, os.Getenv("PADDOCK_IMAGE_MODEL"))
	}
	if set != "" {
		return set
	}
	models, owners := h.gatewayModels()
	if len(models) == 0 {
		return ""
	}
	candidates := models
	if purpose == "image" {
		// Image generation goes through the Responses image_generation
		// tool: ChatGPT / Codex or OpenAI accounts.
		candidates = nil
		for i, m := range models {
			o := strings.ToLower(owners[i])
			if strings.Contains(o, "codex") || strings.Contains(o, "openai") || strings.Contains(o, "chatgpt") {
				candidates = append(candidates, m)
			}
		}
		if len(candidates) == 0 {
			return ""
		}
	}
	for _, hint := range modelHints[purpose] {
		for _, m := range candidates {
			if strings.Contains(strings.ToLower(m), hint) && !strings.HasPrefix(m, "group/") {
				return m
			}
		}
	}
	return candidates[0]
}

func (h *Hub) gatewayModels() (ids, owners []string) {
	if h.opts.Gateway == "" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(h.opts.Gateway, "/")+"/v1/models", nil)
	res, err := h.opts.HTTP.Do(req)
	if err != nil {
		return nil, nil
	}
	defer res.Body.Close()
	var list struct {
		Data []struct {
			ID      string `json:"id"`
			OwnedBy string `json:"owned_by"`
		} `json:"data"`
	}
	if json.NewDecoder(res.Body).Decode(&list) != nil {
		return nil, nil
	}
	for _, d := range list.Data {
		ids, owners = append(ids, d.ID), append(owners, d.OwnedBy)
	}
	return ids, owners
}

type llmImage struct {
	data []byte
	mime string
	url  string
}

// complete asks a model through the gateway's Anthropic Messages endpoint
// (the gateway translates for whatever account serves it).
func (h *Hub) complete(ctx context.Context, model, system, user string, img *llmImage) (string, error) {
	if h.opts.Gateway == "" {
		return "", errors.New("Paddock's gateway is not configured")
	}
	if model == "" {
		return "", errors.New("no model available through the gateway (is `paddock gateway` running with an account?)")
	}
	content := []map[string]any{}
	if img != nil {
		src := map[string]any{"type": "base64", "media_type": img.mime, "data": base64.StdEncoding.EncodeToString(img.data)}
		if img.url != "" {
			src = map[string]any{"type": "url", "url": img.url}
		}
		content = append(content, map[string]any{"type": "image", "source": src})
	}
	content = append(content, map[string]any{"type": "text", "text": user})
	body := map[string]any{"model": model, "max_tokens": 4096, "stream": false,
		"messages": []any{map[string]any{"role": "user", "content": content}}}
	if system != "" {
		body["system"] = system
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(h.opts.Gateway, "/")+"/v1/messages", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("x-paddock-agent", "paddock-team")
	res, err := h.opts.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("gateway: %w", err)
	}
	defer res.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gateway %s: %s", res.Status, truncate(string(rb), 400))
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(rb, &out); err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, c := range out.Content {
		if c.Type == "text" {
			sb.WriteString(c.Text)
		}
	}
	if sb.Len() == 0 {
		return "", errors.New("the model returned no text")
	}
	return sb.String(), nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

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
	model := h.model("image")
	if model == "" {
		return mcpbus.Errorf("no image-capable subscription in the pool (add a ChatGPT/Codex login or an OpenAI key to the gateway)"), nil
	}
	tool := map[string]any{"type": "image_generation"}
	if size != "" {
		tool["size"] = size
	}
	body := map[string]any{"model": model, "stream": true, "tools": []any{tool},
		"tool_choice":  map[string]any{"type": "image_generation"},
		"instructions": "Generate the image the user asks for with the image_generation tool.",
		"input": []any{map[string]any{"type": "message", "role": "user",
			"content": []any{map[string]any{"type": "input_text", "text": prompt}}}}}
	b, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(h.opts.Gateway, "/")+"/v1/responses", bytes.NewReader(b))
	if err != nil {
		return mcpbus.Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-paddock-agent", "paddock-team")
	res, err := h.opts.HTTP.Do(req)
	if err != nil {
		return mcpbus.Errorf("gateway: %v", err), nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		rb, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return mcpbus.Errorf("image generation failed: %s %s", res.Status, truncate(string(rb), 400)), nil
	}
	img, revised, err := readImageResult(res.Body)
	if err != nil {
		return mcpbus.Errorf("image generation: %v", err), nil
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
	d, err := h.deliverFile(me, full, firstLine(prompt, 60), "image")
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

// readImageResult finds the image in a Responses stream (or a plain JSON
// response): the image_generation_call item's base64 result.
func readImageResult(r io.Reader) (string, string, error) {
	type item struct {
		Type          string `json:"type"`
		Result        string `json:"result"`
		RevisedPrompt string `json:"revised_prompt"`
	}
	br := bufio.NewReaderSize(r, 1<<20)
	var errMsg string
	var all bytes.Buffer
	for {
		line, err := br.ReadBytes('\n')
		all.Write(line)
		if data, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("data:")); ok {
			var ev struct {
				Type     string `json:"type"`
				Item     item   `json:"item"`
				Response struct {
					Output []item `json:"output"`
					Error  *struct {
						Message string `json:"message"`
					} `json:"error"`
				} `json:"response"`
				Message string `json:"message"`
			}
			if json.Unmarshal(bytes.TrimSpace(data), &ev) == nil {
				if ev.Item.Type == "image_generation_call" && ev.Item.Result != "" {
					return ev.Item.Result, ev.Item.RevisedPrompt, nil
				}
				for _, it := range ev.Response.Output {
					if it.Type == "image_generation_call" && it.Result != "" {
						return it.Result, it.RevisedPrompt, nil
					}
				}
				if ev.Response.Error != nil {
					errMsg = ev.Response.Error.Message
				}
				if ev.Type == "error" && ev.Message != "" {
					errMsg = ev.Message
				}
			}
		}
		if err != nil {
			break
		}
	}
	var plain struct {
		Output []item `json:"output"`
	}
	if json.Unmarshal(all.Bytes(), &plain) == nil {
		for _, it := range plain.Output {
			if it.Type == "image_generation_call" && it.Result != "" {
				return it.Result, it.RevisedPrompt, nil
			}
		}
	}
	if errMsg != "" {
		return "", "", errors.New(errMsg)
	}
	return "", "", errors.New("the model returned no image")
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
	ans, err := h.complete(ctx, h.model("vision"), "Answer questions about the image precisely and concisely.", question, &llmImage{data: data, mime: mt, url: url})
	if err != nil {
		return mcpbus.Errorf("vision: %v", err), nil
	}
	return mcpbus.Text(ans), nil
}

// ask routes a question by capability: vision questions to a vision
// model, search to web_search, a teammate whose name or role matches,
// else a capable model through the gateway.
func (h *Hub) ask(ctx context.Context, me store.Session, capability, question, image string) (mcpbus.Result, error) {
	if strings.TrimSpace(question) == "" {
		return mcpbus.Errorf("give a question"), nil
	}
	c := strings.ToLower(strings.TrimSpace(capability))
	switch {
	case image != "" || c == "vision" || c == "image" || c == "see" || strings.Contains(c, "vision"):
		if image == "" {
			return mcpbus.Errorf("vision questions need an image (path, URL or attachment hash)"), nil
		}
		return h.vision(ctx, me, image, question)
	case c == "search" || c == "web" || strings.Contains(c, "search"):
		return h.webSearch(ctx, question, 8)
	}
	if me.Team != "" && c != "" {
		ms, _ := h.members(me.Team)
		for _, x := range ms {
			if x.ID == me.ID {
				continue
			}
			if strings.Contains(strings.ToLower(x.Role), c) || strings.Contains(strings.ToLower(x.Name), c) {
				if _, err := h.Send(store.BusMessage{Team: me.Team, From: me.ID, FromName: me.Name, To: x.ID, Kind: "question",
					Text: fmt.Sprintf("Question (%s): %s", capability, question)}, []string{x.ID}); err != nil {
					return mcpbus.Result{}, err
				}
				return mcpbus.Text(fmt.Sprintf("Asked %s (%s); the answer will arrive in your inbox — use wait_for_message(from=%q).", x.Name, x.Role, x.Name)), nil
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	sys := "You are an expert consulted by an AI coding agent"
	if capability != "" {
		sys += " for your " + capability + " expertise"
	}
	ans, err := h.complete(ctx, h.model("ask"), sys+". Answer directly and concisely.", question, nil)
	if err != nil {
		return mcpbus.Errorf("ask: %v", err), nil
	}
	return mcpbus.Text(ans), nil
}
