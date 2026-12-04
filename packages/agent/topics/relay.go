package topics

import (
	"context"
	"fmt"
	"strings"

	"github.com/patriceckhart/zot/packages/core"
	"github.com/patriceckhart/zot/packages/provider"
)

const (
	relayMaxSteps      = 8
	relayDefaultTokens = 4096
	relayMaxToolResult = 4000
	relayMaxTranscript = 120000
)

// RelayConfig configures a bounded LLM relay pass that distills an ephemeral
// session transcript into the active topic folder.
type RelayConfig struct {
	Store        *Store
	RelPath      string
	Client       provider.Client
	Model        string
	Messages     []provider.Message
	MaxTokens    int
	Temperature  *float32
	OnUsage      func(provider.Usage)
	IncludeTools bool // include tool calls and results in relayed transcript (default false)
}

// RelayResult summarizes the outcome of a relay pass.
type RelayResult struct {
	Summary string // brief assistant summary of what was saved
	Updated bool   // true if any topic file was modified during the relay
	Skipped bool   // true if there were no messages to relay
}

const relaySystemPrompt = `You are a topic memory curator for zot. Your task is to distill an ephemeral working session into the active topic folder so that the topic remains the sole ground truth and the session buffer can be safely reset.

Use ONLY the provided topic tools to record what matters:
1. Call topic_update_state to refresh state.md (Focus, Progress, Next Steps) so the next session can pick up seamlessly.
2. Call topic_update to record durable goals, decisions (with brief rationale and branch/rev context if relevant), open questions, or preamble summary updates in topic.md. Preserve existing untouched prose; pass append=true for cumulative sections (such as Decisions or Open Questions) and keep parallel branch explorations in separate subsections rather than overwriting them.
3. Call topic_write_note only when there is a substantial deep dive, design spec, or verbatim artifact worth keeping out of topic.md.

Rules:
- Do NOT continue the conversation or answer open user questions.
- Prefer concise, high-signal bullet points over verbose prose.
- If the session had no durable changes worth recording in topic.md, still refresh state.md if focus/next steps changed.
- After making your tool calls, reply with a 1-2 sentence summary of what was saved.`

// Relay runs a bounded LLM pass with only the topic tools to distill
// cfg.Messages into the topic at cfg.RelPath. It does not mutate the caller's
// session or clear state.md's session link; see Save for the full checkpoint.
func Relay(ctx context.Context, cfg RelayConfig) (RelayResult, error) {
	if cfg.Store == nil {
		return RelayResult{}, fmt.Errorf("topic store is nil")
	}
	if strings.TrimSpace(cfg.RelPath) == "" {
		return RelayResult{}, fmt.Errorf("topic path is empty")
	}
	if len(cfg.Messages) == 0 {
		return RelayResult{Skipped: true}, nil
	}
	if cfg.Client == nil {
		return RelayResult{}, fmt.Errorf("provider client is nil")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return RelayResult{}, fmt.Errorf("model is empty")
	}

	topicCtx, err := buildPromptContext(ctx, cfg.Store, cfg.RelPath, false)
	if err != nil {
		return RelayResult{}, fmt.Errorf("build topic context: %w", err)
	}

	tk := NewToolkit(cfg.Store)
	tk.SetActive(cfg.RelPath)
	var updated bool
	tk.SetOnChange(func(_ string) {
		updated = true
	})

	reg := core.Registry{}
	for _, tool := range tk.Tools() {
		reg[tool.Name()] = tool
	}

	maxTokens := cfg.MaxTokens
	if maxTokens <= 0 {
		maxTokens = relayDefaultTokens
	}

	ag := core.NewAgent(cfg.Client, cfg.Model, relaySystemPrompt, reg)
	ag.MaxSteps = relayMaxSteps
	ag.MaxTokens = maxTokens
	ag.Temperature = cfg.Temperature
	ag.OnUsage = cfg.OnUsage

	transcript := serializeRelayTranscript(cfg.Messages, cfg.IncludeTools)
	userPrompt := fmt.Sprintf("%s\n\n<session_transcript>\n%s\n</session_transcript>\n\nDistill the session transcript above into topic %q using the topic tools, then briefly summarize what you saved.", topicCtx, transcript, cfg.RelPath)

	var summaryBuf strings.Builder
	err = ag.Prompt(ctx, userPrompt, nil, func(ev core.AgentEvent) {
		if td, ok := ev.(core.EvTextDelta); ok && td.Delta != "" {
			summaryBuf.WriteString(td.Delta)
		}
	})
	if err != nil {
		return RelayResult{Updated: updated}, err
	}
	return RelayResult{
		Summary: strings.TrimSpace(summaryBuf.String()),
		Updated: updated,
	}, nil
}

// Save runs Relay and, only on success, clears state.md's session link and
// invokes resetBuffer to strip/reset the ephemeral session transcript.
// If Relay fails or is cancelled, state.md's session link and the caller's
// buffer remain untouched so no work is lost.
func Save(ctx context.Context, cfg RelayConfig, resetBuffer func()) (RelayResult, error) {
	res, err := Relay(ctx, cfg)
	if err != nil {
		return res, err
	}
	if err := cfg.Store.ClearSession(cfg.RelPath); err != nil {
		return res, fmt.Errorf("clear topic session link: %w", err)
	}
	if resetBuffer != nil {
		resetBuffer()
	}
	return res, nil
}

func serializeRelayTranscript(msgs []provider.Message, includeTools bool) string {
	var sb strings.Builder
	for _, m := range msgs {
		var body strings.Builder
		for _, c := range m.Content {
			switch v := c.(type) {
			case provider.TextBlock:
				body.WriteString(v.Text)
				body.WriteString("\n")
			case provider.ImageBlock:
				fmt.Fprintf(&body, "[image: %s, %d bytes]\n", v.MimeType, len(v.Data))
			case provider.ToolCallBlock:
				if !includeTools {
					continue
				}
				args := string(v.Arguments)
				if len(args) > relayMaxToolResult {
					args = args[:relayMaxToolResult] + "...(truncated)"
				}
				fmt.Fprintf(&body, "[tool_call %s %s]\n", v.Name, args)
			case provider.ToolResultBlock:
				if !includeTools {
					continue
				}
				for _, inner := range v.Content {
					if tb, ok := inner.(provider.TextBlock); ok {
						text := tb.Text
						if len(text) > relayMaxToolResult {
							text = text[:relayMaxToolResult] + "...(truncated)"
						}
						body.WriteString("[tool_result] ")
						body.WriteString(text)
						body.WriteString("\n")
					}
				}
			}
		}
		if body.Len() == 0 {
			continue
		}
		switch m.Role {
		case provider.RoleUser:
			sb.WriteString("\n--- user ---\n")
		case provider.RoleAssistant:
			sb.WriteString("\n--- assistant ---\n")
		case provider.RoleTool:
			sb.WriteString("\n--- tool ---\n")
		}
		sb.WriteString(body.String())
	}
	s := sb.String()
	if len(s) > relayMaxTranscript {
		s = "...(earlier transcript truncated)...\n" + s[len(s)-relayMaxTranscript:]
	}
	return s
}
