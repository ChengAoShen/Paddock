package providers

import (
	"encoding/json"
	"testing"
)

// Antigravity's schema subset: an array says its items, an enum on an
// array is its items', keywords stay on their own type, and an object
// beside a union of what it requires stays an object.
func TestPlainSchemaShapes(t *testing.T) {
	var schema any
	_ = json.Unmarshal([]byte(`{"type":"object","properties":{
		"tags":{"type":"array"},
		"modes":{"type":"array","items":{"type":"string"},"enum":["a","b"]},
		"name":{"type":"string","items":{"type":"string"},"properties":{"x":{"type":"string"}}},
		"pick":{"properties":{"a":{"type":"string"},"b":{"type":"string"}},"oneOf":[{"required":["a"]},{"required":["b"]}]},
		"sel":{"type":"object","properties":{"a":{"type":"string"}},"anyOf":[{"required":["a"]}]}
	},"required":["tags","gone"]}`), &schema)
	out := plainSchema(schema, nil, 0)
	props := out["properties"].(map[string]any)
	tags := props["tags"].(map[string]any)
	if tags["type"] != "array" || tags["items"] == nil {
		t.Errorf("tags %v", tags)
	}
	modes := props["modes"].(map[string]any)
	if it, _ := modes["items"].(map[string]any); modes["type"] != "array" || modes["enum"] != nil || it == nil || it["enum"] == nil || it["type"] != "string" {
		t.Errorf("modes %v", modes)
	}
	name := props["name"].(map[string]any)
	if name["type"] != "string" || name["items"] != nil || name["properties"] != nil {
		t.Errorf("name %v", name)
	}
	for _, k := range []string{"pick", "sel"} {
		p := props[k].(map[string]any)
		if p["type"] != "object" || p["properties"].(map[string]any)["a"] == nil {
			t.Errorf("%s %v", k, p)
		}
	}
	if req, _ := out["required"].([]any); len(req) != 1 || req[0] != "tags" {
		t.Errorf("required %v", out["required"])
	}
}
