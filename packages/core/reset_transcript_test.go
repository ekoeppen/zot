package core

import (
	"testing"

	"github.com/patriceckhart/zot/packages/provider"
)

func TestAgentResetTranscriptClearsAndCheckpointsSession(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	sess, err := NewSession(root, cwd, "test", "model", "0.0.1")
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()

	ag := NewAgent(nil, "model", "sys", nil)
	var compactedCalls int
	ag.OnTranscriptCompacted = func(msgs []provider.Message) {
		compactedCalls++
		if err := sess.AppendCompaction(msgs); err != nil {
			t.Fatalf("AppendCompaction: %v", err)
		}
	}

	msg := provider.Message{
		Role:    provider.RoleUser,
		Content: []provider.Content{provider.TextBlock{Text: "hello topic"}},
	}
	ag.SetMessages([]provider.Message{msg})
	if err := sess.AppendMessage(msg); err != nil {
		t.Fatalf("AppendMessage: %v", err)
	}
	ag.QueueMessage("pending follow-up")
	ag.SeedLastTurnUsage(provider.Usage{InputTokens: 123})

	ag.ResetTranscript()

	if got := len(ag.Messages()); got != 0 {
		t.Fatalf("expected 0 messages after ResetTranscript, got %d", got)
	}
	if queued := ag.DrainQueuedMessages(); len(queued) != 0 {
		t.Fatalf("expected 0 queued messages, got %d", len(queued))
	}
	if compactedCalls != 1 {
		t.Fatalf("expected 1 OnTranscriptCompacted call, got %d", compactedCalls)
	}
	if err := sess.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Re-reading the session should yield 0 effective messages after the empty checkpoint.
	// Note: if freshFile && messagesAppended==0, Close() may delete the file; either way
	// no unflushed messages remain.
	_, restored, err := ReadSession(sess.Path)
	if err == nil && len(restored) != 0 {
		t.Fatalf("expected 0 restored messages after reset, got %d", len(restored))
	}
}
