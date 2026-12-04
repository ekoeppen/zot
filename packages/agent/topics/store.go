package topics

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	TopicsDirName = ".topics"
	TopicFileName = "topic.md"
	StateFileName = "state.md"
	NotesDirName  = "notes"

	ModeAuto   = "auto"
	ModeManual = "manual"
)

var (
	// ErrInvalidTopicPath indicates a malformed or out-of-bounds topic path.
	ErrInvalidTopicPath = errors.New("invalid topic path")
	// ErrInvalidNoteName indicates a malformed or out-of-bounds note filename.
	ErrInvalidNoteName = errors.New("invalid note name")
	// ErrTopicExists indicates a topic already exists at the requested path.
	ErrTopicExists = errors.New("topic already exists")
	// ErrTopicNotFound indicates no topic exists at the requested path.
	ErrTopicNotFound = errors.New("topic not found")
	// ErrInvalidMode indicates an unsupported topic update mode.
	ErrInvalidMode = errors.New("invalid topic mode (expected auto or manual)")
)

// TopicInfo holds summary metadata for a single topic folder.
type TopicInfo struct {
	Path       string // normalized forward-slash path relative to .topics/
	Title      string
	Status     string
	Mode       string    // "auto" or "manual"
	Updated    time.Time // best-effort timestamp (state.md / topic.md / mtime)
	UpdatedRaw string
	Branch     string
	Rev        string
	Session    string // unflushed session ID from state.md, if any
	Tags       []string
}

// NoteInfo holds compact manifest metadata for a file in notes/*.md.
type NoteInfo struct {
	Name    string // filename such as "ux-and-commands.md"
	Title   string
	Summary string
	Updated string
}

// Store manages project-local topics under <projectDir>/.topics/.
type Store struct {
	projectDir string
	root       string
	now        func() time.Time
}

// NewStore creates a Store rooted at <projectDir>/.topics.
func NewStore(projectDir string) *Store {
	clean := filepath.Clean(projectDir)
	return &Store{
		projectDir: clean,
		root:       filepath.Join(clean, TopicsDirName),
		now:        func() time.Time { return time.Now().UTC() },
	}
}

// ProjectDir returns the parent project directory.
func (s *Store) ProjectDir() string { return s.projectDir }

// Root returns the .topics directory path.
func (s *Store) Root() string { return s.root }

// Exists reports whether the .topics directory currently exists.
func (s *Store) Exists() bool {
	info, err := os.Stat(s.root)
	return err == nil && info.IsDir()
}

// NormalizeTopicPath validates and normalizes a relative topic path (using
// forward slashes). It rejects empty paths, absolute paths, parent traversals,
// and dot-prefixed segments (such as .git or .jj).
func NormalizeTopicPath(relPath string) (string, error) {
	p := strings.TrimSpace(relPath)
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.Trim(p, "/")
	if p == "" {
		return "", fmt.Errorf("%w: empty path", ErrInvalidTopicPath)
	}
	if strings.HasPrefix(relPath, "/") || filepath.IsAbs(relPath) {
		return "", fmt.Errorf("%w: path must be relative", ErrInvalidTopicPath)
	}
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("%w: path escapes .topics", ErrInvalidTopicPath)
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return "", fmt.Errorf("%w: invalid segment %q", ErrInvalidTopicPath, seg)
		}
	}
	return cleaned, nil
}

// ValidateMode checks that mode is either ModeAuto or ModeManual.
func ValidateMode(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ModeAuto:
		return ModeAuto, nil
	case ModeManual:
		return ModeManual, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidMode, mode)
	}
}

// resolveTopicDir validates relPath and ensures the resolved path (following
// symlinks on existing ancestors) stays strictly inside s.root.
func (s *Store) resolveTopicDir(relPath string) (string, string, error) {
	norm, err := NormalizeTopicPath(relPath)
	if err != nil {
		return "", "", err
	}
	target := filepath.Join(s.root, filepath.FromSlash(norm))
	if err := s.ensureConfined(target); err != nil {
		return "", "", err
	}
	return norm, target, nil
}

// ensureConfined verifies that target (after resolving symlinks on its deepest
// existing ancestor) resides strictly within s.root. Fails closed on error.
func (s *Store) ensureConfined(target string) error {
	rootReal, err := resolveRealPath(s.root)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidTopicPath, err)
	}
	targetReal, err := resolveRealPath(target)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidTopicPath, err)
	}
	rel, relErr := filepath.Rel(rootReal, targetReal)
	if relErr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%w: path escapes .topics root", ErrInvalidTopicPath)
	}
	return nil
}

// resolveRealPath resolves symlinks on the deepest existing ancestor of p and
// reattaches any non-existent trailing path components.
func resolveRealPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	probe := abs
	var trailing []string
	for {
		resolved, err := filepath.EvalSymlinks(probe)
		if err == nil {
			rebuilt := resolved
			for i := len(trailing) - 1; i >= 0; i-- {
				rebuilt = filepath.Join(rebuilt, trailing[i])
			}
			return rebuilt, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", fmt.Errorf("cannot resolve path %q", p)
		}
		trailing = append(trailing, filepath.Base(probe))
		probe = parent
	}
}

// List walks .topics/ (skipping dotfiles and dotdirs such as .git and .jj)
// and returns all discovered topics sorted by Updated descending, then Path.
func (s *Store) List() ([]TopicInfo, error) {
	if !s.Exists() {
		return nil, nil
	}
	var out []TopicInfo
	err := filepath.WalkDir(s.root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == s.root {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		// Skip notes/ subdirectories — they belong to a topic, not nested topics.
		if name == NotesDirName {
			if _, err := os.Stat(filepath.Join(filepath.Dir(p), TopicFileName)); err == nil {
				return filepath.SkipDir
			}
		}

		topicFile := filepath.Join(p, TopicFileName)
		if info, err := os.Stat(topicFile); err == nil && !info.IsDir() {
			rel, err := filepath.Rel(s.root, p)
			if err != nil {
				return err
			}
			norm := filepath.ToSlash(rel)
			ti, err := s.loadTopicInfo(norm, p)
			if err != nil {
				return err
			}
			out = append(out, *ti)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list topics: %w", err)
	}

	sort.Slice(out, func(i, j int) bool {
		if !out[i].Updated.Equal(out[j].Updated) {
			return out[i].Updated.After(out[j].Updated)
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}

// Latest returns the most recently updated topic, or (nil, nil) if .topics/
// does not exist or contains no topics.
func (s *Store) Latest() (*TopicInfo, error) {
	list, err := s.List()
	if err != nil || len(list) == 0 {
		return nil, err
	}
	latest := list[0]
	return &latest, nil
}

// ResolvePath resolves query to a canonical topic path. It checks for an
// exact normalized path match first, then falls back to an unambiguous
// case-insensitive substring match against existing topics.
func (s *Store) ResolvePath(query string) (string, error) {
	if norm, err := NormalizeTopicPath(query); err == nil {
		if _, gerr := s.Get(norm); gerr == nil {
			return norm, nil
		}
	}
	list, err := s.List()
	if err != nil {
		return "", err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return "", fmt.Errorf("%w: empty query", ErrTopicNotFound)
	}
	var matches []string
	for _, ti := range list {
		if strings.Contains(strings.ToLower(ti.Path), q) || strings.Contains(strings.ToLower(ti.Title), q) {
			matches = append(matches, ti.Path)
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("%w: %s", ErrTopicNotFound, query)
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("ambiguous topic %q matches: %s", query, strings.Join(matches, ", "))
	}
}

// Get loads summary metadata for a single topic path.
func (s *Store) Get(relPath string) (*TopicInfo, error) {
	norm, dir, err := s.resolveTopicDir(relPath)
	if err != nil {
		return nil, err
	}
	topicFile := filepath.Join(dir, TopicFileName)
	if _, err := os.Stat(topicFile); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrTopicNotFound, norm)
		}
		return nil, fmt.Errorf("stat topic %s: %w", norm, err)
	}
	return s.loadTopicInfo(norm, dir)
}

func (s *Store) loadTopicInfo(norm, dir string) (*TopicInfo, error) {
	topicPath := filepath.Join(dir, TopicFileName)
	raw, err := os.ReadFile(topicPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", topicPath, err)
	}
	tdoc := ParseDoc(string(raw))

	ti := &TopicInfo{
		Path: norm,
		Mode: ModeAuto,
	}
	if v, ok := tdoc.GetAttr("title"); ok && v != "" {
		ti.Title = v
	} else {
		ti.Title = path.Base(norm)
	}
	if v, ok := tdoc.GetAttr("status"); ok {
		ti.Status = v
	}
	if v, ok := tdoc.GetAttr("mode"); ok {
		if m, err := ValidateMode(v); err == nil {
			ti.Mode = m
		}
	}
	if v, ok := tdoc.GetAttr("branch"); ok {
		ti.Branch = v
	}
	if v, ok := tdoc.GetAttr("rev"); ok {
		ti.Rev = v
	}
	if v, ok := tdoc.GetAttr("tags"); ok {
		ti.Tags = ParseTags(v)
	}

	var topicTime time.Time
	if v, ok := tdoc.GetAttr("updated"); ok {
		ti.UpdatedRaw = v
		topicTime = parseTimestamp(v)
	}
	if topicTime.IsZero() {
		if st, err := os.Stat(topicPath); err == nil {
			topicTime = st.ModTime().UTC()
		}
	}
	ti.Updated = topicTime

	// Merge fresher state.md metadata (updated, branch, rev, session).
	statePath := filepath.Join(dir, StateFileName)
	if sraw, err := os.ReadFile(statePath); err == nil {
		sdoc := ParseDoc(string(sraw))
		if v, ok := sdoc.GetAttr("session"); ok && strings.TrimSpace(v) != "" {
			ti.Session = strings.TrimSpace(v)
		}
		if v, ok := sdoc.GetAttr("branch"); ok && v != "" {
			ti.Branch = v
		}
		if v, ok := sdoc.GetAttr("rev"); ok && v != "" {
			ti.Rev = v
		}
		var stateTime time.Time
		if v, ok := sdoc.GetAttr("updated"); ok {
			stateTime = parseTimestamp(v)
			if stateTime.After(ti.Updated) {
				ti.Updated = stateTime
				ti.UpdatedRaw = v
			}
		} else if st, err := os.Stat(statePath); err == nil {
			if st.ModTime().UTC().After(ti.Updated) {
				ti.Updated = st.ModTime().UTC()
			}
		}
	}

	return ti, nil
}

func parseTimestamp(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	layouts := []string{
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// Create scaffolds a new topic folder containing topic.md and state.md.
// If mode is empty, ModeAuto is used. If title is empty, the last path segment
// is used.
func (s *Store) Create(ctx context.Context, relPath, title, mode string) (*TopicInfo, error) {
	norm, dir, err := s.resolveTopicDir(relPath)
	if err != nil {
		return nil, err
	}
	if mode == "" {
		mode = ModeAuto
	}
	mode, err = ValidateMode(mode)
	if err != nil {
		return nil, err
	}
	topicFile := filepath.Join(dir, TopicFileName)
	if _, err := os.Stat(topicFile); err == nil {
		return nil, fmt.Errorf("%w: %s", ErrTopicExists, norm)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create topic directory %s: %w", norm, err)
	}

	if strings.TrimSpace(title) == "" {
		title = path.Base(norm)
	}
	now := s.now().UTC()
	ts := now.Format(time.RFC3339)
	dateOnly := now.Format("2006-01-02")
	prov := DetectProvenance(ctx, s.projectDir)

	tdoc := &Doc{HasFrontmatter: true}
	tdoc.SetAttr("title", strings.TrimSpace(title))
	tdoc.SetAttr("status", "active")
	tdoc.SetAttr("mode", mode)
	tdoc.SetAttr("created", dateOnly)
	tdoc.SetAttr("updated", ts)
	if prov.Branch != "" {
		tdoc.SetAttr("branch", prov.Branch)
	}
	if prov.Rev != "" {
		tdoc.SetAttr("rev", prov.Rev)
	}
	tdoc.SetAttr("tags", "[]")
	tdoc.UpdateSection("Goals", "")
	tdoc.UpdateSection("Decisions", "")
	tdoc.UpdateSection("Open Questions", "")

	if err := os.WriteFile(topicFile, []byte(tdoc.String()), 0o644); err != nil {
		return nil, fmt.Errorf("write %s: %w", topicFile, err)
	}

	sdoc := &Doc{HasFrontmatter: true}
	sdoc.SetAttr("updated", ts)
	if prov.Branch != "" {
		sdoc.SetAttr("branch", prov.Branch)
	}
	if prov.Rev != "" {
		sdoc.SetAttr("rev", prov.Rev)
	}
	sdoc.UpdateSection("Focus", "")
	sdoc.UpdateSection("Progress", "")
	sdoc.UpdateSection("Next Steps", "")

	stateFile := filepath.Join(dir, StateFileName)
	if err := os.WriteFile(stateFile, []byte(sdoc.String()), 0o644); err != nil {
		return nil, fmt.Errorf("write %s: %w", stateFile, err)
	}

	return s.loadTopicInfo(norm, dir)
}

// ReadTopicDoc reads and parses topic.md for relPath.
func (s *Store) ReadTopicDoc(relPath string) (*Doc, error) {
	norm, dir, err := s.resolveTopicDir(relPath)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, TopicFileName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrTopicNotFound, norm)
		}
		return nil, fmt.Errorf("read topic %s: %w", norm, err)
	}
	return ParseDoc(string(raw)), nil
}

// WriteTopicDoc serializes and writes topic.md for relPath.
func (s *Store) WriteTopicDoc(relPath string, doc *Doc) error {
	norm, dir, err := s.resolveTopicDir(relPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("prepare topic dir %s: %w", norm, err)
	}
	return os.WriteFile(filepath.Join(dir, TopicFileName), []byte(doc.String()), 0o644)
}

// ReadStateDoc reads and parses state.md for relPath. Returns an empty Doc
// (not an error) if state.md does not exist yet while topic.md does.
func (s *Store) ReadStateDoc(relPath string) (*Doc, error) {
	norm, dir, err := s.resolveTopicDir(relPath)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, TopicFileName)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrTopicNotFound, norm)
		}
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, StateFileName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &Doc{HasFrontmatter: true}, nil
		}
		return nil, fmt.Errorf("read state %s: %w", norm, err)
	}
	return ParseDoc(string(raw)), nil
}

// WriteStateDoc serializes and writes state.md for relPath.
func (s *Store) WriteStateDoc(relPath string, doc *Doc) error {
	norm, dir, err := s.resolveTopicDir(relPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("prepare topic dir %s: %w", norm, err)
	}
	return os.WriteFile(filepath.Join(dir, StateFileName), []byte(doc.String()), 0o644)
}

// SetMode persists mode (auto|manual) in topic.md and refreshes updated.
func (s *Store) SetMode(relPath, mode string) error {
	valid, err := ValidateMode(mode)
	if err != nil {
		return err
	}
	doc, err := s.ReadTopicDoc(relPath)
	if err != nil {
		return err
	}
	doc.SetAttr("mode", valid)
	doc.SetAttr("updated", s.now().UTC().Format(time.RFC3339))
	return s.WriteTopicDoc(relPath, doc)
}

// SetSession records an active unflushed session ID in state.md.
func (s *Store) SetSession(ctx context.Context, relPath, sessionID string) error {
	doc, err := s.ReadStateDoc(relPath)
	if err != nil {
		return err
	}
	doc.SetAttr("updated", s.now().UTC().Format(time.RFC3339))
	if prov := DetectProvenance(ctx, s.projectDir); !prov.IsEmpty() {
		if prov.Branch != "" {
			doc.SetAttr("branch", prov.Branch)
		}
		if prov.Rev != "" {
			doc.SetAttr("rev", prov.Rev)
		}
	}
	if strings.TrimSpace(sessionID) == "" {
		doc.DeleteAttr("session")
	} else {
		doc.SetAttr("session", strings.TrimSpace(sessionID))
	}
	return s.WriteStateDoc(relPath, doc)
}

// ClearSession removes the session reference from state.md and refreshes updated.
func (s *Store) ClearSession(relPath string) error {
	doc, err := s.ReadStateDoc(relPath)
	if err != nil {
		return err
	}
	doc.DeleteAttr("session")
	doc.SetAttr("updated", s.now().UTC().Format(time.RFC3339))
	return s.WriteStateDoc(relPath, doc)
}

// normalizeNoteName ensures a note filename is a single clean .md filename with
// no path separators or dot-prefixes.
func normalizeNoteName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" {
		return "", fmt.Errorf("%w: empty name", ErrInvalidNoteName)
	}
	if strings.ContainsAny(n, "/\\") || strings.HasPrefix(n, ".") || n == ".." {
		return "", fmt.Errorf("%w: %q", ErrInvalidNoteName, name)
	}
	if !strings.HasSuffix(strings.ToLower(n), ".md") {
		n += ".md"
	}
	return n, nil
}

// ListNotes returns compact manifest metadata for all *.md files under
// <topic>/notes/, sorted by filename.
func (s *Store) ListNotes(relPath string) ([]NoteInfo, error) {
	_, dir, err := s.resolveTopicDir(relPath)
	if err != nil {
		return nil, err
	}
	notesDir := filepath.Join(dir, NotesDirName)
	entries, err := os.ReadDir(notesDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read notes dir: %w", err)
	}
	var notes []NoteInfo
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(notesDir, e.Name()))
		if err != nil {
			continue
		}
		doc := ParseDoc(string(raw))
		ni := NoteInfo{Name: e.Name()}
		if v, ok := doc.GetAttr("title"); ok && v != "" {
			ni.Title = v
		} else {
			ni.Title = strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		}
		if v, ok := doc.GetAttr("summary"); ok && v != "" {
			ni.Summary = v
		} else if first := firstNonEmptyLine(doc.Preamble); first != "" {
			ni.Summary = first
		} else {
			ni.Summary = ni.Title
		}
		if v, ok := doc.GetAttr("updated"); ok {
			ni.Updated = v
		}
		notes = append(notes, ni)
	}
	sort.Slice(notes, func(i, j int) bool { return notes[i].Name < notes[j].Name })
	return notes, nil
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// ReadNote reads a note file from <topic>/notes/<noteName>.
func (s *Store) ReadNote(relPath, noteName string) (string, error) {
	_, dir, err := s.resolveTopicDir(relPath)
	if err != nil {
		return "", err
	}
	name, err := normalizeNoteName(noteName)
	if err != nil {
		return "", err
	}
	target := filepath.Join(dir, NotesDirName, name)
	if err := s.ensureConfined(target); err != nil {
		return "", err
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		return "", fmt.Errorf("read note %s: %w", name, err)
	}
	return string(raw), nil
}

// WriteNote creates or updates <topic>/notes/<noteName> with YAML frontmatter.
func (s *Store) WriteNote(ctx context.Context, relPath, noteName, title, summary, body string) (string, error) {
	_, dir, err := s.resolveTopicDir(relPath)
	if err != nil {
		return "", err
	}
	name, err := normalizeNoteName(noteName)
	if err != nil {
		return "", err
	}
	notesDir := filepath.Join(dir, NotesDirName)
	target := filepath.Join(notesDir, name)
	if err := s.ensureConfined(target); err != nil {
		return "", err
	}
	if err := os.MkdirAll(notesDir, 0o755); err != nil {
		return "", fmt.Errorf("create notes dir: %w", err)
	}

	doc := &Doc{HasFrontmatter: true}
	if strings.TrimSpace(title) == "" {
		title = strings.TrimSuffix(name, filepath.Ext(name))
	}
	doc.SetAttr("title", strings.TrimSpace(title))
	doc.SetAttr("updated", s.now().UTC().Format(time.RFC3339))
	if prov := DetectProvenance(ctx, s.projectDir); !prov.IsEmpty() {
		if prov.Branch != "" {
			doc.SetAttr("branch", prov.Branch)
		}
		if prov.Rev != "" {
			doc.SetAttr("rev", prov.Rev)
		}
	}
	if strings.TrimSpace(summary) != "" {
		doc.SetAttr("summary", strings.TrimSpace(summary))
	}

	parsedBody := ParseDoc(body)
	doc.Preamble = parsedBody.Preamble
	doc.Sections = parsedBody.Sections

	if err := os.WriteFile(target, []byte(doc.String()), 0o644); err != nil {
		return "", fmt.Errorf("write note %s: %w", name, err)
	}
	return name, nil
}

// SessionAlias derives a deterministic, portable session alias (compatible
// with core.NormalizeSessionAlias, 1..64 ASCII [a-z0-9_-]) for a topic's
// relative path, e.g. "sessions/memory" -> "topic-sessions-memory".
func SessionAlias(relPath string) string {
	const prefix = "topic-"
	const maxLen = 64
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(relPath)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_':
			b.WriteRune(r)
			prevDash = false
		default:
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "default"
	}
	alias := prefix + slug
	if len(alias) > maxLen {
		alias = strings.TrimRight(alias[:maxLen], "-")
	}
	return alias
}
