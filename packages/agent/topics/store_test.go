package topics

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNormalizeTopicPath(t *testing.T) {
	valid := map[string]string{
		"memory":                 "memory",
		"sessions/memory-design": "sessions/memory-design",
		"sessions/memory/":       "sessions/memory",
		"a\\b":                   "a/b",
	}
	for in, want := range valid {
		got, err := NormalizeTopicPath(in)
		if err != nil {
			t.Fatalf("NormalizeTopicPath(%q) unexpected error: %v", in, err)
		}
		if got != want {
			t.Fatalf("NormalizeTopicPath(%q) = %q, want %q", in, got, want)
		}
	}

	invalid := []string{
		"",
		"   ",
		"/abs/path",
		"../escape",
		"a/../..",
		".git",
		".jj/foo",
		"sessions/.hidden",
	}
	for _, in := range invalid {
		if _, err := NormalizeTopicPath(in); !errors.Is(err, ErrInvalidTopicPath) {
			t.Fatalf("NormalizeTopicPath(%q) expected ErrInvalidTopicPath, got %v", in, err)
		}
	}
}

func TestStoreLifecycleAndDotdirSkipping(t *testing.T) {
	projectDir := t.TempDir()
	s := NewStore(projectDir)

	if s.Exists() {
		t.Fatalf("expected Exists false before creation")
	}
	if latest, err := s.Latest(); err != nil || latest != nil {
		t.Fatalf("expected nil latest on empty project, got %v, %v", latest, err)
	}

	// Simulate .topics having its own .git and .jj directories.
	for _, dot := range []string{".git", ".jj"} {
		dotTopic := filepath.Join(s.Root(), dot, "fake")
		if err := os.MkdirAll(dotTopic, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dotTopic, TopicFileName), []byte("---\ntitle: Should Be Ignored\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t1 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return t1 }

	ctx := context.Background()
	if _, err := s.Create(ctx, "alpha", "Alpha Topic", ModeAuto); err != nil {
		t.Fatalf("Create alpha: %v", err)
	}
	if _, err := s.Create(ctx, "alpha", "Dup", ModeAuto); !errors.Is(err, ErrTopicExists) {
		t.Fatalf("expected ErrTopicExists, got %v", err)
	}

	s.now = func() time.Time { return t2 }
	if _, err := s.Create(ctx, "nested/beta", "Beta Topic", ModeManual); err != nil {
		t.Fatalf("Create nested/beta: %v", err)
	}

	list, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 topics (dotdirs skipped), got %d: %+v", len(list), list)
	}
	if list[0].Path != "nested/beta" || list[1].Path != "alpha" {
		t.Fatalf("expected sorted newest-first, got %+v", list)
	}
	if list[0].Mode != ModeManual || list[1].Mode != ModeAuto {
		t.Fatalf("unexpected modes: %+v", list)
	}

	// Update alpha's session later than beta -> alpha becomes Latest().
	t3 := time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return t3 }
	if err := s.SetSession(ctx, "alpha", "amber-otter"); err != nil {
		t.Fatalf("SetSession: %v", err)
	}
	latest, err := s.Latest()
	if err != nil || latest == nil {
		t.Fatalf("Latest: %v, %v", latest, err)
	}
	if latest.Path != "alpha" || latest.Session != "amber-otter" {
		t.Fatalf("expected alpha with session amber-otter, got %+v", latest)
	}

	if err := s.ClearSession("alpha"); err != nil {
		t.Fatalf("ClearSession: %v", err)
	}
	got, err := s.Get("alpha")
	if err != nil {
		t.Fatalf("Get alpha: %v", err)
	}
	if got.Session != "" {
		t.Fatalf("expected session cleared, got %q", got.Session)
	}

	if resolved, err := s.ResolvePath("beta"); err != nil || resolved != "nested/beta" {
		t.Fatalf("ResolvePath(beta) = %q, %v; want nested/beta", resolved, err)
	}
	if err := s.SetMode("alpha", ModeManual); err != nil {
		t.Fatalf("SetMode: %v", err)
	}
	got, _ = s.Get("alpha")
	if got.Mode != ModeManual {
		t.Fatalf("expected manual mode, got %q", got.Mode)
	}
}

func TestStoreNotesAndConfinement(t *testing.T) {
	projectDir := t.TempDir()
	outsideDir := t.TempDir()
	s := NewStore(projectDir)
	ctx := context.Background()

	if _, err := s.Create(ctx, "mem", "Memory", ModeAuto); err != nil {
		t.Fatal(err)
	}

	name, err := s.WriteNote(ctx, "mem", "design", "Design Notes", "Summary of design.", "## Details\n\nBody text.")
	if err != nil {
		t.Fatalf("WriteNote: %v", err)
	}
	if name != "design.md" {
		t.Fatalf("expected design.md, got %q", name)
	}

	notes, err := s.ListNotes("mem")
	if err != nil {
		t.Fatalf("ListNotes: %v", err)
	}
	if len(notes) != 1 || notes[0].Name != "design.md" || notes[0].Summary != "Summary of design." {
		t.Fatalf("unexpected notes manifest: %+v", notes)
	}

	content, err := s.ReadNote("mem", "design")
	if err != nil {
		t.Fatalf("ReadNote: %v", err)
	}
	if content == "" {
		t.Fatalf("expected note content")
	}

	// Reject traversal in note names.
	if _, err := s.ReadNote("mem", "../topic.md"); !errors.Is(err, ErrInvalidNoteName) {
		t.Fatalf("expected ErrInvalidNoteName, got %v", err)
	}

	// Symlink escape inside .topics must fail closed.
	linkPath := filepath.Join(s.Root(), "escape")
	if err := os.Symlink(outsideDir, linkPath); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	if _, err := s.Create(ctx, "escape/pwn", "Escape", ModeAuto); !errors.Is(err, ErrInvalidTopicPath) {
		t.Fatalf("expected symlink escape rejected with ErrInvalidTopicPath, got %v", err)
	}
}

func TestSessionAlias(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"sessions-and-memory", "topic-sessions-and-memory"},
		{"sessions/memory", "topic-sessions-memory"},
		{"Auth / OAuth2 (v2)", "topic-auth-oauth2-v2"},
		{"my_topic/sub_1", "topic-my_topic-sub_1"},
		{"///", "topic-default"},
		{"", "topic-default"},
	}
	for _, tc := range cases {
		got := SessionAlias(tc.in)
		if got != tc.want {
			t.Errorf("SessionAlias(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	longPath := "a/very/deeply/nested/topic/path/that/exceeds/sixty/four/characters/easily"
	gotLong := SessionAlias(longPath)
	if len(gotLong) > 64 {
		t.Fatalf("SessionAlias(long) length = %d, want <= 64 (%q)", len(gotLong), gotLong)
	}
	if gotLong[len(gotLong)-1] == '-' {
		t.Fatalf("SessionAlias(long) should not end with '-', got %q", gotLong)
	}
}
