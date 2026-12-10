package providers

import (
	"regexp"
	"strings"
)

// A Gemini request fitted to what Google's Code Assist accepts, its tool
// schemas made plain.

const skipSignature = "skip_thought_signature_validator"

var badToolID = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// shapeCodeAssist fits a Gemini request to what Code Assist accepts for
// the app and model (magpie's codeassist.go quirks).
func shapeCodeAssist(body map[string]any, kind, model string) {
	claude := strings.HasPrefix(model, "claude-")
	agy := kind == "antigravity"
	contents, _ := body["contents"].([]any)
	for _, c := range contents {
		cm, _ := c.(map[string]any)
		parts, _ := cm["parts"].([]any)
		var kept []any
		for _, pt := range parts {
			pm, _ := pt.(map[string]any)
			if pm == nil {
				continue
			}
			if th, _ := pm["thought"].(bool); th {
				continue // thinking is never sent back
			}
			if fc, ok := pm["functionCall"].(map[string]any); ok {
				if s, _ := pm["thoughtSignature"].(string); s == "" {
					pm["thoughtSignature"] = skipSignature
				}
				if agy {
					if id, ok := fc["id"].(string); ok {
						fc["id"] = badToolID.ReplaceAllString(id, "_")
					}
				}
			}
			if fr, ok := pm["functionResponse"].(map[string]any); ok && agy {
				if id, ok := fr["id"].(string); ok {
					fr["id"] = badToolID.ReplaceAllString(id, "_")
				}
				if resp, ok := fr["response"].(map[string]any); ok {
					if v, ok := resp["output"]; ok && len(resp) == 1 {
						fr["response"] = map[string]any{"result": v}
					} else if v, ok := resp["error"]; ok && len(resp) == 1 {
						fr["response"] = map[string]any{"result": v}
					}
				}
			}
			if claude && agy {
				delete(pm, "thoughtSignature")
				if _, ok := pm["functionCall"]; ok {
					pm["thoughtSignature"] = skipSignature
				}
			}
			kept = append(kept, pm)
		}
		if len(kept) == 0 {
			kept = []any{map[string]any{"text": "."}}
		}
		cm["parts"] = kept
	}
	if len(contents) > 0 {
		if first, _ := contents[0].(map[string]any); first["role"] == "model" {
			contents = append([]any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": "[Continuing from previous AI thoughts...]"}}}}, contents...)
		}
		if last, _ := contents[len(contents)-1].(map[string]any); last["role"] == "model" {
			contents = append(contents, map[string]any{"role": "user", "parts": []any{map[string]any{"text": "Continue."}}})
		}
		body["contents"] = contents
	}
	if si, ok := body["systemInstruction"].(map[string]any); ok {
		si["role"] = "user"
	}
	if tools, ok := body["tools"].([]any); ok {
		for _, t := range tools {
			tm, _ := t.(map[string]any)
			decls, _ := tm["functionDeclarations"].([]any)
			for _, d := range decls {
				dm, _ := d.(map[string]any)
				if !agy {
					continue
				}
				schema := dm["parametersJsonSchema"]
				if schema == nil {
					schema = dm["parameters"]
				}
				delete(dm, "parametersJsonSchema")
				dm["parameters"] = plainSchema(schema, defsOf(schema), 0)
			}
		}
		if claude && agy && !forcesCall(body) {
			// Antigravity's Claude wants its calls checked against the
			// schema; a call the agent forced (ANY, a named function)
			// stays forced (magpie's codeassist.go)
			body["toolConfig"] = map[string]any{"functionCallingConfig": map[string]any{"mode": "VALIDATED"}}
		}
	}
	gc, _ := body["generationConfig"].(map[string]any)
	if gc == nil {
		gc = map[string]any{}
		body["generationConfig"] = gc
	}
	if agy && !claude {
		delete(gc, "maxOutputTokens")
	}
	th, _ := gc["thinkingConfig"].(map[string]any)
	switch {
	case strings.HasPrefix(model, "gpt-oss"):
		delete(gc, "thinkingConfig")
	case claude:
		if !strings.Contains(model, "thinking") {
			delete(gc, "thinkingConfig")
		} else {
			budget := 8192
			if th != nil {
				if b, ok := th["thinkingBudget"].(float64); ok && b > 0 {
					budget = int(b)
				}
			}
			gc["thinkingConfig"] = map[string]any{"thinkingBudget": budget, "includeThoughts": true}
			gc["maxOutputTokens"] = budget + 32000
		}
	case geminiGeneration(model) >= 3 || model == "gemini-pro-agent":
		// Gemini 3 and later think by level: a thinkingBudget is a 400,
		// "Thinking budget is not supported for this model" (magpie's
		// geminiGeneration, #2083)
		level := "high"
		if th != nil {
			if b, ok := th["thinkingBudget"].(float64); ok && b > 0 && b <= 4096 {
				level = "low"
			}
		}
		gc["thinkingConfig"] = map[string]any{"thinkingLevel": level, "includeThoughts": true}
	default:
		if th == nil {
			th = map[string]any{}
		}
		th["includeThoughts"] = true
		gc["thinkingConfig"] = th
	}
}

// forcesCall says the request's tool config makes the model call a tool.
func forcesCall(body map[string]any) bool {
	tc, _ := body["toolConfig"].(map[string]any)
	fc, _ := tc["functionCallingConfig"].(map[string]any)
	return fc["mode"] == "ANY"
}

// geminiGeneration is the major version a Gemini model id names
// ("gemini-4-neon" 4, "gemini-2.5-pro" 2), 0 for none.
func geminiGeneration(model string) int {
	rest, ok := strings.CutPrefix(model, "gemini-")
	if !ok {
		return 0
	}
	n := 0
	for _, c := range rest {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func defsOf(schema any) map[string]any {
	m, _ := schema.(map[string]any)
	if d, ok := m["$defs"].(map[string]any); ok {
		return d
	}
	d, _ := m["definitions"].(map[string]any)
	return d
}

var plainKeys = map[string]bool{"description": true, "nullable": true, "required": true, "pattern": true, "minimum": true,
	"maximum": true, "minLength": true, "maxLength": true, "minItems": true, "maxItems": true, "propertyOrdering": true,
	"type": true, "properties": true, "items": true, "enum": true}

// plainSchema is a JSON schema in the subset Antigravity takes: $ref
// resolved, allOf merged, anyOf/oneOf folded into nullable, one type a
// node, string enums, only the keys it knows (magpie's plainSchema).
func plainSchema(v any, defs map[string]any, depth int) map[string]any {
	m, ok := v.(map[string]any)
	if !ok || depth > 12 {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	if ref, ok := m["$ref"].(string); ok {
		name := ref[strings.LastIndex(ref, "/")+1:]
		if d, ok := defs[name]; ok {
			return plainSchema(d, defs, depth+1)
		}
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	src := map[string]any{}
	for k, x := range m {
		src[k] = x
	}
	if all, ok := src["allOf"].([]any); ok {
		for _, part := range all {
			pm := plainSchema(part, defs, depth+1)
			for k, x := range pm {
				if k == "properties" {
					props, _ := src["properties"].(map[string]any)
					if props == nil {
						props = map[string]any{}
					}
					for pk, pv := range x.(map[string]any) {
						props[pk] = pv
					}
					src["properties"] = props
				} else if _, has := src[k]; !has {
					src[k] = x
				}
			}
		}
	}
	if src["type"] == nil && src["properties"] != nil {
		// an object said by its properties alone stays one beside a
		// union of what it requires ({"properties":…,"oneOf":[{"required":
		// ["a"]},…]}), whose branch, planed, says "string"
		src["type"] = "object"
	}
	nullable := false
	for _, k := range []string{"anyOf", "oneOf"} {
		vs, ok := src[k].([]any)
		if !ok {
			continue
		}
		var pick any
		for _, x := range vs {
			if xm, ok := x.(map[string]any); ok && xm["type"] == "null" {
				nullable = true
				continue
			}
			if pick == nil {
				pick = x
			}
		}
		if pick != nil {
			pm := plainSchema(pick, defs, depth+1)
			for kk, x := range pm {
				// the schema's own type stands: an object whose branch
				// was planed to "string" was refused, "input_schema.type:
				// Input should be 'object'" (magpie efb55b5c); a list of
				// types ("string","null") gives way to the branch's one
				_, own := src["type"].(string)
				if _, has := src[kk]; !has || (kk == "type" && !own) {
					src[kk] = x
				}
			}
		}
	}
	out := map[string]any{}
	switch t := src["type"].(type) {
	case string:
		out["type"] = t
	case []any:
		for _, x := range t {
			if s, _ := x.(string); s == "null" {
				nullable = true
			} else if s != "" && out["type"] == nil {
				out["type"] = s
			}
		}
	}
	if out["type"] == nil {
		if _, ok := src["properties"]; ok {
			out["type"] = "object"
		} else if _, ok := src["items"]; ok {
			out["type"] = "array"
		} else {
			out["type"] = "string"
		}
	}
	for k, x := range src {
		if !plainKeys[k] || k == "type" {
			continue
		}
		switch k {
		case "properties":
			props := map[string]any{}
			if pm, ok := x.(map[string]any); ok {
				for pk, pv := range pm {
					props[pk] = plainSchema(pv, defs, depth+1)
				}
			}
			out[k] = props
		case "items":
			out[k] = plainSchema(x, defs, depth+1)
		case "enum":
			var es []any
			if xs, ok := x.([]any); ok {
				for _, e := range xs {
					if s, ok := e.(string); ok && s != "" {
						es = append(es, s)
					}
				}
			}
			if len(es) > 0 {
				out[k] = es
			}
		default:
			out[k] = x
		}
	}
	if es, ok := out["enum"]; ok {
		if it, isItems := out["items"].(map[string]any); out["type"] == "array" && isItems {
			// an enum on an array is its items' values; Google takes
			// enum on a string only (it made the array a string)
			delete(out, "enum")
			if it["enum"] == nil && (it["type"] == nil || it["type"] == "string") {
				it["type"], it["enum"] = "string", es
			}
		} else {
			out["type"] = "string"
		}
	}
	// An array says what its members are, and an array's keywords go on an
	// array alone, an object's on an object, or Google turns the whole
	// request away ("items: missing field"; "field predicate failed: $type
	// == Type.ARRAY"); required names only properties there are (magpie's
	// codeassist.go plainSchema, b28e5ffd, d71362af)
	if out["type"] == "array" && out["items"] == nil {
		out["items"] = map[string]any{}
	}
	if out["type"] != "array" {
		delete(out, "items")
		delete(out, "minItems")
		delete(out, "maxItems")
	}
	if out["type"] != "object" {
		delete(out, "properties")
		delete(out, "required")
		delete(out, "propertyOrdering")
	}
	if out["type"] == "object" {
		if _, ok := out["properties"]; !ok {
			out["properties"] = map[string]any{}
		}
	}
	if req, ok := out["required"].([]any); ok {
		props, _ := out["properties"].(map[string]any)
		var keep []any
		for _, n := range req {
			if s, ok := n.(string); ok && props[s] != nil {
				keep = append(keep, s)
			}
		}
		if len(keep) == 0 {
			delete(out, "required")
		} else {
			out["required"] = keep
		}
	}
	if nullable {
		out["nullable"] = true
	}
	return out
}
