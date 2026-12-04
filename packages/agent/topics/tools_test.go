package topics

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/patriceckhart/zot/packages/core"
	"github.com/patriceckhart/zot/packages/provider"
)

func findTool(t *testing.T, tools []core.Tool, name string) core.Tool {
	t.Helper()
	for _, tl := range tools {
		if tl.Name() == name {
			return tl
		}
	}
	t.Fatalf("tool %q not found", name)
	return nil
}

func resultText(res core.ToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tb, ok := c.(provider.TextBlock); ok {
			b.WriteString(tb.Text)
		}
	}
	return b.String()
}

func TestToolkitToolsEndToEnd(t *testing.T) {
	projectDir := t.TempDir()
	s := NewStore(projectDir)
	ctx := context.Background()

	if _, err := s.Create(ctx, "design/mem", "Memory", ModeAuto); err != nil {
		t.Fatal(err)
	}

	tk := NewToolkit(s)
	var changes int
	tk.SetOnChange(func(string) { changes++ })
	tools := tk.Tools()

	// Without an active topic, tools fail cleanly.
	res, err := findTool(t, tools, "topic_update_state").Execute(ctx, json.RawMessage(`{"section":"Focus","content":"x"}`), nil)
	if err != nil || !res.IsError {
		t.Fatalf("expected error when inactive, got res=%+v err=%v", res, err)
	}

	tk.SetActive("design/mem")

	// Update state.md
	res, err = findTool(t, tools, "topic_update_state").Execute(ctx, json.RawMessage(`{"section":"Focus","content":"Building Phase 1."}`), nil)
	if err != nil || res.IsError {
		t.Fatalf("topic_update_state failed: %+v %v", res, err)
	}

	// Update topic.md (disallowing mode override)
	res, err = findTool(t, tools, "topic_update").Execute(ctx, json.RawMessage(`{"attr_key":"mode","attr_value":"manual"}`), nil)
	if err != nil || !res.IsError {
		t.Fatalf("expected mode change via tool to be rejected")
	}

	res, err = findTool(t, tools, "topic_update").Execute(ctx, json.RawMessage(`{"section":"Decisions","content":"### Use Markdown","append":true,"attr_key":"status","attr_value":"closed"}`), nil)
	if err != nil || res.IsError {
		t.Fatalf("topic_update failed: %+v %v", res, err)
	}

	// Write and read a note
	res, err = findTool(t, tools, "topic_write_note").Execute(ctx, json.RawMessage(`{"name":"bench","title":"Benchmarks","summary":"Latency numbers","body":"## Results\n\nFast."}`), nil)
	if err != nil || res.IsError {
		t.Fatalf("topic_write_note failed: %+v %v", res, err)
	}
	res, err = findTool(t, tools, "topic_read_note").Execute(ctx, json.RawMessage(`{"name":"bench"}`), nil)
	if err != nil || res.IsError {
		t.Fatalf("topic_read_note failed: %+v %v", res, err)
	}
	if !strings.Contains(resultText(res), "Latency numbers") || !strings.Contains(resultText(res), "Fast.") {
		t.Fatalf("unexpected note content: %s", resultText(res))
	}

	if changes != 3 {
		t.Fatalf("expected 3 onChange callbacks, got %d", changes)
	}

	// Verify topic_update schema and description document append guidance and status values.
	updTool := findTool(t, tools, "topic_update")
	if !strings.Contains(updTool.Description(), "append=true") {
		t.Fatalf("topic_update description should mention append=true: %s", updTool.Description())
	}
	var schema map[string]any
	if err := json.Unmarshal(updTool.Schema(), &schema); err != nil {
		t.Fatalf("topic_update schema invalid JSON: %v", err)
	}
	schemaStr := string(updTool.Schema())
	for _, want := range []string{"Decisions", "active, closed"} {
		if !strings.Contains(schemaStr, want) {
			t.Fatalf("topic_update schema missing %q: %s", want, schemaStr)
		}
	}
}
