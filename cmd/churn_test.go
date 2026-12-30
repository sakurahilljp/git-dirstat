package cmd

import (
	"bytes"
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
	"github.com/spf13/cobra"
)

func TestChurnCommand_Help(t *testing.T) {
	cmd := NewRootCommand()
	b := bytes.NewBufferString("")
	cmd.SetOut(b)
	cmd.SetErr(b)
	cmd.SetArgs([]string{"churn", "--help"})

	err := cmd.Execute()
	if err != nil {
		t.Fatalf("churn --help failed: %v", err)
	}

	out := b.String()
	if !strings.Contains(out, "churn analyzes git commit history") {
		t.Errorf("churn help output missing description: %s", out)
	}
	if !strings.Contains(out, "--since") || !strings.Contains(out, "--max-count") || !strings.Contains(out, "--fast") {
		t.Errorf("churn help output missing expected flags: %s", out)
	}
}

func TestChurnCommand_InvalidArgs(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{
			name:    "invalid depth",
			args:    []string{"churn", "--depth", "0"},
			wantErr: "depth must be greater than or equal to 1",
		},
		{
			name:    "invalid sort",
			args:    []string{"churn", "--sort", "unknown"},
			wantErr: "invalid sort field",
		},
		{
			name:    "invalid format",
			args:    []string{"churn", "--format", "invalid"},
			wantErr: "invalid format",
		},
		{
			name:    "invalid since date",
			args:    []string{"churn", "--since", "not-a-date"},
			wantErr: "invalid --since date",
		},
		{
			name:    "negative top",
			args:    []string{"churn", "--top", "-1"},
			wantErr: "top must be non-negative",
		},
		{
			name:    "too many positional args",
			args:    []string{"churn", "c1", "c2"},
			wantErr: "too many positional arguments",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := NewRootCommand()
			b := bytes.NewBufferString("")
			cmd.SetOut(b)
			cmd.SetErr(b)
			cmd.SetArgs(tt.args)

			err := cmd.Execute()
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected error containing %q, got %q", tt.wantErr, err.Error())
			}
		})
	}
}

func TestParseDate(t *testing.T) {
	// Standard ISO 8601
	d, err := parseDate("2026-01-15")
	if err != nil {
		t.Fatalf("parseDate failed: %v", err)
	}
	if d.Year() != 2026 || d.Month() != 1 || d.Day() != 15 {
		t.Errorf("unexpected date parsed: %v", d)
	}

	// Relative time
	dRel, err := parseDate("7 days ago")
	if err != nil {
		t.Fatalf("parseDate relative failed: %v", err)
	}
	if dRel == nil {
		t.Fatal("expected non-nil relative date")
	}

	// Invalid
	_, err = parseDate("invalid")
	if err == nil {
		t.Fatal("expected error for invalid date")
	}
}

func TestParseDateExtended(t *testing.T) {
	tests := []struct {
		input   string
		isError bool
	}{
		{"2 hours ago", false},
		{"1 week ago", false},
		{"2 weeks ago", false},
		{"1 month ago", false},
		{"3 months ago", false},
		{"1 year ago", false},
		{"2 years ago", false},
		{"2026/01/02", false},
		{"2026-01-02 15:04:05", false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			_, err := parseDate(tt.input)
			if tt.isError && err == nil {
				t.Errorf("expected error for %q", tt.input)
			}
			if !tt.isError && err != nil {
				t.Errorf("unexpected error for %q: %v", tt.input, err)
			}
		})
	}
}

func TestParseDate_RelativeOverflowAndBounds(t *testing.T) {
	overflowCases := []string{
		"300 years ago",
		"293 years ago",
		"9999999999999999999999 days ago",
		strconv.FormatInt(math.MaxInt64/int64(time.Hour)+1, 10) + " hours ago",
		strconv.FormatInt(math.MaxInt64/int64(24*time.Hour)+1, 10) + " days ago",
		strconv.FormatInt(math.MaxInt64/int64(7*24*time.Hour)+1, 10) + " weeks ago",
		strconv.FormatInt(math.MaxInt64/int64(30*24*time.Hour)+1, 10) + " months ago",
		strconv.FormatInt(math.MaxInt64/int64(365*24*time.Hour)+1, 10) + " years ago",
	}
	for _, input := range overflowCases {
		t.Run("overflow_"+input, func(t *testing.T) {
			got, err := parseDate(input)
			if err == nil {
				t.Fatalf("parseDate(%q) succeeded with %v, want out-of-range error", input, got)
			}
			if !strings.Contains(err.Error(), "relative date value out of range") {
				t.Errorf("parseDate(%q) error = %q, want substring %q", input, err.Error(), "relative date value out of range")
			}
		})
	}

	validCases := []struct {
		input string
		dur   time.Duration
	}{
		{"2 hours ago", 2 * time.Hour},
		{"7 days ago", 7 * 24 * time.Hour},
		{"292 years ago", 292 * 365 * 24 * time.Hour},
	}
	for _, tc := range validCases {
		t.Run("valid_"+tc.input, func(t *testing.T) {
			before := time.Now().Add(-tc.dur)
			got, err := parseDate(tc.input)
			after := time.Now().Add(-tc.dur)
			if err != nil {
				t.Fatalf("parseDate(%q) unexpected error: %v", tc.input, err)
			}
			if got == nil {
				t.Fatalf("parseDate(%q) returned nil time", tc.input)
			}
			if got.Before(before.Add(-time.Second)) || got.After(after.Add(time.Second)) {
				t.Errorf("parseDate(%q) = %v, want between %v and %v", tc.input, *got, before, after)
			}
		})
	}
}

func TestParseDate_AllUnitsSingularAndPlural(t *testing.T) {
	cases := []struct {
		input string
		dur   time.Duration
	}{
		{input: "1 hour ago", dur: time.Hour},
		{input: "3 hours ago", dur: 3 * time.Hour},
		{input: "1 day ago", dur: 24 * time.Hour},
		{input: "5 days ago", dur: 5 * 24 * time.Hour},
		{input: "1 week ago", dur: 7 * 24 * time.Hour},
		{input: "2 weeks ago", dur: 2 * 7 * 24 * time.Hour},
		{input: "1 month ago", dur: 30 * 24 * time.Hour},
		{input: "4 months ago", dur: 4 * 30 * 24 * time.Hour},
		{input: "1 year ago", dur: 365 * 24 * time.Hour},
		{input: "2 years ago", dur: 2 * 365 * 24 * time.Hour},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			before := time.Now().Add(-tc.dur)
			got, err := parseDate(tc.input)
			after := time.Now().Add(-tc.dur)
			if err != nil {
				t.Fatalf("parseDate(%q) unexpected error: %v", tc.input, err)
			}
			if got == nil {
				t.Fatalf("parseDate(%q) returned nil time", tc.input)
			}
			if got.Before(before.Add(-time.Second)) || got.After(after.Add(time.Second)) {
				t.Errorf("parseDate(%q) = %v, want within [%v, %v]", tc.input, *got, before.Add(-time.Second), after.Add(time.Second))
			}
		})
	}
}

func TestChurnCommand_ValidArgs(t *testing.T) {
	cmd := NewRootCommand()
	b := bytes.NewBufferString("")
	cmd.SetOut(b)
	cmd.SetErr(b)
	cmd.SetArgs([]string{"churn", "--depth", "2", "--sort", "added", "--reverse", "--top", "5", "--format", "json", "--since", "1 week ago", "--max-count", "10", "--fast", "--stat", "--percent", "--graph", "--exclude", "vendor/**", "--exclude-from", "empty.txt"})

	// It will try to run and since it's a real command, it might fail on run because we are outside a git repo or something, but the args parsing will pass
	// Actually we expect it to fail with "not a git repository" or similar if we don't mock it, but we can verify the error message is not about argument validation.
	err := cmd.Execute()
	if err != nil && (strings.Contains(err.Error(), "invalid") || strings.Contains(err.Error(), "must be")) {
		t.Errorf("unexpected validation error: %v", err)
	}
}

func TestChurnCommand_CanceledContext(t *testing.T) {
	t.Run("canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		var outBuf bytes.Buffer
		root := NewRootCommand()
		root.SetOut(&outBuf)
		root.SetArgs([]string{"churn"})
		err := root.ExecuteContext(ctx)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.Canceled, not ExitCodeError: %v", err)
		}
		if outBuf.Len() != 0 {
			t.Errorf("expected empty stdout, got %q", outBuf.String())
		}
	})

	t.Run("deadline exceeded", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		var outBuf bytes.Buffer
		root := NewRootCommand()
		root.SetOut(&outBuf)
		root.SetArgs([]string{"churn"})
		err := root.ExecuteContext(ctx)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got err=%v, want context.DeadlineExceeded", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.DeadlineExceeded, not ExitCodeError: %v", err)
		}
		if outBuf.Len() != 0 {
			t.Errorf("expected empty stdout, got %q", outBuf.String())
		}
	})
}

func TestChurnCommand_IgnoreAllSpaceFlag(t *testing.T) {
	cmd := NewChurnCommand()
	flag := cmd.Flags().Lookup("ignore-all-space")
	if flag == nil {
		t.Fatal("churn command missing --ignore-all-space flag")
	}
	if flag.DefValue != "false" {
		t.Errorf("default value = %q, want %q", flag.DefValue, "false")
	}
	if sh := cmd.Flags().ShorthandLookup("w"); sh == nil || sh.Name != "ignore-all-space" {
		t.Fatalf("shorthand -w = %+v, want ignore-all-space", sh)
	}

	var helpBuf bytes.Buffer
	helpRoot := NewRootCommand()
	helpRoot.SetOut(&helpBuf)
	helpRoot.SetArgs([]string{"churn", "--help"})
	if err := helpRoot.Execute(); err != nil {
		t.Fatalf("churn --help failed: %v", err)
	}
	if !strings.Contains(helpBuf.String(), "-w, --ignore-all-space") {
		t.Errorf("churn help missing '-w, --ignore-all-space':\n%s", helpBuf.String())
	}

	cases := []struct {
		name     string
		args     []string
		wantWS   bool
		wantFast bool
	}{
		{name: "default false", args: nil, wantWS: false, wantFast: false},
		{name: "short -w", args: []string{"-w"}, wantWS: true, wantFast: false},
		{name: "long --ignore-all-space", args: []string{"--ignore-all-space"}, wantWS: true, wantFast: false},
		{name: "explicit --ignore-all-space=false", args: []string{"--ignore-all-space=false"}, wantWS: false, wantFast: false},
		{name: "combined --fast -w", args: []string{"--fast", "-w"}, wantWS: true, wantFast: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := NewChurnCommand()
			if err := c.ParseFlags(tc.args); err != nil {
				t.Fatalf("ParseFlags(%v): %v", tc.args, err)
			}
			cfg, err := parseAndValidateChurn(c, c.Flags().Args())
			if err != nil {
				t.Fatalf("parseAndValidateChurn(%v): %v", tc.args, err)
			}
			if cfg.IgnoreWhitespace != tc.wantWS || cfg.Fast != tc.wantFast {
				t.Errorf("got IgnoreWhitespace=%v Fast=%v, want %v/%v", cfg.IgnoreWhitespace, cfg.Fast, tc.wantWS, tc.wantFast)
			}
		})
	}
}

func TestChurnCommand_ThresholdFlags(t *testing.T) {
	cmd := NewChurnCommand()
	for _, name := range []string{"min-percent", "min-lines"} {
		flag := cmd.Flags().Lookup(name)
		if flag == nil {
			t.Fatalf("churn command missing --%s flag", name)
		}
		if flag.DefValue != "0" {
			t.Errorf("--%s default value = %q, want %q", name, flag.DefValue, "0")
		}
	}

	var helpBuf bytes.Buffer
	helpRoot := NewRootCommand()
	helpRoot.SetOut(&helpBuf)
	helpRoot.SetArgs([]string{"churn", "--help"})
	if err := helpRoot.Execute(); err != nil {
		t.Fatalf("churn --help failed: %v", err)
	}
	if !strings.Contains(helpBuf.String(), "--min-percent") || !strings.Contains(helpBuf.String(), "--min-lines") {
		t.Errorf("churn help missing threshold flags:\n%s", helpBuf.String())
	}

	validCases := []struct {
		name        string
		args        []string
		wantPercent float64
		wantLines   int
	}{
		{name: "defaults", args: nil, wantPercent: 0, wantLines: 0},
		{name: "explicit zero", args: []string{"--min-percent", "0", "--min-lines", "0"}, wantPercent: 0, wantLines: 0},
		{name: "decimal min-percent", args: []string{"--min-percent", "1.14"}, wantPercent: 1.14, wantLines: 0},
		{name: "max min-percent", args: []string{"--min-percent", "100"}, wantPercent: 100, wantLines: 0},
		{name: "combined", args: []string{"--min-percent", "12.5", "--min-lines", "25"}, wantPercent: 12.5, wantLines: 25},
	}
	for _, tc := range validCases {
		t.Run("valid_"+tc.name, func(t *testing.T) {
			c := NewChurnCommand()
			if err := c.ParseFlags(tc.args); err != nil {
				t.Fatalf("ParseFlags(%v): %v", tc.args, err)
			}
			cfg, err := parseAndValidateChurn(c, c.Flags().Args())
			if err != nil {
				t.Fatalf("parseAndValidateChurn(%v): %v", tc.args, err)
			}
			if cfg.MinPercent != tc.wantPercent || cfg.MinLines != tc.wantLines {
				t.Errorf("got MinPercent=%v MinLines=%d, want %v/%d", cfg.MinPercent, cfg.MinLines, tc.wantPercent, tc.wantLines)
			}
		})
	}

	invalidCases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "min-percent negative", args: []string{"churn", "--min-percent", "-0.1"}, wantErr: "--min-percent must be between 0 and 100"},
		{name: "min-percent above 100", args: []string{"churn", "--min-percent", "100.1"}, wantErr: "--min-percent must be between 0 and 100"},
		{name: "min-percent NaN", args: []string{"churn", "--min-percent", "NaN"}, wantErr: "--min-percent must be between 0 and 100"},
		{name: "min-percent +Inf", args: []string{"churn", "--min-percent", "+Inf"}, wantErr: "--min-percent must be between 0 and 100"},
		{name: "min-percent -Inf", args: []string{"churn", "--min-percent", "-Inf"}, wantErr: "--min-percent must be between 0 and 100"},
		{name: "min-lines negative", args: []string{"churn", "--min-lines", "-1"}, wantErr: "--min-lines must be greater than or equal to 0"},
	}
	for _, tc := range invalidCases {
		t.Run("invalid_"+tc.name, func(t *testing.T) {
			root := NewRootCommand()
			root.SetOut(&bytes.Buffer{})
			root.SetErr(&bytes.Buffer{})
			root.SetArgs(tc.args)
			err := root.Execute()
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 2 {
				t.Fatalf("args %v: expected ExitCodeError(2), got %v", tc.args, err)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("args %v: error %q missing %q", tc.args, err.Error(), tc.wantErr)
			}
		})
	}
}

func TestChurnCommand_FlagParseErrors(t *testing.T) {
	invocations := []struct {
		name   string
		newCmd func() *cobra.Command
		prefix []string
	}{
		{name: "direct", newCmd: NewChurnCommand},
		{name: "root churn", newCmd: NewRootCommand, prefix: []string{"churn"}},
		{name: "root hotspot alias", newCmd: NewRootCommand, prefix: []string{"hotspot"}},
	}

	cases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "unknown flag", args: []string{"--no-such-flag"}, wantErr: "unknown flag"},
		{name: "unknown shorthand flag", args: []string{"-Z"}, wantErr: "unknown shorthand flag"},
		{name: "flag needs an argument long", args: []string{"--depth"}, wantErr: "flag needs an argument"},
		{name: "flag needs an argument short", args: []string{"-d"}, wantErr: "flag needs an argument"},
		{name: "invalid argument int", args: []string{"--depth", "abc"}, wantErr: "invalid argument"},
		{name: "invalid argument top", args: []string{"--top", "abc"}, wantErr: "invalid argument"},
		{name: "bad flag syntax", args: []string{"---bad"}, wantErr: "bad flag syntax"},
	}

	for _, inv := range invocations {
		t.Run(inv.name, func(t *testing.T) {
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					args := append(append([]string(nil), inv.prefix...), tc.args...)
					err := executeCommandForFlagErrorTest(t, context.Background(), inv.newCmd(), args)
					assertFlagExitCodeError(t, err, tc.wantErr)
				})
			}
		})
	}
}
