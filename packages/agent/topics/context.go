package topics

import (
	"context"
	"fmt"
	"strings"
)

// BuildPromptContext assembles the system-prompt context block for an active
// topic: topic.md, state.md, compact notes/ manifest, parent-repo VCS drift
// notice, and mode + branch/revision guidance.
func BuildPromptContext(ctx context.Context, s *Store, relPath string) (string, error) {
	return buildPromptContext(ctx, s, relPath, true)
}

func buildPromptContext(ctx context.Context, s *Store, relPath string, includeGuidance bool) (string, error) {
	info, err := s.Get(relPath)
	if err != nil {
		return "", err
	}
	tdoc, err := s.ReadTopicDoc(info.Path)
	if err != nil {
		return "", err
	}
	sdoc, err := s.ReadStateDoc(info.Path)
	if err != nil {
		return "", err
	}
	notes, err := s.ListNotes(info.Path)
	if err != nil {
		return "", err
	}
	curProv := DetectProvenance(ctx, s.ProjectDir())

	var b strings.Builder
	fmt.Fprintf(&b, "## Active Topic: %s (%s)\n\n", info.Title, info.Path)
	fmt.Fprintf(&b, "- **Path:** `.topics/%s`\n", info.Path)
	fmt.Fprintf(&b, "- **Mode:** `%s`\n", info.Mode)
	if info.Status != "" {
		fmt.Fprintf(&b, "- **Status:** %s\n", info.Status)
	}
	if info.Branch != "" || info.Rev != "" {
		fmt.Fprintf(&b, "- **Topic recorded VCS:** branch `%s`, rev `%s`\n", info.Branch, info.Rev)
	}
	if !curProv.IsEmpty() {
		fmt.Fprintf(&b, "- **Current working copy VCS:** branch `%s`, rev `%s`\n", curProv.Branch, curProv.Rev)
		if (info.Branch != "" && curProv.Branch != "" && info.Branch != curProv.Branch) ||
			(info.Rev != "" && curProv.Rev != "" && info.Rev != curProv.Rev) {
			b.WriteString("- **Drift notice:** Working copy branch/revision differs from the topic's last recorded context. Verify assumptions against the current checkout before relying on branch-specific notes.\n")
		}
	}

	b.WriteString("\n### topic.md\n\n")
	b.WriteString(strings.TrimSpace(tdoc.String()))
	b.WriteString("\n")

	if stateStr := strings.TrimSpace(sdoc.String()); stateStr != "" {
		b.WriteString("\n### state.md\n\n")
		b.WriteString(stateStr)
		b.WriteString("\n")
	}

	if len(notes) > 0 {
		b.WriteString("\n### Available Notes (load on demand via `topic_read_note`)\n\n")
		for _, n := range notes {
			fmt.Fprintf(&b, "- `notes/%s`: %s\n", n.Name, n.Summary)
		}
	}

	if includeGuidance {
		b.WriteString("\n### Topic Update Guidance\n\n")
		if info.Mode == ModeAuto {
			b.WriteString("- **Auto mode is active:** Quietly keep `state.md` updated when focus, progress, or next steps shift; record settled decisions in `topic.md`; place substantial deep dives or verbatim artifacts in `notes/` via topic tools.\n")
		} else {
			b.WriteString("- **Manual mode is active:** Do not modify topic files unless the user explicitly asks you to record something or runs `/topic save`.\n")
		}
		b.WriteString("- Make targeted section updates rather than rewriting untouched human prose; pass `append: true` on cumulative `topic.md` sections (such as `Decisions` or `Open Questions`) so existing entries are preserved.\n")
		b.WriteString("- **Branch & revision context:** `.topics/` is shared across working-copy checkouts (and may be its own VCS repo). Attribute branch-specific designs, trade-offs, and test results to the parent repo's branch/bookmark and revision, keep mainline separate from experiments, and preserve parallel explorations in separate subsections rather than overwriting them.\n")
	}

	return b.String(), nil
}

// FormatSummaryCard renders a concise Markdown summary card for display in the
// TUI when opening a topic or after /topic save.
func FormatSummaryCard(s *Store, relPath, resumedSession string, resumedTurns int) (string, error) {
	info, err := s.Get(relPath)
	if err != nil {
		return "", err
	}
	tdoc, err := s.ReadTopicDoc(info.Path)
	if err != nil {
		return "", err
	}
	sdoc, err := s.ReadStateDoc(info.Path)
	if err != nil {
		return "", err
	}
	notes, err := s.ListNotes(info.Path)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "### Topic: %s (`%s`)\n\n", info.Title, info.Path)

	var meta []string
	if info.Status != "" {
		meta = append(meta, "status: "+info.Status)
	}
	meta = append(meta, "mode: "+info.Mode)
	if info.Branch != "" {
		if info.Rev != "" {
			meta = append(meta, fmt.Sprintf("branch: %s (%s)", info.Branch, info.Rev))
		} else {
			meta = append(meta, "branch: "+info.Branch)
		}
	}
	if len(meta) > 0 {
		fmt.Fprintf(&b, "*%s*\n\n", strings.Join(meta, " · "))
	}

	if preamble := strings.TrimSpace(tdoc.Preamble); preamble != "" {
		b.WriteString(preamble)
		b.WriteString("\n\n")
	}

	if focus, ok := sdoc.GetSection("Focus"); ok && strings.TrimSpace(focus) != "" {
		fmt.Fprintf(&b, "**Focus:** %s\n\n", strings.TrimSpace(focus))
	}
	if next, ok := sdoc.GetSection("Next Steps"); ok && strings.TrimSpace(next) != "" {
		b.WriteString("**Next Steps:**\n")
		b.WriteString(strings.TrimSpace(next))
		b.WriteString("\n\n")
	}

	if len(notes) > 0 {
		names := make([]string, 0, len(notes))
		for _, n := range notes {
			names = append(names, strings.TrimSuffix(n.Name, ".md"))
		}
		fmt.Fprintf(&b, "**Notes (%d):** %s\n", len(notes), strings.Join(names, ", "))
	}

	if resumedSession != "" {
		fmt.Fprintf(&b, "**Buffer:** resumed unflushed session `%s` (%d turns)\n", resumedSession, resumedTurns)
	} else {
		b.WriteString("**Buffer:** clean\n")
	}

	return strings.TrimRight(b.String(), "\n") + "\n", nil
}
