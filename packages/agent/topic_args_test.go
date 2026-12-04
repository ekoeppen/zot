package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/patriceckhart/zot/packages/agent/topics"
	"github.com/patriceckhart/zot/packages/core"
)

func TestParseArgsTopic(t *testing.T) {
	a, err := ParseArgs([]string{"--topic", "sessions/memory"})
	if err != nil {
		t.Fatalf("ParseArgs(--topic): %v", err)
	}
	if a.Topic != "sessions/memory" {
		t.Fatalf("expected Topic sessions/memory, got %q", a.Topic)
	}

	if _, err := ParseArgs([]string{"--topic", "mem", "--session", "foo.jsonl"}); err == nil {
		t.Fatalf("expected conflict error for --topic + --session")
	}
	if _, err := ParseArgs([]string{"--topic", "mem", "--resume"}); err == nil {
		t.Fatalf("expected conflict error for --topic + --resume")
	}
}

func TestApplyActiveTopicPreservesToolsAndPrompt(t *testing.T) {
	dir := t.TempDir()
	store := topics.NewStore(dir)
	ctx := context.Background()
	if _, err := store.Create(ctx, "mem", "Memory Design", topics.ModeAuto); err != nil {
		t.Fatalf("Create: %v", err)
	}
	tk := topics.NewToolkit(store)

	// Inactive topic leaves registry and prompt untouched.
	reg := core.Registry{}
	if got := applyActiveTopic(ctx, store, tk, reg, "base"); got != "base" {
		t.Fatalf("expected unchanged prompt when inactive, got %q", got)
	}
	if len(reg) != 0 {
		t.Fatalf("expected no tools added when inactive, got %d", len(reg))
	}

	// Active topic injects all topic tools and appends topic context even on an
	// empty registry (e.g. under --no-tools or after /model / extension reload).
	tk.SetActive("mem")
	got := applyActiveTopic(ctx, store, tk, reg, "base")
	if !strings.HasPrefix(got, "base\n\n") || !strings.Contains(got, "Memory Design") {
		t.Fatalf("expected topic context appended to base prompt, got:\n%s", got)
	}
	for _, name := range topics.ToolNames() {
		if _, ok := reg[name]; !ok {
			t.Fatalf("expected tool %q registered for active topic", name)
		}
	}
}
