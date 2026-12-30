package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestTruncateToWidthWithFlag(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		maxWidth  int
		want      string
		wantTrunc bool
	}{
		// Non-positive maxWidth never truncates.
		{name: "maxWidth 0 ascii", input: "hello", maxWidth: 0, want: "hello", wantTrunc: false},
		{name: "maxWidth 0 cjk", input: "日本語", maxWidth: 0, want: "日本語", wantTrunc: false},
		{name: "maxWidth -1", input: "hello", maxWidth: -1, want: "hello", wantTrunc: false},
		{name: "maxWidth -10 empty", input: "", maxWidth: -10, want: "", wantTrunc: false},

		// Empty string never truncates regardless of width.
		{name: "empty width 1", input: "", maxWidth: 1, want: "", wantTrunc: false},
		{name: "empty width 5", input: "", maxWidth: 5, want: "", wantTrunc: false},

		// maxWidth == 1 boundaries.
		{name: "width 1 single ascii fits", input: "a", maxWidth: 1, want: "a", wantTrunc: false},
		{name: "width 1 multi ascii truncates", input: "ab", maxWidth: 1, want: "…", wantTrunc: true},
		{name: "width 1 single wide rune truncates", input: "あ", maxWidth: 1, want: "…", wantTrunc: true},
		{name: "width 1 multi wide runes truncates", input: "あい", maxWidth: 1, want: "…", wantTrunc: true},
		{name: "width 1 single ellipsis fits", input: "…", maxWidth: 1, want: "…", wantTrunc: false},
		{name: "width 1 double ellipsis truncates", input: "……", maxWidth: 1, want: "…", wantTrunc: true},

		// Exact fits for ASCII and CJK.
		{name: "exact fit ascii", input: "hello", maxWidth: 5, want: "hello", wantTrunc: false},
		{name: "exact fit cjk", input: "日本語", maxWidth: 6, want: "日本語", wantTrunc: false},
		{name: "exact fit mixed", input: "a日b", maxWidth: 4, want: "a日b", wantTrunc: false},

		// Overflows for ASCII and wide/CJK runes.
		{name: "overflow ascii", input: "hello!", maxWidth: 5, want: "hell…", wantTrunc: true},
		{name: "overflow cjk odd width", input: "日本語", maxWidth: 5, want: "日本…", wantTrunc: true},
		{name: "overflow cjk even width", input: "あいう", maxWidth: 4, want: "あ…", wantTrunc: true},
		{name: "overflow mixed drops wide rune that would exceed target", input: "ab日c", maxWidth: 4, want: "ab…", wantTrunc: true},

		// Input already ending with ellipsis.
		{name: "trailing ellipsis exact fit", input: "abc…", maxWidth: 4, want: "abc…", wantTrunc: false},
		{name: "trailing ellipsis fits with slack", input: "abc…", maxWidth: 6, want: "abc…", wantTrunc: false},
		{name: "trailing ellipsis overflows", input: "abcd…", maxWidth: 4, want: "abc…", wantTrunc: true},
		{name: "trailing ellipsis tight overflow", input: "ab…", maxWidth: 2, want: "a…", wantTrunc: true},
		{name: "cjk with trailing ellipsis exact fit", input: "日…", maxWidth: 3, want: "日…", wantTrunc: false},
		{name: "cjk with trailing ellipsis overflows", input: "日本…", maxWidth: 4, want: "日…", wantTrunc: true},

		// Leading wide rune with maxWidth == 2 (and nearby boundary).
		{name: "leading wide rune exact fit width 2", input: "あ", maxWidth: 2, want: "あ", wantTrunc: false},
		{name: "leading wide rune plus ascii width 2", input: "あa", maxWidth: 2, want: "…", wantTrunc: true},
		{name: "leading wide rune plus wide rune width 2", input: "あい", maxWidth: 2, want: "…", wantTrunc: true},
		{name: "leading wide rune plus ascii width 3", input: "あab", maxWidth: 3, want: "あ…", wantTrunc: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, gotTrunc := truncateToWidthWithFlag(tc.input, tc.maxWidth)
			if got != tc.want || gotTrunc != tc.wantTrunc {
				t.Fatalf("truncateToWidthWithFlag(%q, %d) = (%q, %v), want (%q, %v)",
					tc.input, tc.maxWidth, got, gotTrunc, tc.want, tc.wantTrunc)
			}
			if tc.maxWidth > 0 && lipgloss.Width(got) > tc.maxWidth {
				t.Errorf("width(%q) = %d > maxWidth %d", got, lipgloss.Width(got), tc.maxWidth)
			}
			if tc.wantTrunc && !strings.HasSuffix(got, "…") {
				t.Errorf("truncated output %q missing trailing ellipsis", got)
			}
			if delegated := truncateToWidth(tc.input, tc.maxWidth); delegated != got {
				t.Errorf("truncateToWidth(%q, %d) = %q, want %q", tc.input, tc.maxWidth, delegated, got)
			}
		})
	}
}
