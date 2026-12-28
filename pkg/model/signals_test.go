package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSignalCounts_AddAddMatchMaxSeverityFormatSummary(t *testing.T) {
	var zero SignalCounts
	if got := zero.MaxSeverity(); got != SignalNone {
		t.Errorf("zero.MaxSeverity() = %v, want %v", got, SignalNone)
	}
	if got := zero.FormatSummary(); got != "" {
		t.Errorf("zero.FormatSummary() = %q, want empty string", got)
	}

	// SignalNone must be ignored completely.
	zero.AddMatch(SignalTODO, SignalNone)
	if zero != (SignalCounts{}) {
		t.Errorf("AddMatch with SignalNone mutated counts: %+v", zero)
	}

	// Warn-only counts.
	var warnOnly SignalCounts
	warnOnly.AddMatch(SignalTODO, SignalWarn)
	warnOnly.AddMatch(SignalTODO, SignalWarn)
	if warnOnly.Warn != 2 || warnOnly.High != 0 || warnOnly.Total != 2 || warnOnly.TODO != 2 {
		t.Fatalf("unexpected warnOnly counts: %+v", warnOnly)
	}
	if got := warnOnly.MaxSeverity(); got != SignalWarn {
		t.Errorf("warnOnly.MaxSeverity() = %v, want %v", got, SignalWarn)
	}
	if got := warnOnly.FormatSummary(); got != "TODO:2" {
		t.Errorf("warnOnly.FormatSummary() = %q, want %q", got, "TODO:2")
	}

	// Verify JSON omitempty omits zero-valued keyword fields while keeping high/warn/total.
	raw, err := json.Marshal(warnOnly)
	if err != nil {
		t.Fatalf("json.Marshal(warnOnly) failed: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	for _, wantKey := range []string{"high", "warn", "total", "todo"} {
		if _, ok := decoded[wantKey]; !ok {
			t.Errorf("JSON missing key %q: %s", wantKey, raw)
		}
	}
	for _, omitKey := range []string{"fixme", "hack", "xxx", "bug", "temp", "panic"} {
		if _, ok := decoded[omitKey]; ok {
			t.Errorf("JSON should omit zero key %q: %s", omitKey, raw)
		}
	}

	// High-only single keyword.
	var panicOnly SignalCounts
	panicOnly.AddMatch(SignalPanic, SignalHigh)
	if got := panicOnly.MaxSeverity(); got != SignalHigh {
		t.Errorf("panicOnly.MaxSeverity() = %v, want %v", got, SignalHigh)
	}
	if got := panicOnly.FormatSummary(); got != "panic:1" {
		t.Errorf("panicOnly.FormatSummary() = %q, want %q", got, "panic:1")
	}

	// Merge all 7 kinds via Add and verify exact ordering (High before Warn).
	var a, b SignalCounts
	a.AddMatch(SignalFIXME, SignalHigh)
	a.AddMatch(SignalFIXME, SignalHigh)
	a.AddMatch(SignalHACK, SignalHigh)
	a.AddMatch(SignalXXX, SignalHigh)
	a.AddMatch(SignalTODO, SignalWarn)

	b.AddMatch(SignalBUG, SignalHigh)
	b.AddMatch(SignalTEMP, SignalHigh)
	b.AddMatch(SignalPanic, SignalHigh)
	b.AddMatch(SignalPanic, SignalHigh)
	b.AddMatch(SignalPanic, SignalHigh)
	b.AddMatch(SignalTODO, SignalWarn)
	b.AddMatch(SignalTODO, SignalWarn)

	a.Add(b)
	want := SignalCounts{
		High:  9,
		Warn:  3,
		Total: 12,
		FIXME: 2,
		HACK:  1,
		XXX:   1,
		BUG:   1,
		TEMP:  1,
		Panic: 3,
		TODO:  3,
	}
	if a != want {
		t.Fatalf("merged counts = %+v, want %+v", a, want)
	}
	if got := a.MaxSeverity(); got != SignalHigh {
		t.Errorf("merged.MaxSeverity() = %v, want %v", got, SignalHigh)
	}
	const wantSummary = "FIXME:2 HACK:1 XXX:1 BUG:1 TEMP:1 panic:3 TODO:3"
	if got := a.FormatSummary(); got != wantSummary {
		t.Errorf("merged.FormatSummary() = %q, want %q", got, wantSummary)
	}
}

func TestScanLineSignals_NilCounts(t *testing.T) {
	// Must not panic.
	ScanLineSignals("FIXME TODO panic(err)", nil)
}

func TestScanLineSignals_KeywordsAndBoundaries(t *testing.T) {
	tests := []struct {
		name string
		line string
		want SignalCounts
	}{
		// Empty / short / no lead byte
		{name: "empty", line: "", want: SignalCounts{}},
		{name: "len 1", line: "F", want: SignalCounts{}},
		{name: "len 2", line: "TO", want: SignalCounts{}},
		{name: "no lead byte", line: "hello world 12345", want: SignalCounts{}},
		{name: "non-matching lead bytes", line: "FOOBAR HAX XXY BAR TRY print(x)", want: SignalCounts{}},

		// Exact standalone matches for all 7 keywords
		{name: "FIXME exact", line: "FIXME", want: SignalCounts{High: 1, Total: 1, FIXME: 1}},
		{name: "HACK exact", line: "HACK", want: SignalCounts{High: 1, Total: 1, HACK: 1}},
		{name: "XXX exact", line: "XXX", want: SignalCounts{High: 1, Total: 1, XXX: 1}},
		{name: "BUG exact", line: "BUG", want: SignalCounts{High: 1, Total: 1, BUG: 1}},
		{name: "TEMP exact", line: "TEMP", want: SignalCounts{High: 1, Total: 1, TEMP: 1}},
		{name: "panic( exact", line: "panic(", want: SignalCounts{High: 1, Total: 1, Panic: 1}},
		{name: "TODO exact", line: "TODO", want: SignalCounts{Warn: 1, Total: 1, TODO: 1}},

		// Punctuation and code contexts (valid word boundaries)
		{name: "comment FIXME colon", line: "//FIXME: fix race", want: SignalCounts{High: 1, Total: 1, FIXME: 1}},
		{name: "parens HACK", line: "(HACK)", want: SignalCounts{High: 1, Total: 1, HACK: 1}},
		{name: "brackets XXX", line: "[XXX]", want: SignalCounts{High: 1, Total: 1, XXX: 1}},
		{name: "quotes BUG", line: `"BUG"`, want: SignalCounts{High: 1, Total: 1, BUG: 1}},
		{name: "assignment TEMP", line: "TEMP=1", want: SignalCounts{High: 1, Total: 1, TEMP: 1}},
		{name: "block comment TODO", line: "/*TODO*/", want: SignalCounts{Warn: 1, Total: 1, TODO: 1}},
		{name: "qualified panic(", line: "pkg.panic(err)", want: SignalCounts{High: 1, Total: 1, Panic: 1}},
		{name: "panic( empty parens", line: "panic()", want: SignalCounts{High: 1, Total: 1, Panic: 1}},
		{name: "panic( unclosed", line: "if bad { panic(foo", want: SignalCounts{High: 1, Total: 1, Panic: 1}},
		{name: "panic( no trailing boundary", line: "panic(x)bar", want: SignalCounts{High: 1, Total: 1, Panic: 1}},
		{name: "non-matching lead before valid match", line: "FOO FIXME BAR BUG PR panic(1) TRY TODO", want: SignalCounts{High: 3, Warn: 1, Total: 4, FIXME: 1, BUG: 1, Panic: 1, TODO: 1}},
		{name: "partial prefix before valid token", line: "FIX FIXME HACKX HACK XXXX XXX BUGX BUG TEMPX TEMP", want: SignalCounts{High: 5, Total: 5, FIXME: 1, HACK: 1, XXX: 1, BUG: 1, TEMP: 1}},

		// False positives rejected (boundaries & case sensitivity)
		{name: "TODOS", line: "TODOS", want: SignalCounts{}},
		{name: "TODO_LIST", line: "TODO_LIST", want: SignalCounts{}},
		{name: "TODO2", line: "TODO2", want: SignalCounts{}},
		{name: "2TODO", line: "2TODO", want: SignalCounts{}},
		{name: "MY_TODO", line: "MY_TODO", want: SignalCounts{}},
		{name: "lowercase todo", line: "// todo: lowercase", want: SignalCounts{}},
		{name: "mixed case Todo", line: "// Todo: mixed", want: SignalCounts{}},
		{name: "FIXMES", line: "FIXMES", want: SignalCounts{}},
		{name: "aFIXME", line: "aFIXME", want: SignalCounts{}},
		{name: "lowercase fixme", line: "fixme", want: SignalCounts{}},
		{name: "HACKING", line: "HACKING", want: SignalCounts{}},
		{name: "unHACK", line: "unHACK", want: SignalCounts{}},
		{name: "HACK_1", line: "HACK_1", want: SignalCounts{}},
		{name: "lowercase hack", line: "hack", want: SignalCounts{}},
		{name: "XXXX", line: "XXXX", want: SignalCounts{}},
		{name: "aXXX", line: "aXXX", want: SignalCounts{}},
		{name: "XXX_ID", line: "XXX_ID", want: SignalCounts{}},
		{name: "lowercase xxx", line: "xxx", want: SignalCounts{}},
		{name: "DEBUG", line: "DEBUG log message", want: SignalCounts{}},
		{name: "BUGS", line: "BUGS bunny", want: SignalCounts{}},
		{name: "BUG_1", line: "BUG_1", want: SignalCounts{}},
		{name: "BUGGY", line: "BUGGY", want: SignalCounts{}},
		{name: "lowercase bug", line: "bug", want: SignalCounts{}},
		{name: "TEMPLATE", line: "TEMPLATE", want: SignalCounts{}},
		{name: "TEMPORARY", line: "TEMPORARY", want: SignalCounts{}},
		{name: "ATTEMPT", line: "ATTEMPT", want: SignalCounts{}},
		{name: "TEMP_DIR", line: "TEMP_DIR", want: SignalCounts{}},
		{name: "TEMP1", line: "TEMP1", want: SignalCounts{}},
		{name: "lowercase temp", line: "temp", want: SignalCounts{}},
		{name: "myPanic(", line: "myPanic(err)", want: SignalCounts{}},
		{name: "mypanic(", line: "mypanic(err)", want: SignalCounts{}},
		{name: "panicHandler(", line: "panicHandler(err)", want: SignalCounts{}},
		{name: "panic space (", line: "panic (err)", want: SignalCounts{}},
		{name: "panic without paren", line: "panic err", want: SignalCounts{}},
		{name: "_panic(", line: "_panic(err)", want: SignalCounts{}},
		{name: "1panic(", line: "1panic(err)", want: SignalCounts{}},
		{name: "PANIC(", line: "PANIC(err)", want: SignalCounts{}},
		{name: "concatenated keywords", line: "TODOFIXME BUGTODO HACKXXX", want: SignalCounts{}},

		// Multiple matches on one line
		{
			name: "all 7 keywords on one line",
			line: "FIXME: HACK/XXX,BUG;TEMP panic(TODO) TODO",
			want: SignalCounts{High: 6, Warn: 2, Total: 8, FIXME: 1, HACK: 1, XXX: 1, BUG: 1, TEMP: 1, Panic: 1, TODO: 2},
		},
		{
			name: "panic(x)TODO both match because ) is non-word",
			line: "panic(x)TODO",
			want: SignalCounts{High: 1, Warn: 1, Total: 2, Panic: 1, TODO: 1},
		},

		// Unicode surrounding text
		{name: "Japanese letters touching TODO rejected", line: "あTODOい", want: SignalCounts{}},
		{name: "accented letters touching FIXME rejected", line: "éFIXMEé", want: SignalCounts{}},
		{name: "Greek letters touching TODO rejected", line: "αTODOβ", want: SignalCounts{}},
		{name: "trailing Japanese letter rejected", line: "TODOあ", want: SignalCounts{}},
		{name: "Japanese spaces around TODO accepted", line: "日本語 TODO コメント", want: SignalCounts{Warn: 1, Total: 1, TODO: 1}},
		{name: "fullwidth space and colon around FIXME and panic(", line: "日本語　FIXME：対応 panic(エラー)", want: SignalCounts{High: 2, Total: 2, FIXME: 1, Panic: 1}},
		{name: "comment TODO followed by Japanese", line: "// TODO: バグ修正", want: SignalCounts{Warn: 1, Total: 1, TODO: 1}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got SignalCounts
			ScanLineSignals(tc.line, &got)
			if got != tc.want {
				t.Errorf("ScanLineSignals(%q) = %+v, want %+v", tc.line, got, tc.want)
			}
		})
	}
}

func TestFindLineSignalSpans(t *testing.T) {
	tests := []struct {
		name        string
		text        string
		addedPrefix bool
		want        []SignalSpan
	}{
		{
			name:        "addedPrefix true with leading plus",
			text:        "+TODO",
			addedPrefix: true,
			want: []SignalSpan{
				{Start: 1, End: 5, Kind: SignalTODO, Severity: SignalWarn},
			},
		},
		{
			name:        "addedPrefix true rejects line without plus",
			text:        "TODO",
			addedPrefix: true,
			want:        nil,
		},
		{
			name:        "addedPrefix true ignores deleted line",
			text:        "-FIXME TODO panic(x)",
			addedPrefix: true,
			want:        nil,
		},
		{
			name:        "addedPrefix true ignores context line",
			text:        " FIXME TODO panic(x)",
			addedPrefix: true,
			want:        nil,
		},
		{
			name:        "addedPrefix true empty line",
			text:        "",
			addedPrefix: true,
			want:        nil,
		},
		{
			name:        "addedPrefix true short line after plus",
			text:        "+ab",
			addedPrefix: true,
			want:        nil,
		},
		{
			name:        "addedPrefix true no lead byte",
			text:        "+hello world",
			addedPrefix: true,
			want:        nil,
		},
		{
			name:        "addedPrefix false bare match",
			text:        "TODO",
			addedPrefix: false,
			want: []SignalSpan{
				{Start: 0, End: 4, Kind: SignalTODO, Severity: SignalWarn},
			},
		},
		{
			name:        "addedPrefix false scans line starting with minus",
			text:        "-TODO",
			addedPrefix: false,
			want: []SignalSpan{
				{Start: 1, End: 5, Kind: SignalTODO, Severity: SignalWarn},
			},
		},
		{
			name:        "addedPrefix false empty and short",
			text:        "ab",
			addedPrefix: false,
			want:        nil,
		},
		{
			name:        "addedPrefix true with Japanese text and multiple signals",
			text:        "+日本語 panic(err) と TODO!",
			addedPrefix: true,
			want: []SignalSpan{
				{Start: 5, End: 11, Kind: SignalPanic, Severity: SignalHigh},
				{Start: 18, End: 22, Kind: SignalTODO, Severity: SignalWarn},
			},
		},
		{
			name:        "addedPrefix false with 4-byte emoji runes",
			text:        "🚀 TODO ✨ panic(x)",
			addedPrefix: false,
			want: []SignalSpan{
				{Start: 2, End: 6, Kind: SignalTODO, Severity: SignalWarn},
				{Start: 9, End: 15, Kind: SignalPanic, Severity: SignalHigh},
			},
		},
		{
			name:        "addedPrefix true multiple nested signals",
			text:        "+// TODO: FIXME then panic(TODO)",
			addedPrefix: true,
			want: []SignalSpan{
				{Start: 4, End: 8, Kind: SignalTODO, Severity: SignalWarn},
				{Start: 10, End: 15, Kind: SignalFIXME, Severity: SignalHigh},
				{Start: 21, End: 27, Kind: SignalPanic, Severity: SignalHigh},
				{Start: 27, End: 31, Kind: SignalTODO, Severity: SignalWarn},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FindLineSignalSpans(tc.text, tc.addedPrefix)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("FindLineSignalSpans(%q, %v) = %+v, want %+v", tc.text, tc.addedPrefix, got, tc.want)
			}

			// Verify every span slices back to the exact keyword token in rune space.
			runes := []rune(tc.text)
			var fromSpans SignalCounts
			for _, sp := range got {
				slice := string(runes[sp.Start:sp.End])
				if slice != string(sp.Kind) {
					t.Errorf("rune slice [%d:%d] = %q, want %q", sp.Start, sp.End, slice, sp.Kind)
				}
				fromSpans.AddMatch(sp.Kind, sp.Severity)
			}

			// Verify parity with ScanLineSignals.
			scanTarget := tc.text
			if tc.addedPrefix {
				if !strings.HasPrefix(tc.text, "+") {
					return
				}
				scanTarget = tc.text[1:]
			}
			var fromScan SignalCounts
			ScanLineSignals(scanTarget, &fromScan)
			if fromSpans != fromScan {
				t.Errorf("span counts %+v != scan counts %+v", fromSpans, fromScan)
			}
		})
	}
}
