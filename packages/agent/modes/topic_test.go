package modes

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/patriceckhart/zot/packages/agent/topics"
	"github.com/patriceckhart/zot/packages/core"
	"github.com/patriceckhart/zot/packages/provider"
	"github.com/patriceckhart/zot/packages/tui"
)

func TestTopicDialogFilterAndSelect(t *testing.T) {
	var dlg topicDialog
	list := []topics.TopicInfo{
		{Path: "sessions/memory", Title: "Memory Design", Mode: topics.ModeAuto, Status: "exploring", Updated: time.Now()},
		{Path: "providers/gemini", Title: "Gemini Routing", Mode: topics.ModeManual, Status: "active", Updated: time.Now().Add(-time.Hour)},
	}
	dlg.Open(list, "providers/gemini")
	if !dlg.Active() {
		t.Fatalf("expected dialog active")
	}
	if dlg.cursor != 1 {
		t.Fatalf("expected cursor on current topic (1), got %d", dlg.cursor)
	}

	// Type "mem" to filter down to sessions/memory.
	for _, r := range "mem" {
		dlg.HandleKey(tui.Key{Kind: tui.KeyRune, Rune: r})
	}
	if len(dlg.filtered) != 1 || dlg.filtered[0].Path != "sessions/memory" {
		t.Fatalf("expected filtered to sessions/memory, got %+v", dlg.filtered)
	}

	act := dlg.HandleKey(tui.Key{Kind: tui.KeyEnter})
	if !act.Select || act.Path != "sessions/memory" {
		t.Fatalf("expected select sessions/memory, got %+v", act)
	}
	if dlg.Active() {
		t.Fatalf("expected dialog closed after Enter")
	}
}

func TestSlashSuggestTopicSubcommandsAndPaths(t *testing.T) {
	s := newSlashSuggester()
	s.SetTopicPaths([]string{"sessions/memory", "providers/gemini"})

	matches := s.matches("/topic ")
	if len(matches) < len(topicSlashCommands)+2 {
		t.Fatalf("expected subcommands + 2 topic paths, got %d", len(matches))
	}

	pathMatches := s.matches("/topic sess")
	if len(pathMatches) != 1 || pathMatches[0].Name != "/topic sessions/memory" {
		t.Fatalf("expected /topic sessions/memory, got %+v", pathMatches)
	}

	subMatches := s.matches("/topic sa")
	if len(subMatches) != 1 || subMatches[0].Name != "/topic save" {
		t.Fatalf("expected /topic save, got %+v", subMatches)
	}

	capMatches := s.matches("/topic cap")
	if len(capMatches) != 1 || capMatches[0].Name != "/topic capture" {
		t.Fatalf("expected /topic capture, got %+v", capMatches)
	}
}

func newTestTopicInteractive(t *testing.T, saveFn func(ctx context.Context, relPath string) error) (*Interactive, *topics.Store) {
	t.Helper()
	dir := t.TempDir()
	store := topics.NewStore(dir)
	if _, err := store.Create(context.Background(), "alpha", "Alpha", topics.ModeAuto); err != nil {
		t.Fatalf("create alpha: %v", err)
	}
	if _, err := store.Create(context.Background(), "beta", "Beta", topics.ModeManual); err != nil {
		t.Fatalf("create beta: %v", err)
	}
	ag := &core.Agent{}
	ag.SetMessages([]provider.Message{
		{Role: provider.RoleUser, Content: []provider.Content{provider.TextBlock{Text: "hello"}}},
		{Role: provider.RoleAssistant, Content: []provider.Content{provider.TextBlock{Text: "world"}}},
	})
	inter := NewInteractive(InteractiveConfig{
		Agent:      ag,
		CWD:        dir,
		TopicStore: store,
		TopicSave:  saveFn,
	})
	return inter, store
}

func TestSwitchAndDeactivatePreserveUnflushedSession(t *testing.T) {
	savedCh := make(chan string, 4)
	inter, _ := newTestTopicInteractive(t, func(ctx context.Context, relPath string) error {
		savedCh <- relPath
		return nil
	})

	// Activate alpha (auto mode) with 2 existing messages.
	inter.mu.Lock()
	inter.activeTopic = "alpha"
	inter.activeTopicMode = topics.ModeAuto
	inter.mu.Unlock()

	// Switching from alpha (auto) to beta should NOT auto-save alpha;
	// its unflushed session remains resumable.
	inter.activateTopic(context.Background(), "beta", false)
	inter.mu.Lock()
	active := inter.activeTopic
	inter.mu.Unlock()
	if active != "beta" {
		t.Fatalf("expected activeTopic beta, got %q", active)
	}
	select {
	case got := <-savedCh:
		t.Fatalf("expected no auto-save on topic switch, got %q", got)
	default:
	}

	// Deactivating an auto-mode topic also should NOT auto-save.
	inter.mu.Lock()
	inter.activeTopic = "alpha"
	inter.activeTopicMode = topics.ModeAuto
	inter.mu.Unlock()
	inter.agent.SetMessages([]provider.Message{
		{Role: provider.RoleUser, Content: []provider.Content{provider.TextBlock{Text: "q"}}},
		{Role: provider.RoleAssistant, Content: []provider.Content{provider.TextBlock{Text: "a"}}},
	})
	inter.deactivateTopic(context.Background())
	select {
	case got := <-savedCh:
		t.Fatalf("expected no auto-save on deactivateTopic, got %q", got)
	default:
	}
}

func TestAutoCompactRoutesToTopicSaveInAutoMode(t *testing.T) {
	savedCh := make(chan string, 2)
	inter, _ := newTestTopicInteractive(t, func(ctx context.Context, relPath string) error {
		savedCh <- relPath
		return nil
	})
	inter.mu.Lock()
	inter.activeTopic = "alpha"
	inter.activeTopicMode = topics.ModeAuto
	inter.mu.Unlock()

	inter.runCompact(context.Background(), true)
	select {
	case got := <-savedCh:
		if got != "alpha" {
			t.Fatalf("expected auto-compact to save alpha, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for auto-compact topic save")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		inter.mu.Lock()
		busy := inter.busy
		compacting := inter.compacting
		inter.mu.Unlock()
		if !busy && !compacting {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	inter.mu.Lock()
	if inter.busy || inter.compacting || inter.autoCompacting {
		t.Fatalf("expected compact flags cleared after auto topic save")
	}
	inter.mu.Unlock()
}

func TestTopicCaptureAttachesUnscopedSessionInPlace(t *testing.T) {
	dir := t.TempDir()
	store := topics.NewStore(dir)
	ag := &core.Agent{}
	ag.SetMessages([]provider.Message{
		{Role: provider.RoleUser, Content: []provider.Content{provider.TextBlock{Text: "investigate bug"}}},
		{Role: provider.RoleAssistant, Content: []provider.Content{provider.TextBlock{Text: "found root cause"}}},
	})

	var (
		flushed     bool
		runtimePath string
		openedNamed bool
		saveCalled  bool
	)
	inter := NewInteractive(InteractiveConfig{
		Agent:      ag,
		CWD:        dir,
		TopicStore: store,
		FlushSession: func() {
			flushed = true
		},
		CurrentSessionIdentity: func() (string, string) {
			return "sess-ephemeral-123", ""
		},
		SetTopicRuntime: func(ctx context.Context, relPath string) error {
			runtimePath = relPath
			return nil
		},
		OpenNamedSession: func(name, providerName, model string) error {
			openedNamed = true
			return nil
		},
		TopicSave: func(ctx context.Context, relPath string) error {
			saveCalled = true
			return nil
		},
	})

	inter.handleTopicSlash(context.Background(), "capture bugs/root-cause Root Cause Investigation")

	inter.mu.Lock()
	active := inter.activeTopic
	mode := inter.activeTopicMode
	statusErr := inter.statusErr
	statusOK := inter.statusOK
	inter.mu.Unlock()

	if statusErr != "" {
		t.Fatalf("unexpected statusErr: %q", statusErr)
	}
	if active != "bugs/root-cause" {
		t.Fatalf("expected activeTopic bugs/root-cause, got %q", active)
	}
	if mode != topics.ModeAuto {
		t.Fatalf("expected ModeAuto, got %q", mode)
	}
	if statusOK == "" {
		t.Fatalf("expected statusOK to be populated")
	}
	if !flushed {
		t.Fatalf("expected FlushSession to be called")
	}
	if runtimePath != "bugs/root-cause" {
		t.Fatalf("expected SetTopicRuntime(bugs/root-cause), got %q", runtimePath)
	}
	if openedNamed {
		t.Fatalf("expected capture not to open a fresh named session")
	}
	if saveCalled {
		t.Fatalf("expected capture not to trigger TopicSave")
	}
	if got := len(ag.Messages()); got != 2 {
		t.Fatalf("expected 2 preserved messages, got %d", got)
	}

	info, err := store.Get("bugs/root-cause")
	if err != nil {
		t.Fatalf("store.Get: %v", err)
	}
	if info.Title != "Root Cause Investigation" {
		t.Fatalf("expected title %q, got %q", "Root Cause Investigation", info.Title)
	}
	if info.Session != "sess-ephemeral-123" {
		t.Fatalf("expected state.md session %q, got %q", "sess-ephemeral-123", info.Session)
	}
}

func TestTopicCaptureRejectsActiveTopicAndBadArgs(t *testing.T) {
	inter, store := newTestTopicInteractive(t, nil)

	// Missing path.
	inter.handleTopicSlash(context.Background(), "capture")
	inter.mu.Lock()
	errMsg := inter.statusErr
	inter.mu.Unlock()
	if errMsg == "" {
		t.Fatalf("expected error for missing path")
	}

	// Existing topic path.
	inter.handleTopicSlash(context.Background(), "capture alpha")
	inter.mu.Lock()
	errMsg = inter.statusErr
	inter.mu.Unlock()
	if errMsg == "" {
		t.Fatalf("expected error when target topic already exists")
	}

	// Already inside an active topic.
	inter.mu.Lock()
	inter.activeTopic = "alpha"
	inter.activeTopicMode = topics.ModeAuto
	inter.statusErr = ""
	inter.mu.Unlock()
	inter.handleTopicSlash(context.Background(), "capture gamma")
	inter.mu.Lock()
	errMsg = inter.statusErr
	active := inter.activeTopic
	inter.mu.Unlock()
	if errMsg == "" {
		t.Fatalf("expected error when already in an active topic")
	}
	if active != "alpha" {
		t.Fatalf("expected activeTopic to remain alpha, got %q", active)
	}
	if _, err := store.Get("gamma"); err == nil {
		t.Fatalf("expected gamma not to be created when already in an active topic")
	}
}

func TestRenderTopicSummaryLinesWrapsLongLines(t *testing.T) {
	md := "### Topic: Long Title (`sessions/memory`)\n\n" +
		"**Focus:** Investigate why long topic summary lines were getting truncated instead of wrapping cleanly across narrow terminal widths.\n\n" +
		"- First bullet with enough words to force multiple wrapped rows in a narrow viewport.\n"
	const width = 40
	lines := renderTopicSummaryLines(md, tui.Dark, width)
	if len(lines) <= 5 {
		t.Fatalf("expected wrapped output with >5 lines at width %d, got %d: %#v", width, len(lines), lines)
	}
	plain := make([]string, len(lines))
	for idx, l := range lines {
		p := stripTestANSI(l)
		plain[idx] = p
		if w := len([]rune(p)); w > width {
			t.Fatalf("line %d exceeds width %d (got %d): %q", idx, width, w, p)
		}
	}
	joined := strings.Join(plain, " ")
	for _, want := range []string{"Investigate", "truncated", "viewport."} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected wrapped output to preserve %q, got %q", want, joined)
		}
	}
}

func stripTestANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j < len(s) {
				i = j + 1
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
