package topics

import (
	"context"
	"strings"
	"testing"
)

func TestBuildPromptContextAndSummaryCard(t *testing.T) {
	projectDir := t.TempDir()
	s := NewStore(projectDir)
	ctx := context.Background()

	if _, err := s.Create(ctx, "sessions/memory", "Sessions & Memory", ModeAuto); err != nil {
		t.Fatal(err)
	}
	tdoc, err := s.ReadTopicDoc("sessions/memory")
	if err != nil {
		t.Fatal(err)
	}
	tdoc.Preamble = "Topic-centric persistence model for zot."
	tdoc.SetAttr("branch", "old-branch")
	tdoc.SetAttr("rev", "1111111")
	if err := s.WriteTopicDoc("sessions/memory", tdoc); err != nil {
		t.Fatal(err)
	}

	sdoc, err := s.ReadStateDoc("sessions/memory")
	if err != nil {
		t.Fatal(err)
	}
	sdoc.UpdateSection("Focus", "Implement Phase 1.")
	sdoc.UpdateSection("Next Steps", "- Wire Phase 2.")
	if err := s.WriteStateDoc("sessions/memory", sdoc); err != nil {
		t.Fatal(err)
	}

	if _, err := s.WriteNote(ctx, "sessions/memory", "plan", "Plan", "4-phase rollout plan.", "Phase 1..4"); err != nil {
		t.Fatal(err)
	}

	prompt, err := BuildPromptContext(ctx, s, "sessions/memory")
	if err != nil {
		t.Fatalf("BuildPromptContext: %v", err)
	}
	for _, want := range []string{
		"Active Topic: Sessions & Memory (sessions/memory)",
		"Topic-centric persistence model for zot.",
		"Implement Phase 1.",
		"`notes/plan.md`: 4-phase rollout plan.",
		"Auto mode is active",
		"append: true",
		"Branch & revision context",
		"separate subsections",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}

	card, err := FormatSummaryCard(s, "sessions/memory", "amber-otter", 4)
	if err != nil {
		t.Fatalf("FormatSummaryCard: %v", err)
	}
	for _, want := range []string{
		"Topic: Sessions & Memory (`sessions/memory`)",
		"status: active · mode: auto",
		"Topic-centric persistence model for zot.",
		"**Focus:** Implement Phase 1.",
		"**Notes (1):** plan",
		"resumed unflushed session `amber-otter` (4 turns)",
	} {
		if !strings.Contains(card, want) {
			t.Fatalf("summary card missing %q:\n%s", want, card)
		}
	}

	cleanCard, err := FormatSummaryCard(s, "sessions/memory", "", 0)
	if err != nil {
		t.Fatalf("FormatSummaryCard clean: %v", err)
	}
	if !strings.Contains(cleanCard, "**Buffer:** clean") {
		t.Fatalf("expected clean buffer indicator:\n%s", cleanCard)
	}
}
