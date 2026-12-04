package modes

import (
	"fmt"
	"strings"

	"github.com/patriceckhart/zot/packages/agent/topics"
	"github.com/patriceckhart/zot/packages/tui"
)

type topicDialogAction struct {
	Select     bool
	Path       string
	ToggleMode bool
	Off        bool
	Close      bool
}

// topicDialog is an inline picker for .topics/ folders opened by /topic.
type topicDialog struct {
	active   bool
	all      []topics.TopicInfo
	filtered []topics.TopicInfo
	current  string
	query    string
	cursor   int
	viewTop  int
	MaxRows  int
}

func (d *topicDialog) Active() bool { return d.active }

func (d *topicDialog) Open(list []topics.TopicInfo, currentPath string) {
	d.active = true
	d.all = list
	d.current = currentPath
	d.query = ""
	d.cursor = 0
	d.viewTop = 0
	d.applyFilter()
	for idx, ti := range d.filtered {
		if ti.Path == currentPath {
			d.cursor = idx
			break
		}
	}
}

func (d *topicDialog) Close() {
	d.active = false
	d.all = nil
	d.filtered = nil
	d.query = ""
	d.cursor = 0
	d.viewTop = 0
}

func (d *topicDialog) applyFilter() {
	q := strings.ToLower(strings.TrimSpace(d.query))
	if q == "" {
		d.filtered = append([]topics.TopicInfo(nil), d.all...)
	} else {
		d.filtered = d.filtered[:0]
		for _, ti := range d.all {
			if strings.Contains(strings.ToLower(ti.Path), q) ||
				strings.Contains(strings.ToLower(ti.Title), q) ||
				strings.Contains(strings.ToLower(ti.Status), q) {
				d.filtered = append(d.filtered, ti)
			}
		}
	}
	if d.cursor >= len(d.filtered) {
		d.cursor = len(d.filtered) - 1
	}
	if d.cursor < 0 {
		d.cursor = 0
	}
	d.viewTop = 0
}

func (d *topicDialog) HandleKey(k tui.Key) topicDialogAction {
	if !d.active {
		return topicDialogAction{}
	}
	switch k.Kind {
	case tui.KeyEsc, tui.KeyCtrlC:
		d.Close()
		return topicDialogAction{Close: true}
	case tui.KeyUp:
		if d.cursor > 0 {
			d.cursor--
		}
	case tui.KeyDown:
		if d.cursor+1 < len(d.filtered) {
			d.cursor++
		}
	case tui.KeyPageUp:
		step := d.MaxRows
		if step < 1 {
			step = 5
		}
		d.cursor -= step
		if d.cursor < 0 {
			d.cursor = 0
		}
	case tui.KeyPageDown:
		step := d.MaxRows
		if step < 1 {
			step = 5
		}
		d.cursor += step
		if d.cursor >= len(d.filtered) {
			d.cursor = len(d.filtered) - 1
		}
		if d.cursor < 0 {
			d.cursor = 0
		}
	case tui.KeyEnter:
		if len(d.filtered) == 0 {
			d.Close()
			return topicDialogAction{Close: true}
		}
		picked := d.filtered[d.cursor].Path
		d.Close()
		return topicDialogAction{Select: true, Path: picked}
	case tui.KeyBackspace:
		if len(d.query) > 0 {
			runes := []rune(d.query)
			d.query = string(runes[:len(runes)-1])
			d.applyFilter()
		}
	case tui.KeyRune:
		if k.Alt {
			return topicDialogAction{}
		}
		d.query += string(k.Rune)
		d.applyFilter()
	}
	return topicDialogAction{}
}

func (d *topicDialog) Render(th tui.Theme, width int) []string {
	if !d.active {
		return nil
	}
	lines := []string{
		frameHeader(th, "topics", width),
	}
	filterLine := th.FG256(th.Muted, "filter: ")
	if d.query == "" {
		filterLine += th.FG256(th.Muted, "(type to filter, ↑/↓ navigate, enter open, esc cancel)")
	} else {
		filterLine += th.FG256(th.FG, d.query)
	}
	lines = append(lines, filterLine)

	if len(d.filtered) == 0 {
		if len(d.all) == 0 {
			lines = append(lines, th.FG256(th.Muted, "  no topics found under .topics/ — use /topic new <path>"))
		} else {
			lines = append(lines, th.FG256(th.Muted, "  no matching topics"))
		}
		lines = append(lines, frameRule(th, width))
		return lines
	}

	total := len(d.filtered)
	window := d.MaxRows
	if window <= 0 || window >= total {
		window = total
	}
	d.viewTop = clampViewTop(d.viewTop, d.cursor, window, total)
	viewBot := d.viewTop + window
	if viewBot > total {
		viewBot = total
	}

	if d.viewTop > 0 {
		lines = append(lines, th.FG256(th.Muted, fmt.Sprintf("  ↑ %d more above", d.viewTop)))
	}
	for idx := d.viewTop; idx < viewBot; idx++ {
		ti := d.filtered[idx]
		plain := "  " + formatTopicRowPlain(ti, ti.Path == d.current, width-2)
		if idx == d.cursor {
			lines = append(lines, th.PadHighlight(plain, width))
		} else {
			lines = append(lines, th.FG256(th.Muted, plain))
		}
	}
	if viewBot < total {
		lines = append(lines, th.FG256(th.Muted, fmt.Sprintf("  ↓ %d more below", total-viewBot)))
	}
	lines = append(lines, frameRule(th, width))
	return lines
}

func formatTopicRowPlain(ti topics.TopicInfo, isCurrent bool, maxWidth int) string {
	marker := " "
	if isCurrent {
		marker = "*"
	}
	when := ""
	if !ti.Updated.IsZero() {
		when = formatRelative(ti.Updated)
	}
	badge := "[" + ti.Mode + "]"
	if ti.Status != "" {
		badge = "[" + ti.Mode + "·" + ti.Status + "]"
	}
	left := fmt.Sprintf("%s %s %s", marker, ti.Path, badge)
	if ti.Title != "" && !strings.EqualFold(ti.Title, ti.Path) {
		left += " — " + ti.Title
	}
	if when != "" && maxWidth > len(when)+4 {
		avail := maxWidth - len(when) - 2
		if len(left) > avail && avail > 3 {
			left = left[:avail-3] + "..."
		}
		pad := maxWidth - len(left) - len(when)
		if pad < 1 {
			pad = 1
		}
		return left + strings.Repeat(" ", pad) + when
	}
	if maxWidth > 3 && len(left) > maxWidth {
		return left[:maxWidth-3] + "..."
	}
	return left
}
