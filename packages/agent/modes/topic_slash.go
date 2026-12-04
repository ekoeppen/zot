package modes

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/patriceckhart/zot/packages/agent/topics"
	"github.com/patriceckhart/zot/packages/provider"
	"github.com/patriceckhart/zot/packages/tui"
)

// renderTopicSummaryLines renders a topic summary Markdown card and wraps
// every styled line to width so long lines do not get clipped by the terminal.
func renderTopicSummaryLines(md string, th tui.Theme, width int) []string {
	rendered := tui.RenderMarkdown(md, th, width)
	raw := strings.Split(strings.TrimRight(rendered, "\n"), "\n")
	if width <= 0 {
		return raw
	}
	lines := make([]string, 0, len(raw))
	for _, l := range raw {
		lines = append(lines, tui.WrapANSILine(l, width)...)
	}
	return lines
}

func (i *Interactive) topicStatusTagLocked() string {
	if i.activeTopic == "" {
		return ""
	}
	mode := i.activeTopicMode
	if mode == "" {
		mode = topics.ModeAuto
	}
	return fmt.Sprintf("topic:%s (%s)", i.activeTopic, mode)
}

func (i *Interactive) refreshTopicSuggestionsLocked() {
	if i.cfg.TopicStore == nil {
		return
	}
	list, err := i.cfg.TopicStore.List()
	if err != nil {
		return
	}
	paths := make([]string, 0, len(list))
	for _, ti := range list {
		paths = append(paths, ti.Path)
	}
	i.suggest.SetTopicPaths(paths)
}

func (i *Interactive) handleTopicSlash(ctx context.Context, rest string) {
	if i.cfg.TopicStore == nil {
		i.mu.Lock()
		i.statusErr = "topics are not configured in this session"
		i.mu.Unlock()
		i.invalidate()
		return
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		list, err := i.cfg.TopicStore.List()
		if err != nil {
			i.mu.Lock()
			i.statusErr = "list topics: " + err.Error()
			i.mu.Unlock()
			i.invalidate()
			return
		}
		i.mu.Lock()
		i.topicDialog.Open(list, i.activeTopic)
		i.mu.Unlock()
		i.invalidate()
		return
	}

	fields := strings.Fields(rest)
	sub := strings.ToLower(fields[0])
	arg := strings.TrimSpace(strings.TrimPrefix(rest, fields[0]))

	switch sub {
	case "off":
		i.deactivateTopic(ctx)
	case "new":
		if arg == "" {
			i.mu.Lock()
			i.statusErr = "usage: /topic new <path> [title]"
			i.mu.Unlock()
			i.invalidate()
			return
		}
		parts := strings.Fields(arg)
		relPath := parts[0]
		title := strings.TrimSpace(strings.TrimPrefix(arg, relPath))
		ti, err := i.cfg.TopicStore.Create(ctx, relPath, title, topics.ModeAuto)
		if err != nil {
			i.mu.Lock()
			i.statusErr = "create topic: " + err.Error()
			i.mu.Unlock()
			i.invalidate()
			return
		}
		i.activateTopic(ctx, ti.Path, false)
	case "capture":
		i.captureTopic(ctx, arg)
	case "mode":
		i.mu.Lock()
		active := i.activeTopic
		curMode := i.activeTopicMode
		i.mu.Unlock()
		if active == "" {
			i.mu.Lock()
			i.statusErr = "no active topic (open one with /topic <path>)"
			i.mu.Unlock()
			i.invalidate()
			return
		}
		if arg == "" {
			i.mu.Lock()
			i.statusOK = fmt.Sprintf("topic %s mode: %s (use /topic mode auto|manual)", active, curMode)
			i.statusErr = ""
			i.mu.Unlock()
			i.invalidate()
			return
		}
		valid, err := topics.ValidateMode(arg)
		if err != nil {
			i.mu.Lock()
			i.statusErr = err.Error()
			i.mu.Unlock()
			i.invalidate()
			return
		}
		if err := i.cfg.TopicStore.SetMode(active, valid); err != nil {
			i.mu.Lock()
			i.statusErr = "set topic mode: " + err.Error()
			i.mu.Unlock()
			i.invalidate()
			return
		}
		if i.cfg.SetTopicRuntime != nil {
			if err := i.cfg.SetTopicRuntime(ctx, active); err != nil {
				i.mu.Lock()
				i.statusErr = "refresh topic runtime: " + err.Error()
				i.mu.Unlock()
				i.invalidate()
				return
			}
		}
		card, _ := topics.FormatSummaryCard(i.cfg.TopicStore, active, "", 0)
		i.mu.Lock()
		i.activeTopicMode = valid
		if card != "" {
			i.topicBannerMD = card
		}
		i.statusOK = fmt.Sprintf("topic %s mode set to %s", active, valid)
		i.statusErr = ""
		i.mu.Unlock()
		i.invalidate()
	case "show":
		i.mu.Lock()
		active := i.activeTopic
		cols := i.lastCols()
		i.mu.Unlock()
		if active == "" {
			i.mu.Lock()
			i.statusErr = "no active topic (open one with /topic <path>)"
			i.mu.Unlock()
			i.invalidate()
			return
		}
		if i.cfg.SetTopicRuntime != nil {
			_ = i.cfg.SetTopicRuntime(ctx, active)
		}
		card, err := topics.FormatSummaryCard(i.cfg.TopicStore, active, "", 0)
		if err != nil {
			i.mu.Lock()
			i.statusErr = "topic show: " + err.Error()
			i.mu.Unlock()
			i.invalidate()
			return
		}
		if cols < 20 {
			cols = 80
		}
		lines := renderTopicSummaryLines(card, i.cfg.Theme, cols)
		i.mu.Lock()
		i.topicBannerMD = card
		i.helpBlock = lines
		i.scrollOffset = 0
		i.mu.Unlock()
		i.invalidate()
	case "edit":
		i.mu.Lock()
		active := i.activeTopic
		i.mu.Unlock()
		if active == "" {
			i.mu.Lock()
			i.statusErr = "no active topic (open one with /topic <path>)"
			i.mu.Unlock()
			i.invalidate()
			return
		}
		fileName := topics.TopicFileName
		if strings.EqualFold(strings.TrimSpace(arg), "state") {
			fileName = topics.StateFileName
		}
		fullPath := filepath.Join(i.cfg.TopicStore.Root(), filepath.FromSlash(active), fileName)
		i.mu.Lock()
		i.statusOK = fmt.Sprintf("topic file: %s (run /topic show after editing to reload)", fullPath)
		i.statusErr = ""
		i.mu.Unlock()
		i.invalidate()
	case "save":
		i.mu.Lock()
		active := i.activeTopic
		i.mu.Unlock()
		if active == "" {
			i.mu.Lock()
			i.statusErr = "no active topic to save"
			i.mu.Unlock()
			i.invalidate()
			return
		}
		if i.cfg.TopicSave == nil {
			i.mu.Lock()
			i.statusErr = "/topic save relay is not configured yet"
			i.mu.Unlock()
			i.invalidate()
			return
		}
		i.runTopicSave(ctx, active)
	default:
		resolved, err := i.cfg.TopicStore.ResolvePath(rest)
		if err != nil {
			i.mu.Lock()
			i.statusErr = err.Error()
			i.mu.Unlock()
			i.invalidate()
			return
		}
		i.activateTopic(ctx, resolved, true)
	}
}

func (i *Interactive) activateTopic(ctx context.Context, relPath string, resumeBuffer bool) {
	i.mu.Lock()
	busy := i.busy
	i.mu.Unlock()
	if busy {
		i.mu.Lock()
		i.statusErr = "agent is busy; wait for the current turn to finish before switching topics"
		i.mu.Unlock()
		i.invalidate()
		return
	}
	i.activateTopicImmediate(ctx, relPath, resumeBuffer)
}

func (i *Interactive) activateTopicImmediate(ctx context.Context, relPath string, resumeBuffer bool) {
	info, err := i.cfg.TopicStore.Get(relPath)
	if err != nil {
		i.mu.Lock()
		i.statusErr = "open topic: " + err.Error()
		i.mu.Unlock()
		i.invalidate()
		return
	}

	var resumedSession string
	var resumedTurns int
	loaded := false

	if resumeBuffer && info.Session != "" && i.cfg.FindSessionByID != nil && i.cfg.LoadSession != nil {
		if sessPath := i.cfg.FindSessionByID(info.Session); sessPath != "" {
			if err := i.cfg.LoadSession(sessPath); err == nil {
				resumedSession = info.Session
				if i.agent != nil {
					resumedTurns = len(i.agent.Messages())
				}
				loaded = true
			}
		}
	}

	if !loaded {
		if i.cfg.OpenNamedSession != nil {
			if err := i.cfg.OpenNamedSession(topics.SessionAlias(info.Path), i.cfg.Provider, i.cfg.Model); err != nil {
				i.mu.Lock()
				i.statusErr = "open topic session: " + err.Error()
				i.mu.Unlock()
				i.invalidate()
				return
			}
		} else if i.cfg.NewSession != nil {
			if err := i.cfg.NewSession(i.cfg.Provider, i.cfg.Model); err != nil {
				i.mu.Lock()
				i.statusErr = "new topic session: " + err.Error()
				i.mu.Unlock()
				i.invalidate()
				return
			}
		} else if i.agent != nil {
			i.agent.SetMessages(nil)
		}
	}

	if i.cfg.SetTopicRuntime != nil {
		if err := i.cfg.SetTopicRuntime(ctx, info.Path); err != nil {
			i.mu.Lock()
			i.statusErr = "activate topic: " + err.Error()
			i.mu.Unlock()
			i.invalidate()
			return
		}
	}

	card, _ := topics.FormatSummaryCard(i.cfg.TopicStore, info.Path, resumedSession, resumedTurns)
	i.mu.Lock()
	i.resetViewStateLocked()
	i.activeTopic = info.Path
	i.activeTopicMode = info.Mode
	i.topicBannerMD = card
	i.statusErr = ""
	if resumedSession != "" {
		i.statusOK = fmt.Sprintf("topic %s (%s) — resumed unflushed session %s", info.Path, info.Mode, resumedSession)
	} else {
		i.statusOK = fmt.Sprintf("topic %s (%s)", info.Path, info.Mode)
	}
	i.mu.Unlock()
	i.invalidate()
}

func (i *Interactive) deactivateTopic(ctx context.Context) {
	i.mu.Lock()
	busy := i.busy
	i.mu.Unlock()
	if busy {
		i.mu.Lock()
		i.statusErr = "agent is busy; wait for the current turn to finish before leaving topic"
		i.mu.Unlock()
		i.invalidate()
		return
	}
	i.deactivateTopicImmediate(ctx)
}

func (i *Interactive) deactivateTopicImmediate(ctx context.Context) {
	if i.cfg.SetTopicRuntime != nil {
		_ = i.cfg.SetTopicRuntime(ctx, "")
	}
	if i.cfg.NewSession != nil {
		_ = i.cfg.NewSession(i.cfg.Provider, i.cfg.Model)
	} else if i.agent != nil {
		i.agent.SetMessages(nil)
	}
	i.mu.Lock()
	i.resetViewStateLocked()
	i.activeTopic = ""
	i.activeTopicMode = ""
	i.topicBannerMD = ""
	i.statusErr = ""
	i.statusOK = "topic mode off (ephemeral session)"
	i.mu.Unlock()
	i.invalidate()
}

func (i *Interactive) resetViewStateLocked() {
	i.view.ForgetShellCWD()
	i.toolCalls = map[string]*tui.ToolCallView{}
	i.toolOrder = nil
	i.toolGate = map[string]int{}
	i.helpBlock = nil
	i.parkedTurn = 0
	i.parkedTotal = 0
	i.scrollOffset = 0
	i.extNotes = nil
	i.startupNotes = nil
	i.resetCompactionCountsLocked()
	i.awaitingInitialUserMessage = false
	i.reloadErrors = nil
	i.view.InvalidateRenderCache()
}

func (i *Interactive) captureTopic(ctx context.Context, arg string) {
	if arg == "" {
		i.mu.Lock()
		i.statusErr = "usage: /topic capture <path> [title]"
		i.mu.Unlock()
		i.invalidate()
		return
	}
	i.mu.Lock()
	busy := i.busy || i.compacting
	active := i.activeTopic
	i.mu.Unlock()
	if busy {
		i.mu.Lock()
		i.statusErr = "wait for the current response to finish before capturing a topic"
		i.mu.Unlock()
		i.invalidate()
		return
	}
	if active != "" {
		i.mu.Lock()
		i.statusErr = fmt.Sprintf("already in topic %s; use /topic new for a fresh topic", active)
		i.mu.Unlock()
		i.invalidate()
		return
	}

	parts := strings.Fields(arg)
	relPath := parts[0]
	title := strings.TrimSpace(strings.TrimPrefix(arg, relPath))
	ti, err := i.cfg.TopicStore.Create(ctx, relPath, title, topics.ModeAuto)
	if err != nil {
		i.mu.Lock()
		i.statusErr = "capture topic: " + err.Error()
		i.mu.Unlock()
		i.invalidate()
		return
	}

	if i.agent != nil && len(i.agent.Messages()) > 0 {
		if i.cfg.FlushSession != nil {
			i.cfg.FlushSession()
		}
		if i.cfg.CurrentSessionIdentity != nil {
			if id, _ := i.cfg.CurrentSessionIdentity(); id != "" {
				_ = i.cfg.TopicStore.SetSession(ctx, ti.Path, id)
			}
		}
	}

	if i.cfg.SetTopicRuntime != nil {
		if err := i.cfg.SetTopicRuntime(ctx, ti.Path); err != nil {
			i.mu.Lock()
			i.statusErr = "activate topic runtime: " + err.Error()
			i.mu.Unlock()
			i.invalidate()
			return
		}
	}

	card, _ := topics.FormatSummaryCard(i.cfg.TopicStore, ti.Path, "", 0)
	i.mu.Lock()
	i.activeTopic = ti.Path
	i.activeTopicMode = ti.Mode
	i.topicBannerMD = card
	i.statusErr = ""
	i.statusOK = fmt.Sprintf("captured session into topic %s (%s)", ti.Path, ti.Mode)
	i.refreshTopicSuggestionsLocked()
	i.mu.Unlock()
	i.invalidate()
}

func (i *Interactive) recordActiveTopicSession(ctx context.Context) {
	i.mu.Lock()
	active := i.activeTopic
	i.mu.Unlock()
	if active == "" || i.cfg.TopicStore == nil || i.cfg.CurrentSessionIdentity == nil {
		return
	}
	id, _ := i.cfg.CurrentSessionIdentity()
	if id == "" {
		return
	}
	_ = i.cfg.TopicStore.SetSession(ctx, active, id)
}

func (i *Interactive) runTopicSave(parent context.Context, relPath string) {
	i.mu.Lock()
	if i.busy {
		i.statusErr = "agent is busy; wait for the current turn to finish before /topic save"
		i.mu.Unlock()
		i.invalidate()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	i.busy = true
	i.cancelTurn = cancel
	i.statusErr = ""
	i.statusOK = fmt.Sprintf("saving session into topic %s...", relPath)
	i.spin.StartFixed("saving topic")
	i.mu.Unlock()
	i.invalidate()

	go func() {
		defer cancel()
		err := i.cfg.TopicSave(ctx, relPath)
		if err != nil {
			i.mu.Lock()
			i.busy = false
			i.cancelTurn = nil
			i.statusOK = ""
			i.statusErr = "topic save: " + err.Error()
			i.mu.Unlock()
			i.invalidate()
			return
		}
		if i.cfg.SetTopicRuntime != nil {
			_ = i.cfg.SetTopicRuntime(parent, relPath)
		}
		card, _ := topics.FormatSummaryCard(i.cfg.TopicStore, relPath, "", 0)
		i.mu.Lock()
		i.busy = false
		i.cancelTurn = nil
		i.resetViewStateLocked()
		i.topicBannerMD = card
		i.statusOK = fmt.Sprintf("saved to topic %s (session buffer reset)", relPath)
		i.mu.Unlock()
		i.invalidate()
	}()
}

// shouldAutoSaveActiveTopicLocked reports whether the currently active topic
// is in auto mode with substantive unflushed turns (>= 2 messages) and a
// configured save relay. Caller must hold i.mu.
func (i *Interactive) shouldAutoSaveActiveTopicLocked() bool {
	if i.activeTopic == "" || i.activeTopicMode != topics.ModeAuto {
		return false
	}
	if i.cfg.TopicSave == nil || i.agent == nil {
		return false
	}
	return len(i.agent.Messages()) >= 2
}

// runAutoTopicSaveCompact replaces generic auto-compaction when an auto-mode
// topic is active, relaying the buffer into the topic, resetting the
// transcript, refreshing the banner, and resuming any pending prompt.
func (i *Interactive) runAutoTopicSaveCompact(parent context.Context, activeTopic string) {
	ctx, cancel := context.WithCancel(parent)
	i.mu.Lock()
	i.busy = true
	i.compacting = true
	i.autoCompacting = true
	i.programOutcome = "working"
	i.syncProgramStatusLocked()
	i.spin.StartFixed("saving topic")
	i.cancelTurn = cancel
	i.statusErr = ""
	i.statusOK = ""
	i.scrollOffset = 0
	i.helpBlock = nil
	i.mu.Unlock()
	i.invalidate()

	go func() {
		defer cancel()
		err := i.cfg.TopicSave(ctx, activeTopic)
		if err == nil && i.cfg.SetTopicRuntime != nil {
			_ = i.cfg.SetTopicRuntime(parent, activeTopic)
		}
		var card string
		if err == nil && i.cfg.TopicStore != nil {
			card, _ = topics.FormatSummaryCard(i.cfg.TopicStore, activeTopic, "", 0)
		}

		i.mu.Lock()
		i.busy = false
		i.compacting = false
		i.autoCompacting = false
		i.resetStreamingStateLocked()
		i.cancelTurn = nil

		var next string
		var nextImages []provider.ImageBlock
		var nextTool *toolPromptRequest
		var hasNext bool
		var resumePending bool

		switch {
		case err != nil && ctx.Err() != nil:
			i.statusErr = ""
			i.statusOK = "auto topic save cancelled"
			i.queued = nil
			i.clearPendingCompactTurnLocked()
			if i.agent != nil {
				i.agent.DrainQueuedMessages()
			}
		case err != nil:
			i.statusErr = "auto topic save failed: " + err.Error()
			i.statusOK = ""
			i.queued = nil
			i.clearPendingCompactTurnLocked()
			if i.agent != nil {
				i.agent.DrainQueuedMessages()
			}
		default:
			i.resetViewStateLocked()
			if card != "" {
				i.topicBannerMD = card
			}
			i.lastCtxInput = 0
			i.statusErr = ""
			if i.pendingPostCompactNote != "" {
				i.statusOK = fmt.Sprintf("saved to topic %s; continuing", activeTopic)
			} else {
				i.statusOK = fmt.Sprintf("auto-saved to topic %s (context reset)", activeTopic)
			}
			i.pendingPostCompactNote = ""
			switch {
			case i.hasPendingCompactPrompt:
				resumePending = true
				next = i.pendingCompactPrompt
				nextImages = i.pendingCompactImages
				nextTool = i.pendingCompactTool
				i.pendingCompactTool = nil
				i.pendingCompactPrompt = ""
				i.pendingCompactImages = nil
				i.hasPendingCompactPrompt = false
				hasNext = true
			case len(i.queued) > 0:
				next, nextImages = i.queued[0].Text, i.queued[0].Images
				i.queued = i.queued[1:]
				hasNext = true
			}
		}
		i.finishProgramStatusLocked(ctx, err, hasNext)
		i.mu.Unlock()
		i.invalidate()

		if hasNext {
			p := i.runCtx
			if p == nil {
				p = context.Background()
			}
			if resumePending {
				i.startTurnRequestWithPrelude(p, next, nextImages, false, nextTool, false)
			} else {
				i.startTurnWithPrelude(p, next, nextImages, nextTool)
			}
		}
	}()
}
