package topics

import (
	"strings"
)

// Attr is an ordered YAML frontmatter key-value pair.
type Attr struct {
	Key   string
	Value string
}

// Section is a top-level Markdown ## section.
type Section struct {
	Heading string
	Body    string
}

// Doc is a structural representation of a Markdown document with optional
// YAML frontmatter, a preamble (content before the first ## heading), and
// ordered ## sections. Unmodified frontmatter keys and section bodies round-trip
// cleanly without rewriting unrelated prose.
type Doc struct {
	HasFrontmatter bool
	Attrs          []Attr
	Preamble       string
	Sections       []Section
}

// ParseDoc parses a Markdown document with optional YAML frontmatter into a Doc.
func ParseDoc(raw string) *Doc {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	doc := &Doc{}

	body := raw
	if strings.HasPrefix(raw, "---\n") || raw == "---" {
		rest := strings.TrimPrefix(raw, "---\n")
		if idx := findFrontmatterEnd(rest); idx >= 0 {
			doc.HasFrontmatter = true
			fmBlock := rest[:idx]
			doc.Attrs = parseFrontmatterAttrs(fmBlock)
			after := rest[idx:]
			// Skip closing "---" and optional trailing newline.
			after = strings.TrimPrefix(after, "---")
			after = strings.TrimPrefix(after, "\n")
			body = after
		}
	}

	doc.Preamble, doc.Sections = parseSections(body)
	return doc
}

func findFrontmatterEnd(s string) int {
	lines := strings.Split(s, "\n")
	offset := 0
	for i, line := range lines {
		if strings.TrimSpace(line) == "---" {
			return offset
		}
		offset += len(line)
		if i < len(lines)-1 {
			offset++ // '\n'
		}
	}
	return -1
}

func parseFrontmatterAttrs(block string) []Attr {
	var attrs []Attr
	for _, line := range strings.Split(block, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:colon])
		val := strings.TrimSpace(line[colon+1:])
		if key == "" {
			continue
		}
		attrs = append(attrs, Attr{Key: key, Value: val})
	}
	return attrs
}

func parseSections(body string) (string, []Section) {
	lines := strings.Split(body, "\n")
	var preambleLines []string
	var sections []Section

	inSection := false
	var curHeading string
	var curLines []string

	var fenceChar byte
	var fenceLen int

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if fenceLen > 0 {
			if isClosingFence(trimmed, fenceChar, fenceLen) {
				fenceChar = 0
				fenceLen = 0
			}
		} else if fc, fl := openingFence(trimmed); fl >= 3 {
			fenceChar = fc
			fenceLen = fl
		} else if strings.HasPrefix(line, "## ") {
			if inSection {
				sections = append(sections, Section{
					Heading: curHeading,
					Body:    trimSectionBody(strings.Join(curLines, "\n")),
				})
			}
			inSection = true
			curHeading = strings.TrimSpace(strings.TrimPrefix(line, "## "))
			curLines = nil
			continue
		}

		if inSection {
			curLines = append(curLines, line)
		} else {
			preambleLines = append(preambleLines, line)
		}
	}

	if inSection {
		sections = append(sections, Section{
			Heading: curHeading,
			Body:    trimSectionBody(strings.Join(curLines, "\n")),
		})
	}

	preamble := trimSectionBody(strings.Join(preambleLines, "\n"))
	return preamble, sections
}

func openingFence(trimmed string) (byte, int) {
	if len(trimmed) < 3 {
		return 0, 0
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0
	}
	// Backtick info strings cannot contain backticks in CommonMark.
	if ch == '`' && strings.ContainsRune(trimmed[n:], '`') {
		return 0, 0
	}
	return ch, n
}

func isClosingFence(trimmed string, ch byte, minLen int) bool {
	if len(trimmed) < minLen {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != ch {
			return false
		}
	}
	return true
}

func trimSectionBody(s string) string {
	return strings.Trim(s, "\n")
}

// String serializes the Doc back to Markdown with YAML frontmatter.
func (d *Doc) String() string {
	var b strings.Builder

	if d.HasFrontmatter || len(d.Attrs) > 0 {
		b.WriteString("---\n")
		for _, a := range d.Attrs {
			b.WriteString(a.Key)
			b.WriteString(": ")
			b.WriteString(a.Value)
			b.WriteByte('\n')
		}
		b.WriteString("---\n")
	}

	hasContent := false
	if preamble := strings.Trim(d.Preamble, "\n"); preamble != "" {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(preamble)
		b.WriteByte('\n')
		hasContent = true
	}

	for _, sec := range d.Sections {
		if b.Len() > 0 || hasContent {
			b.WriteByte('\n')
		}
		b.WriteString("## ")
		b.WriteString(sec.Heading)
		b.WriteByte('\n')
		if body := strings.Trim(sec.Body, "\n"); body != "" {
			b.WriteByte('\n')
			b.WriteString(body)
			b.WriteByte('\n')
		}
		hasContent = true
	}

	return b.String()
}

// GetAttr returns the value of a frontmatter attribute by key (case-insensitive).
func (d *Doc) GetAttr(key string) (string, bool) {
	for _, a := range d.Attrs {
		if strings.EqualFold(a.Key, key) {
			return a.Value, true
		}
	}
	return "", false
}

// SetAttr updates an existing frontmatter attribute in place or appends a new one.
func (d *Doc) SetAttr(key, value string) {
	d.HasFrontmatter = true
	for i := range d.Attrs {
		if strings.EqualFold(d.Attrs[i].Key, key) {
			d.Attrs[i].Value = value
			return
		}
	}
	d.Attrs = append(d.Attrs, Attr{Key: key, Value: value})
}

// DeleteAttr removes a frontmatter attribute by key (case-insensitive).
func (d *Doc) DeleteAttr(key string) bool {
	for i := range d.Attrs {
		if strings.EqualFold(d.Attrs[i].Key, key) {
			d.Attrs = append(d.Attrs[:i], d.Attrs[i+1:]...)
			return true
		}
	}
	return false
}

// GetSection returns the body of a ## section by heading (case-insensitive).
func (d *Doc) GetSection(heading string) (string, bool) {
	for _, s := range d.Sections {
		if strings.EqualFold(strings.TrimSpace(s.Heading), strings.TrimSpace(heading)) {
			return s.Body, true
		}
	}
	return "", false
}

// UpdateSection replaces the body of an existing ## section, or appends a new
// section if none matches.
func (d *Doc) UpdateSection(heading, body string) {
	heading = strings.TrimSpace(heading)
	body = trimSectionBody(body)
	for i := range d.Sections {
		if strings.EqualFold(strings.TrimSpace(d.Sections[i].Heading), heading) {
			d.Sections[i].Body = body
			return
		}
	}
	d.Sections = append(d.Sections, Section{Heading: heading, Body: body})
}

// AppendSection appends content to an existing ## section (separated by a blank
// line), or creates the section if none matches.
func (d *Doc) AppendSection(heading, content string) {
	heading = strings.TrimSpace(heading)
	content = trimSectionBody(content)
	if content == "" {
		return
	}
	for i := range d.Sections {
		if strings.EqualFold(strings.TrimSpace(d.Sections[i].Heading), heading) {
			existing := trimSectionBody(d.Sections[i].Body)
			if existing == "" {
				d.Sections[i].Body = content
			} else {
				d.Sections[i].Body = existing + "\n\n" + content
			}
			return
		}
	}
	d.Sections = append(d.Sections, Section{Heading: heading, Body: content})
}

// ParseTags parses an inline YAML list such as "[sessions, memory, ux]" or a
// comma-separated string into trimmed, non-empty tag names.
func ParseTags(raw string) []string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		t = strings.Trim(t, `"'`)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// FormatTags formats a slice of tags as an inline YAML list.
func FormatTags(tags []string) string {
	return "[" + strings.Join(tags, ", ") + "]"
}
