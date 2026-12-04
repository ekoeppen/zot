package topics

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/patriceckhart/zot/packages/core"
	"github.com/patriceckhart/zot/packages/provider"
)

// Toolkit holds the active topic binding and exposes core.Tool implementations
// for reading notes and making targeted updates to topic.md, state.md, and
// notes/*.md.
type Toolkit struct {
	store    *Store
	mu       sync.RWMutex
	active   string
	onChange func(relPath string)
}

// NewToolkit creates a Toolkit backed by store.
func NewToolkit(store *Store) *Toolkit {
	return &Toolkit{store: store}
}

// SetOnChange registers an optional callback invoked after a mutating topic
// tool writes to disk.
func (tk *Toolkit) SetOnChange(fn func(relPath string)) {
	tk.mu.Lock()
	tk.onChange = fn
	tk.mu.Unlock()
}

// SetActive sets the active topic path (empty string disables topic tools).
func (tk *Toolkit) SetActive(relPath string) {
	tk.mu.Lock()
	tk.active = relPath
	tk.mu.Unlock()
}

// Active returns the currently active topic path (or empty string if none).
func (tk *Toolkit) Active() string {
	tk.mu.RLock()
	defer tk.mu.RUnlock()
	return tk.active
}

func (tk *Toolkit) notifyChanged(relPath string) {
	tk.mu.RLock()
	fn := tk.onChange
	tk.mu.RUnlock()
	if fn != nil {
		fn(relPath)
	}
}

// Tools returns the topic tools to register when a topic is active.
func (tk *Toolkit) Tools() []core.Tool {
	return []core.Tool{
		&readNoteTool{tk: tk},
		&updateStateTool{tk: tk},
		&updateTopicTool{tk: tk},
		&writeNoteTool{tk: tk},
	}
}

// ToolNames returns the names of all tools produced by Toolkit.Tools().
func ToolNames() []string {
	return []string{
		"topic_read_note",
		"topic_update_state",
		"topic_update",
		"topic_write_note",
	}
}

func errResult(msg string) core.ToolResult {
	return core.ToolResult{
		IsError: true,
		Content: []provider.Content{provider.TextBlock{Text: msg}},
	}
}

func textResult(msg string) core.ToolResult {
	return core.ToolResult{
		Content: []provider.Content{provider.TextBlock{Text: msg}},
	}
}

// ---- topic_read_note ----

type readNoteTool struct{ tk *Toolkit }

func (*readNoteTool) Name() string { return "topic_read_note" }
func (*readNoteTool) Description() string {
	return "Read a note file from the active topic's notes/ directory."
}
func (*readNoteTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","description":"Note filename (with or without .md), e.g. 'ux-and-commands.md'"}},"required":["name"]}`)
}

func (t *readNoteTool) Execute(_ context.Context, args json.RawMessage, _ func(string)) (core.ToolResult, error) {
	active := t.tk.Active()
	if active == "" {
		return errResult("topic_read_note: no active topic"), nil
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return errResult("topic_read_note: invalid args: " + err.Error()), nil
	}
	content, err := t.tk.store.ReadNote(active, in.Name)
	if err != nil {
		return errResult("topic_read_note: " + err.Error()), nil
	}
	return textResult(content), nil
}

// ---- topic_update_state ----

type updateStateTool struct{ tk *Toolkit }

func (*updateStateTool) Name() string { return "topic_update_state" }
func (*updateStateTool) Description() string {
	return "Update or append a ## section in the active topic's state.md (e.g. Focus, Progress, Next Steps). Automatically refreshes updated timestamp and parent-repo VCS provenance."
}
func (*updateStateTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"section":{"type":"string","description":"Section heading without ##, e.g. 'Focus', 'Progress', or 'Next Steps'"},"content":{"type":"string","description":"Markdown body for the section"},"append":{"type":"boolean","description":"If true, append to existing section instead of replacing it"}},"required":["section","content"]}`)
}

func (t *updateStateTool) Execute(ctx context.Context, args json.RawMessage, _ func(string)) (core.ToolResult, error) {
	active := t.tk.Active()
	if active == "" {
		return errResult("topic_update_state: no active topic"), nil
	}
	var in struct {
		Section string `json:"section"`
		Content string `json:"content"`
		Append  bool   `json:"append"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return errResult("topic_update_state: invalid args: " + err.Error()), nil
	}
	if strings.TrimSpace(in.Section) == "" {
		return errResult("topic_update_state: section is required"), nil
	}

	doc, err := t.tk.store.ReadStateDoc(active)
	if err != nil {
		return errResult("topic_update_state: " + err.Error()), nil
	}
	doc.SetAttr("updated", t.tk.store.now().UTC().Format(time.RFC3339))
	if prov := DetectProvenance(ctx, t.tk.store.ProjectDir()); !prov.IsEmpty() {
		if prov.Branch != "" {
			doc.SetAttr("branch", prov.Branch)
		}
		if prov.Rev != "" {
			doc.SetAttr("rev", prov.Rev)
		}
	}
	if in.Append {
		doc.AppendSection(in.Section, in.Content)
	} else {
		doc.UpdateSection(in.Section, in.Content)
	}
	if err := t.tk.store.WriteStateDoc(active, doc); err != nil {
		return errResult("topic_update_state: " + err.Error()), nil
	}
	t.tk.notifyChanged(active)
	return textResult(fmt.Sprintf("Updated state.md section %q in topic %s", in.Section, active)), nil
}

// ---- topic_update ----

type updateTopicTool struct{ tk *Toolkit }

func (*updateTopicTool) Name() string { return "topic_update" }
func (*updateTopicTool) Description() string {
	return "Make targeted updates to the active topic's topic.md (update/append a ## section, set a frontmatter attribute like status/title/tags, or update the summary preamble) without rewriting untouched prose. Replaces a section by default; use append=true for cumulative sections like Decisions or Open Questions. Automatically refreshes updated timestamp and parent-repo VCS provenance."
}
func (*updateTopicTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"section":{"type":"string","description":"Optional ## section heading to update or append"},"content":{"type":"string","description":"Markdown body for the section"},"append":{"type":"boolean","description":"If true, append to the section instead of replacing it. Use true for cumulative sections like Decisions or Open Questions so prior entries are preserved."},"preamble":{"type":"string","description":"Optional replacement summary preamble before the first ## heading"},"attr_key":{"type":"string","description":"Optional frontmatter key to set (e.g. status, title, tags). Common status values: active, closed."},"attr_value":{"type":"string","description":"Value for attr_key"}}}`)
}

func (t *updateTopicTool) Execute(ctx context.Context, args json.RawMessage, _ func(string)) (core.ToolResult, error) {
	active := t.tk.Active()
	if active == "" {
		return errResult("topic_update: no active topic"), nil
	}
	var in struct {
		Section   string `json:"section"`
		Content   string `json:"content"`
		Append    bool   `json:"append"`
		Preamble  string `json:"preamble"`
		AttrKey   string `json:"attr_key"`
		AttrValue string `json:"attr_value"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return errResult("topic_update: invalid args: " + err.Error()), nil
	}
	if strings.TrimSpace(in.Section) == "" && strings.TrimSpace(in.Preamble) == "" && strings.TrimSpace(in.AttrKey) == "" {
		return errResult("topic_update: provide at least one of section, preamble, or attr_key"), nil
	}
	if strings.EqualFold(strings.TrimSpace(in.AttrKey), "mode") {
		return errResult("topic_update: mode must be changed by the user via /topic mode"), nil
	}

	doc, err := t.tk.store.ReadTopicDoc(active)
	if err != nil {
		return errResult("topic_update: " + err.Error()), nil
	}
	if k := strings.TrimSpace(in.AttrKey); k != "" {
		doc.SetAttr(k, strings.TrimSpace(in.AttrValue))
	}
	if strings.TrimSpace(in.Preamble) != "" {
		doc.Preamble = trimSectionBody(in.Preamble)
	}
	if sec := strings.TrimSpace(in.Section); sec != "" {
		if in.Append {
			doc.AppendSection(sec, in.Content)
		} else {
			doc.UpdateSection(sec, in.Content)
		}
	}

	doc.SetAttr("updated", t.tk.store.now().UTC().Format(time.RFC3339))
	if prov := DetectProvenance(ctx, t.tk.store.ProjectDir()); !prov.IsEmpty() {
		if prov.Branch != "" {
			doc.SetAttr("branch", prov.Branch)
		}
		if prov.Rev != "" {
			doc.SetAttr("rev", prov.Rev)
		}
	}
	if err := t.tk.store.WriteTopicDoc(active, doc); err != nil {
		return errResult("topic_update: " + err.Error()), nil
	}
	t.tk.notifyChanged(active)
	return textResult(fmt.Sprintf("Updated topic.md in topic %s", active)), nil
}

// ---- topic_write_note ----

type writeNoteTool struct{ tk *Toolkit }

func (*writeNoteTool) Name() string { return "topic_write_note" }
func (*writeNoteTool) Description() string {
	return "Create or update a deep-dive note file in the active topic's notes/ directory. Automatically refreshes updated timestamp and parent-repo VCS provenance."
}
func (*writeNoteTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","description":"Note filename (with or without .md), e.g. 'benchmarks'"},"title":{"type":"string","description":"Human-readable title"},"summary":{"type":"string","description":"One-line summary for the topic notes manifest"},"body":{"type":"string","description":"Markdown body of the note"}},"required":["name","summary","body"]}`)
}

func (t *writeNoteTool) Execute(ctx context.Context, args json.RawMessage, _ func(string)) (core.ToolResult, error) {
	active := t.tk.Active()
	if active == "" {
		return errResult("topic_write_note: no active topic"), nil
	}
	var in struct {
		Name    string `json:"name"`
		Title   string `json:"title"`
		Summary string `json:"summary"`
		Body    string `json:"body"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return errResult("topic_write_note: invalid args: " + err.Error()), nil
	}
	written, err := t.tk.store.WriteNote(ctx, active, in.Name, in.Title, in.Summary, in.Body)
	if err != nil {
		return errResult("topic_write_note: " + err.Error()), nil
	}
	t.tk.notifyChanged(active)
	return textResult(fmt.Sprintf("Wrote notes/%s in topic %s", written, active)), nil
}
