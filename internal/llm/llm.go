// Package llm is the team layer's own model calls through Paddock's
// gateway: a model picked for a purpose (cheap summaries, vision, image
// generation), a completion through the gateway's Anthropic Messages
// endpoint and an image through the Responses image_generation tool.
package llm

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
	"strings"
	"time"
)

// Client calls models through the gateway.
type Client struct {
	// Gateway is Paddock's gateway (http://127.0.0.1:3535); empty: no
	// model can be called.
	Gateway string
	HTTP    *http.Client
	// Models set for a purpose; empty picks one (Model).
	CheapModel, VisionModel, ImageModel string
}

// Models used through the gateway. The Client and the environment
// (PADDOCK_CHEAP_MODEL, PADDOCK_VISION_MODEL, PADDOCK_IMAGE_MODEL) pick
// them; otherwise one is chosen from the gateway's model list by name.
var modelHints = map[string][]string{
	"cheap":  {"haiku", "mini", "luna", "flash", "lite", "nano", "small"},
	"vision": {"sonnet", "sol", "gpt-5", "gpt-6", "gemini", "vl", "vision"},
	"image":  {"sol", "gpt-5", "gpt-6", "terra", "astra"},
}

// Model is the model for a purpose: "cheap", "vision" or "image"; ""
// when the gateway offers none.
func (c *Client) Model(purpose string) string {
	var set string
	switch purpose {
	case "cheap":
		set = firstNonEmpty(c.CheapModel, os.Getenv("PADDOCK_CHEAP_MODEL"))
	case "vision":
		set = firstNonEmpty(c.VisionModel, os.Getenv("PADDOCK_VISION_MODEL"))
	case "image":
		set = firstNonEmpty(c.ImageModel, os.Getenv("PADDOCK_IMAGE_MODEL"))
	}
	if set != "" {
		return set
	}
	models, owners := c.Models()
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

// Models lists the gateway's models and who serves each.
func (c *Client) Models() (ids, owners []string) {
	if c.Gateway == "" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(c.Gateway, "/")+"/v1/models", nil)
	res, err := c.HTTP.Do(req)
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

// Image is an image sent with a question: its bytes, or a URL.
type Image struct {
	Data []byte
	Mime string
	URL  string
}

// Complete asks a model through the gateway's Anthropic Messages endpoint
// (the gateway translates for whatever account serves it).
func (c *Client) Complete(ctx context.Context, model, system, user string, img *Image) (string, error) {
	if c.Gateway == "" {
		return "", errors.New("Paddock's gateway is not configured")
	}
	if model == "" {
		return "", errors.New("no model available through the gateway (is the Hub running with an account? `paddock hub start`)")
	}
	content := []map[string]any{}
	if img != nil {
		src := map[string]any{"type": "base64", "media_type": img.Mime, "data": base64.StdEncoding.EncodeToString(img.Data)}
		if img.URL != "" {
			src = map[string]any{"type": "url", "url": img.URL}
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
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(c.Gateway, "/")+"/v1/messages", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("x-paddock-agent", "paddock-team")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("gateway: %w", err)
	}
	defer res.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gateway %s: %s", res.Status, Truncate(string(rb), 400))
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

// Truncate cuts s to n bytes with an ellipsis.
func Truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// Failure is an error to show the agent that asked as it is (not a
// failure of the call itself).
type Failure struct{ Msg string }

func (f *Failure) Error() string { return f.Msg }

func failf(format string, a ...any) error { return &Failure{fmt.Sprintf(format, a...)} }

// GenerateImage asks model for an image through the gateway's Responses
// image_generation tool (ChatGPT / Codex subscriptions serve it): the
// image in base64 and the prompt the model used. A *Failure says what
// went wrong in words for the agent.
func (c *Client) GenerateImage(ctx context.Context, model, prompt, size string) (b64, revised string, err error) {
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
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(c.Gateway, "/")+"/v1/responses", bytes.NewReader(b))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-paddock-agent", "paddock-team")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return "", "", failf("gateway: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		rb, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return "", "", failf("image generation failed: %s %s", res.Status, Truncate(string(rb), 400))
	}
	img, revised, err := ReadImageResult(res.Body)
	if err != nil {
		return "", "", failf("image generation: %v", err)
	}
	return img, revised, nil
}

// ReadImageResult finds the image in a Responses stream (or a plain JSON
// response): the image_generation_call item's base64 result.
func ReadImageResult(r io.Reader) (string, string, error) {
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

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}
