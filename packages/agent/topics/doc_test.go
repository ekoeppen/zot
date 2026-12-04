package topics

import (
	"strings"
	"testing"
)

func TestParseDocRoundTripAndCodeFences(t *testing.T) {
	input := `---
title: Example Topic
status: exploring
custom_key: preserve-me
tags: [alpha, beta]
---

Lead preamble paragraph.

## Goals

- First goal
- Second goal

## Code Example

` + "```markdown" + `
## Not A Real Heading
Some fenced content.
` + "```" + `

~~~
## Also Not A Real Heading
~~~

## Open Questions

Still open.
`
	doc := ParseDoc(input)
	if !doc.HasFrontmatter {
		t.Fatalf("expected frontmatter")
	}
	if v, ok := doc.GetAttr("custom_key"); !ok || v != "preserve-me" {
		t.Fatalf("expected custom_key preserved, got %q (%v)", v, ok)
	}
	if doc.Preamble != "Lead preamble paragraph." {
		t.Fatalf("unexpected preamble: %q", doc.Preamble)
	}
	if len(doc.Sections) != 3 {
		t.Fatalf("expected 3 sections (fenced ## ignored), got %d: %+v", len(doc.Sections), doc.Sections)
	}
	if doc.Sections[1].Heading != "Code Example" || !strings.Contains(doc.Sections[1].Body, "## Not A Real Heading") {
		t.Fatalf("code fence content lost: %q", doc.Sections[1].Body)
	}

	got := doc.String()
	if got != input {
		t.Fatalf("round-trip mismatch:\ngot:\n%s\nwant:\n%s", got, input)
	}
}

func TestDocMutationsPreserveOrderAndUntouchedSections(t *testing.T) {
	input := `---
title: Original
mode: auto
custom: keep
---

Summary text.

## Goals

Keep these goals untouched.

## Decisions

First decision.
`
	doc := ParseDoc(input)
	doc.SetAttr("mode", "manual")
	doc.SetAttr("updated", "2026-12-03T19:00:00Z")
	doc.AppendSection("Decisions", "Second decision.")
	doc.UpdateSection("Open Questions", "- New question")

	out := doc.String()
	if !strings.Contains(out, "custom: keep\n") {
		t.Fatalf("unknown attr lost:\n%s", out)
	}
	if !strings.Contains(out, "mode: manual\n") {
		t.Fatalf("mode not updated:\n%s", out)
	}
	if !strings.Contains(out, "Keep these goals untouched.") {
		t.Fatalf("untouched section altered:\n%s", out)
	}
	if !strings.Contains(out, "First decision.\n\nSecond decision.") {
		t.Fatalf("append failed:\n%s", out)
	}
	if !strings.Contains(out, "## Open Questions\n\n- New question\n") {
		t.Fatalf("new section not appended:\n%s", out)
	}

	if !doc.DeleteAttr("custom") {
		t.Fatalf("expected DeleteAttr true")
	}
	if _, ok := doc.GetAttr("custom"); ok {
		t.Fatalf("expected custom attr deleted")
	}
}

func TestParseAndFormatTags(t *testing.T) {
	tags := ParseTags("[sessions, 'memory', \"ux\"]")
	if len(tags) != 3 || tags[0] != "sessions" || tags[1] != "memory" || tags[2] != "ux" {
		t.Fatalf("unexpected tags: %+v", tags)
	}
	if got := FormatTags(tags); got != "[sessions, memory, ux]" {
		t.Fatalf("unexpected formatted tags: %q", got)
	}
}
