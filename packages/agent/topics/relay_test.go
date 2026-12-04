package topics

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/patriceckhart/zot/packages/provider"
)

type scriptedClient struct {
	steps []func(req provider.Request) ([]provider.Event, error)
	calls int
}

func (c *scriptedClient) Name() string { return "test" }

func (c *scriptedClient) Stream(ctx context.Context, req provider.Request) (<-chan provider.Event, error) {
	idx := c.calls
	c.calls++
	if idx >= len(c.steps) {
		return nil, errors.New("unexpected extra Stream call")
	}
	events, err := c.steps[idx](req)
	if err != nil {
		return nil, err
	}
	ch := make(chan provider.Event, len(events))
	for _, ev := range events {
		ch <- ev
	}
	close(ch)
	return ch, nil
}

func TestSaveRelaysUpdatesClearsSessionAndResetsBuffer(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	ctx := context.Background()
	if _, err := store.Create(ctx, "mem", "Memory Design", ModeAuto); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := store.SetSession(ctx, "mem", "amber-otter"); err != nil {
		t.Fatalf("SetSession: %v", err)
	}

	stateArgs, _ := json.Marshal(map[string]any{
		"section": "Focus",
		"content": "Phase 3 relay implemented.",
	})
	client := &scriptedClient{
		steps: []func(req provider.Request) ([]provider.Event, error){
			func(req provider.Request) ([]provider.Event, error) {
				// Verify only topic tools are exposed to the relay agent.
				for _, td := range req.Tools {
					if !strings.HasPrefix(td.Name, "topic_") {
						t.Errorf("non-topic tool exposed to relay: %s", td.Name)
					}
				}
				return []provider.Event{
					provider.EventToolStart{ID: "tc_1", Name: "topic_update_state"},
					provider.EventToolArgs{ID: "tc_1", Delta: string(stateArgs)},
					provider.EventToolEnd{ID: "tc_1"},
					provider.EventDone{
						Stop: provider.StopToolUse,
						Message: provider.Message{
							Role: provider.RoleAssistant,
							Content: []provider.Content{
								provider.ToolCallBlock{
									ID:        "tc_1",
									Name:      "topic_update_state",
									Arguments: stateArgs,
								},
							},
						},
					},
				}, nil
			},
			func(req provider.Request) ([]provider.Event, error) {
				return []provider.Event{
					provider.EventTextDelta{Delta: "Saved focus to state.md."},
					provider.EventDone{
						Stop: provider.StopEnd,
						Message: provider.Message{
							Role:    provider.RoleAssistant,
							Content: []provider.Content{provider.TextBlock{Text: "Saved focus to state.md."}},
						},
					},
				}, nil
			},
		},
	}

	var resetCalled bool
	res, err := Save(ctx, RelayConfig{
		Store:   store,
		RelPath: "mem",
		Client:  client,
		Model:   "test-model",
		Messages: []provider.Message{
			{Role: provider.RoleUser, Content: []provider.Content{provider.TextBlock{Text: "Let's finish phase 3"}}},
			{Role: provider.RoleAssistant, Content: []provider.Content{provider.TextBlock{Text: "Done with relay!"}}},
		},
	}, func() { resetCalled = true })
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if !res.Updated {
		t.Fatalf("expected Updated=true")
	}
	if res.Skipped {
		t.Fatalf("expected Skipped=false")
	}
	if !strings.Contains(res.Summary, "Saved focus") {
		t.Fatalf("unexpected summary: %q", res.Summary)
	}
	if !resetCalled {
		t.Fatalf("expected resetBuffer to be called")
	}

	stateDoc, err := store.ReadStateDoc("mem")
	if err != nil {
		t.Fatalf("ReadStateDoc: %v", err)
	}
	if got, ok := stateDoc.GetAttr("session"); ok || got != "" {
		t.Fatalf("expected session to be cleared, got %q (ok=%v)", got, ok)
	}
	if focus, ok := stateDoc.GetSection("Focus"); !ok || !strings.Contains(focus, "Phase 3 relay implemented.") {
		t.Fatalf("expected Focus updated, got %q (ok=%v)", focus, ok)
	}
}

func TestSaveFailurePreservesSessionAndBuffer(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	ctx := context.Background()
	if _, err := store.Create(ctx, "mem", "Memory Design", ModeAuto); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := store.SetSession(ctx, "mem", "amber-otter"); err != nil {
		t.Fatalf("SetSession: %v", err)
	}

	client := &scriptedClient{
		steps: []func(req provider.Request) ([]provider.Event, error){
			func(req provider.Request) ([]provider.Event, error) {
				return nil, errors.New("network down")
			},
		},
	}

	var resetCalled bool
	_, err := Save(ctx, RelayConfig{
		Store:   store,
		RelPath: "mem",
		Client:  client,
		Model:   "test-model",
		Messages: []provider.Message{
			{Role: provider.RoleUser, Content: []provider.Content{provider.TextBlock{Text: "important work"}}},
		},
	}, func() { resetCalled = true })
	if err == nil {
		t.Fatalf("expected error from Save")
	}
	if resetCalled {
		t.Fatalf("resetBuffer must NOT be called when Relay fails")
	}

	stateDoc, err := store.ReadStateDoc("mem")
	if err != nil {
		t.Fatalf("ReadStateDoc: %v", err)
	}
	if got, ok := stateDoc.GetAttr("session"); !ok || got != "amber-otter" {
		t.Fatalf("expected session preserved as amber-otter, got %q (ok=%v)", got, ok)
	}
}

func TestSaveEmptyTranscriptSkipsLLMAndClearsSession(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	ctx := context.Background()
	if _, err := store.Create(ctx, "mem", "Memory Design", ModeAuto); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := store.SetSession(ctx, "mem", "stale-sess"); err != nil {
		t.Fatalf("SetSession: %v", err)
	}

	client := &scriptedClient{} // would fail if Stream were called
	var resetCalled bool
	res, err := Save(ctx, RelayConfig{
		Store:    store,
		RelPath:  "mem",
		Client:   client,
		Model:    "test-model",
		Messages: nil,
	}, func() { resetCalled = true })
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if !res.Skipped {
		t.Fatalf("expected Skipped=true")
	}
	if !resetCalled {
		t.Fatalf("expected resetBuffer called")
	}
	stateDoc, err := store.ReadStateDoc("mem")
	if err != nil {
		t.Fatalf("ReadStateDoc: %v", err)
	}
	if got, ok := stateDoc.GetAttr("session"); ok || got != "" {
		t.Fatalf("expected stale session cleared, got %q (ok=%v)", got, ok)
	}
}

func TestSerializeRelayTranscriptIncludeToolsToggle(t *testing.T) {
	msgs := []provider.Message{
		{
			Role: provider.RoleUser,
			Content: []provider.Content{
				provider.TextBlock{Text: "check the build"},
			},
		},
		{
			// Tool-only assistant turn: should not emit an empty assistant header when tools are excluded.
			Role: provider.RoleAssistant,
			Content: []provider.Content{
				provider.ToolCallBlock{
					ID:        "tc_1",
					Name:      "bash",
					Arguments: json.RawMessage(`{"command":"go test ./..."}`),
				},
			},
		},
		{
			Role: provider.RoleTool,
			Content: []provider.Content{
				provider.ToolResultBlock{
					CallID:  "tc_1",
					Content: []provider.Content{provider.TextBlock{Text: "ok all packages"}},
				},
			},
		},
		{
			// Mixed assistant turn: keeps prose, drops tool call when excluded.
			Role: provider.RoleAssistant,
			Content: []provider.Content{
				provider.TextBlock{Text: "Tests pass, reading config next."},
				provider.ToolCallBlock{
					ID:        "tc_2",
					Name:      "read",
					Arguments: json.RawMessage(`{"path":"go.mod"}`),
				},
			},
		},
	}

	withoutTools := serializeRelayTranscript(msgs, false)
	if strings.Contains(withoutTools, "[tool_call") || strings.Contains(withoutTools, "[tool_result]") {
		t.Fatalf("expected tool blocks omitted by default, got:\n%s", withoutTools)
	}
	if strings.Contains(withoutTools, "--- tool ---") {
		t.Fatalf("expected empty tool role header omitted, got:\n%s", withoutTools)
	}
	if strings.Count(withoutTools, "--- assistant ---") != 1 {
		t.Fatalf("expected only 1 assistant header (tool-only turn omitted), got:\n%s", withoutTools)
	}
	if !strings.Contains(withoutTools, "check the build") || !strings.Contains(withoutTools, "Tests pass, reading config next.") {
		t.Fatalf("expected user and assistant prose preserved, got:\n%s", withoutTools)
	}

	withTools := serializeRelayTranscript(msgs, true)
	if !strings.Contains(withTools, `[tool_call bash {"command":"go test ./..."}]`) {
		t.Fatalf("expected tool_call included when enabled, got:\n%s", withTools)
	}
	if !strings.Contains(withTools, "[tool_result] ok all packages") {
		t.Fatalf("expected tool_result included when enabled, got:\n%s", withTools)
	}
	if !strings.Contains(withTools, "--- tool ---") {
		t.Fatalf("expected tool role header included when enabled, got:\n%s", withTools)
	}
	if strings.Count(withTools, "--- assistant ---") != 2 {
		t.Fatalf("expected 2 assistant headers when tools enabled, got:\n%s", withTools)
	}
}

func TestRelayOmitsToolsByDefaultAndHonorsIncludeTools(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	ctx := context.Background()
	if _, err := store.Create(ctx, "mem", "Memory Design", ModeAuto); err != nil {
		t.Fatalf("Create: %v", err)
	}

	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: []provider.Content{provider.TextBlock{Text: "run tests"}}},
		{Role: provider.RoleAssistant, Content: []provider.Content{
			provider.ToolCallBlock{ID: "tc_1", Name: "bash", Arguments: json.RawMessage(`{"command":"go test"}`)},
		}},
		{Role: provider.RoleTool, Content: []provider.Content{
			provider.ToolResultBlock{CallID: "tc_1", Content: []provider.Content{provider.TextBlock{Text: "PASS"}}},
		}},
		{Role: provider.RoleAssistant, Content: []provider.Content{provider.TextBlock{Text: "All green."}}},
	}

	runRelay := func(includeTools bool) string {
		var captured string
		client := &scriptedClient{
			steps: []func(req provider.Request) ([]provider.Event, error){
				func(req provider.Request) ([]provider.Event, error) {
					if len(req.Messages) > 0 {
						if tb, ok := req.Messages[0].Content[0].(provider.TextBlock); ok {
							captured = tb.Text
						}
					}
					return []provider.Event{
						provider.EventTextDelta{Delta: "Saved."},
						provider.EventDone{
							Stop:    provider.StopEnd,
							Message: provider.Message{Role: provider.RoleAssistant, Content: []provider.Content{provider.TextBlock{Text: "Saved."}}},
						},
					}, nil
				},
			},
		}
		if _, err := Relay(ctx, RelayConfig{
			Store:        store,
			RelPath:      "mem",
			Client:       client,
			Model:        "test-model",
			Messages:     msgs,
			IncludeTools: includeTools,
		}); err != nil {
			t.Fatalf("Relay(includeTools=%v): %v", includeTools, err)
		}
		return captured
	}

	defaultPrompt := runRelay(false)
	if strings.Contains(defaultPrompt, "[tool_call") || strings.Contains(defaultPrompt, "[tool_result]") {
		t.Fatalf("default relay prompt should omit tools, got:\n%s", defaultPrompt)
	}
	if !strings.Contains(defaultPrompt, "run tests") || !strings.Contains(defaultPrompt, "All green.") {
		t.Fatalf("default relay prompt should preserve conversation text, got:\n%s", defaultPrompt)
	}

	fullPrompt := runRelay(true)
	if !strings.Contains(fullPrompt, "[tool_call bash") || !strings.Contains(fullPrompt, "[tool_result] PASS") {
		t.Fatalf("IncludeTools=true relay prompt should include tools, got:\n%s", fullPrompt)
	}
}

func TestRelayOmitsInteractiveModeGuidance(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	ctx := context.Background()
	if _, err := store.Create(ctx, "mem", "Memory Design", ModeManual); err != nil {
		t.Fatalf("Create: %v", err)
	}

	var captured string
	client := &scriptedClient{
		steps: []func(req provider.Request) ([]provider.Event, error){
			func(req provider.Request) ([]provider.Event, error) {
				if len(req.Messages) > 0 {
					if tb, ok := req.Messages[0].Content[0].(provider.TextBlock); ok {
						captured = tb.Text
					}
				}
				return []provider.Event{
					provider.EventTextDelta{Delta: "Saved."},
					provider.EventDone{
						Stop:    provider.StopEnd,
						Message: provider.Message{Role: provider.RoleAssistant, Content: []provider.Content{provider.TextBlock{Text: "Saved."}}},
					},
				}, nil
			},
		},
	}

	if _, err := Relay(ctx, RelayConfig{
		Store:   store,
		RelPath: "mem",
		Client:  client,
		Model:   "test-model",
		Messages: []provider.Message{
			{Role: provider.RoleUser, Content: []provider.Content{provider.TextBlock{Text: "save this"}}},
		},
	}); err != nil {
		t.Fatalf("Relay: %v", err)
	}
	if strings.Contains(captured, "Manual mode is active") || strings.Contains(captured, "### Topic Update Guidance") {
		t.Fatalf("relay prompt should omit interactive mode guidance, got:\n%s", captured)
	}
}
