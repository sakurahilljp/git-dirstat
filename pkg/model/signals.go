package model

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SignalSeverity classifies the urgency of a detected added-line keyword signal.
type SignalSeverity int

const (
	// SignalNone indicates no signal was detected.
	SignalNone SignalSeverity = iota
	// SignalWarn indicates a follow-up note such as TODO.
	SignalWarn
	// SignalHigh indicates a high-attention keyword such as FIXME, HACK, XXX, BUG, TEMP, or panic(.
	SignalHigh
)

// SignalKind identifies the specific keyword matched in an added diff line.
type SignalKind string

const (
	SignalFIXME SignalKind = "FIXME"
	SignalHACK  SignalKind = "HACK"
	SignalXXX   SignalKind = "XXX"
	SignalBUG   SignalKind = "BUG"
	SignalTEMP  SignalKind = "TEMP"
	SignalPanic SignalKind = "panic("
	SignalTODO  SignalKind = "TODO"
)

type signalRule struct {
	token              string
	kind               SignalKind
	severity           SignalSeverity
	requireTrailingEnd bool
}

// Ordered so display summaries always list high-severity kinds before warn kinds.
var defaultSignalRules = []signalRule{
	{token: "FIXME", kind: SignalFIXME, severity: SignalHigh, requireTrailingEnd: true},
	{token: "HACK", kind: SignalHACK, severity: SignalHigh, requireTrailingEnd: true},
	{token: "XXX", kind: SignalXXX, severity: SignalHigh, requireTrailingEnd: true},
	{token: "BUG", kind: SignalBUG, severity: SignalHigh, requireTrailingEnd: true},
	{token: "TEMP", kind: SignalTEMP, severity: SignalHigh, requireTrailingEnd: true},
	{token: "panic(", kind: SignalPanic, severity: SignalHigh, requireTrailingEnd: false},
	{token: "TODO", kind: SignalTODO, severity: SignalWarn, requireTrailingEnd: true},
}

// IsSignalWordRune reports whether r is considered a word character for signal
// keyword boundary checks.
func IsSignalWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// SignalSpan represents a matched signal keyword range in rune indices within a line.
type SignalSpan struct {
	Start    int
	End      int
	Kind     SignalKind
	Severity SignalSeverity
}

// SignalCounts holds aggregated counts of detected added-line signal keywords.
type SignalCounts struct {
	High  int `json:"high"`
	Warn  int `json:"warn"`
	Total int `json:"total"`
	FIXME int `json:"fixme,omitempty"`
	HACK  int `json:"hack,omitempty"`
	XXX   int `json:"xxx,omitempty"`
	BUG   int `json:"bug,omitempty"`
	TEMP  int `json:"temp,omitempty"`
	Panic int `json:"panic,omitempty"`
	TODO  int `json:"todo,omitempty"`
}

// Add merges other into c.
func (c *SignalCounts) Add(other SignalCounts) {
	c.High += other.High
	c.Warn += other.Warn
	c.Total += other.Total
	c.FIXME += other.FIXME
	c.HACK += other.HACK
	c.XXX += other.XXX
	c.BUG += other.BUG
	c.TEMP += other.TEMP
	c.Panic += other.Panic
	c.TODO += other.TODO
}

// AddMatch increments counters for a single keyword match.
func (c *SignalCounts) AddMatch(kind SignalKind, sev SignalSeverity) {
	if sev == SignalNone {
		return
	}
	c.Total++
	if sev == SignalHigh {
		c.High++
	} else {
		c.Warn++
	}
	switch kind {
	case SignalFIXME:
		c.FIXME++
	case SignalHACK:
		c.HACK++
	case SignalXXX:
		c.XXX++
	case SignalBUG:
		c.BUG++
	case SignalTEMP:
		c.TEMP++
	case SignalPanic:
		c.Panic++
	case SignalTODO:
		c.TODO++
	}
}

// MaxSeverity returns the highest severity present in c.
func (c SignalCounts) MaxSeverity() SignalSeverity {
	if c.High > 0 {
		return SignalHigh
	}
	if c.Warn > 0 {
		return SignalWarn
	}
	return SignalNone
}

// FormatSummary returns a compact human-readable breakdown (e.g. "FIXME:1 TODO:2").
func (c SignalCounts) FormatSummary() string {
	if c.Total == 0 {
		return ""
	}
	var parts []string
	if c.FIXME > 0 {
		parts = append(parts, fmt.Sprintf("FIXME:%d", c.FIXME))
	}
	if c.HACK > 0 {
		parts = append(parts, fmt.Sprintf("HACK:%d", c.HACK))
	}
	if c.XXX > 0 {
		parts = append(parts, fmt.Sprintf("XXX:%d", c.XXX))
	}
	if c.BUG > 0 {
		parts = append(parts, fmt.Sprintf("BUG:%d", c.BUG))
	}
	if c.TEMP > 0 {
		parts = append(parts, fmt.Sprintf("TEMP:%d", c.TEMP))
	}
	if c.Panic > 0 {
		parts = append(parts, fmt.Sprintf("panic:%d", c.Panic))
	}
	if c.TODO > 0 {
		parts = append(parts, fmt.Sprintf("TODO:%d", c.TODO))
	}
	return strings.Join(parts, " ")
}

// SignalReport holds added-line signal counts for files and ancestor directories in a diff.
type SignalReport struct {
	// Files maps normalized slash-separated repository-relative file paths to SignalCounts.
	Files map[string]SignalCounts
	// Dirs maps normalized directory paths ("" for root, "pkg/tui" without trailing slash) to SignalCounts.
	Dirs map[string]SignalCounts
}

func hasSignalLeadByte(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case 'F', 'H', 'X', 'B', 'T', 'p':
			return true
		}
	}
	return false
}

func forEachSignalMatch(s string, fn func(startByte, endByte int, rule signalRule)) {
	if len(s) < 3 || !hasSignalLeadByte(s) {
		return
	}
	for i := 0; i < len(s); {
		lead := s[i]
		if lead != 'F' && lead != 'H' && lead != 'X' && lead != 'B' && lead != 'T' && lead != 'p' {
			i++
			continue
		}
		matched := false
		for _, rule := range defaultSignalRules {
			tok := rule.token
			if tok[0] != lead || i+len(tok) > len(s) || s[i:i+len(tok)] != tok {
				continue
			}
			// Check leading word boundary.
			if i > 0 {
				prev, _ := utf8.DecodeLastRuneInString(s[:i])
				if IsSignalWordRune(prev) {
					continue
				}
			}
			end := i + len(tok)
			// Check trailing word boundary when required (not for "panic(").
			if rule.requireTrailingEnd && end < len(s) {
				next, _ := utf8.DecodeRuneInString(s[end:])
				if IsSignalWordRune(next) {
					continue
				}
			}
			fn(i, end, rule)
			i = end
			matched = true
			break
		}
		if !matched {
			i++
		}
	}
}

// ScanLineSignals counts all added-line signal keywords found in text (without the leading '+').
func ScanLineSignals(text string, counts *SignalCounts) {
	if counts == nil {
		return
	}
	forEachSignalMatch(text, func(_, _ int, rule signalRule) {
		counts.AddMatch(rule.kind, rule.severity)
	})
}

// FindLineSignalSpans returns rune-offset spans for all signal keywords in text.
// If addedPrefix is true, text is assumed to start with '+' and that leading byte is skipped.
func FindLineSignalSpans(text string, addedPrefix bool) []SignalSpan {
	offset := 0
	target := text
	if addedPrefix {
		if !strings.HasPrefix(text, "+") {
			return nil
		}
		offset = 1
		target = text[1:]
	}
	if len(target) < 3 || !hasSignalLeadByte(target) {
		return nil
	}
	var spans []SignalSpan
	bytePos := 0
	runePos := offset
	forEachSignalMatch(target, func(startByte, endByte int, rule signalRule) {
		runePos += utf8.RuneCountInString(target[bytePos:startByte])
		startRune := runePos
		runeLen := len(rule.token) // all default tokens are pure ASCII
		runePos += runeLen
		bytePos = endByte
		spans = append(spans, SignalSpan{
			Start:    startRune,
			End:      startRune + runeLen,
			Kind:     rule.kind,
			Severity: rule.severity,
		})
	})
	return spans
}
