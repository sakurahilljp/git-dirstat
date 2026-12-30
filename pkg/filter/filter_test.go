package filter

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPathFilter_ShouldProcess(t *testing.T) {
	tests := []struct {
		name            string
		targetPrefix    string
		excludePatterns []string
		filePath        string
		want            bool
	}{
		{
			name:         "root target, no excludes, matches everything",
			targetPrefix: "",
			filePath:     "src/main.go",
			want:         true,
		},
		{
			name:         "target prefix matching",
			targetPrefix: "src/",
			filePath:     "src/components/button.go",
			want:         true,
		},
		{
			name:         "target prefix non-matching",
			targetPrefix: "src/",
			filePath:     "pkg/model/model.go",
			want:         false,
		},
		{
			name:            "exclude pattern matching glob",
			targetPrefix:    "",
			excludePatterns: []string{"**/*.test.go", "vendor/**"},
			filePath:        "pkg/util/util.test.go",
			want:            false,
		},
		{
			name:            "exclude pattern matching basename",
			targetPrefix:    "",
			excludePatterns: []string{"*.lock"},
			filePath:        "nested/dir/package.lock",
			want:            false,
		},
		{
			name:            "exclude pattern non-matching",
			targetPrefix:    "src/",
			excludePatterns: []string{"*.md"},
			filePath:        "src/button.go",
			want:            true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := NewPathFilter(tt.targetPrefix, tt.excludePatterns)
			got := f.ShouldProcess(tt.filePath)
			if got != tt.want {
				t.Errorf("ShouldProcess(%q) = %v, want %v", tt.filePath, got, tt.want)
			}
		})
	}
}

func TestPathFilter_ShouldProcessChange(t *testing.T) {
	f := NewPathFilter("src/", []string{"*.lock"})

	// Inside target -> inside target
	if !f.ShouldProcessChange("src/old.go", "src/new.go") {
		t.Errorf("expected true for within target change")
	}

	// Outside -> outside
	if f.ShouldProcessChange("pkg/old.go", "pkg/new.go") {
		t.Errorf("expected false for outside target change")
	}

	// Outside -> inside (file moved into target)
	if !f.ShouldProcessChange("pkg/old.go", "src/new.go") {
		t.Errorf("expected true when destination is in target")
	}

	// Inside -> outside (file moved out of target)
	if !f.ShouldProcessChange("src/old.go", "pkg/new.go") {
		t.Errorf("expected true when source is in target")
	}

	// Nil filter matches everything
	var nilFilter *PathFilter
	if !nilFilter.ShouldProcessChange("any/path", "other/path") {
		t.Errorf("expected true for nil filter")
	}
}

func TestPathFilter_TargetPrefixAndNilSafety(t *testing.T) {
	t.Run("nil receiver safety", func(t *testing.T) {
		var nilFilter *PathFilter
		if got := nilFilter.TargetPrefix(); got != "" {
			t.Errorf("TargetPrefix() = %q, want empty string", got)
		}
		if !nilFilter.ShouldProcess("any/file.go") {
			t.Errorf("ShouldProcess() = false, want true for nil filter")
		}
		if !nilFilter.ShouldProcessChange("any/path", "other/path") {
			t.Errorf("ShouldProcessChange() = false, want true for nil filter")
		}
		if nilFilter.IsExcluded("any/file.go") {
			t.Errorf("IsExcluded() = true, want false for nil filter")
		}
	})

	t.Run("target prefix normalization", func(t *testing.T) {
		cases := []struct {
			input string
			want  string
		}{
			{"", ""},
			{".", ""},
			{"src", "src/"},
			{"src/", "src/"},
			{"a/b", "a/b/"},
		}
		for _, tc := range cases {
			f := NewPathFilter(tc.input, nil)
			if got := f.TargetPrefix(); got != tc.want {
				t.Errorf("NewPathFilter(%q).TargetPrefix() = %q, want %q", tc.input, got, tc.want)
			}
		}
	})

	t.Run("ShouldProcess respects target prefix after negation", func(t *testing.T) {
		f := NewPathFilter("src/", []string{"src/", "!src/keep.go", "!pkg/keep.go"})
		if !f.ShouldProcess("src/keep.go") {
			t.Errorf("expected src/keep.go to be processed")
		}
		if f.ShouldProcess("src/drop.go") {
			t.Errorf("expected src/drop.go to be excluded")
		}
		if f.ShouldProcess("pkg/keep.go") {
			t.Errorf("expected pkg/keep.go to be rejected by target prefix")
		}
	})

	t.Run("ShouldProcessChange edge cases", func(t *testing.T) {
		f := NewPathFilter("", []string{"vendor/", "!vendor/keep.go"})
		if f.ShouldProcessChange("", "") {
			t.Errorf("expected false for empty fromPath and toPath")
		}
		if !f.ShouldProcessChange("vendor/drop.go", "vendor/keep.go") {
			t.Errorf("expected true when toPath is re-included by negation")
		}
		if !f.ShouldProcessChange("vendor/keep.go", "vendor/drop.go") {
			t.Errorf("expected true when fromPath is re-included by negation")
		}
		if f.ShouldProcessChange("vendor/a.go", "vendor/b.go") {
			t.Errorf("expected false when both paths are excluded")
		}
	})
}

func TestPathFilter_IsExcluded_GitignoreSyntax(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		path     string
		want     bool
	}{
		// Directory-only trailing slash: vendor/
		{name: "vendor/ excludes root dir file", patterns: []string{"vendor/"}, path: "vendor/a.go", want: true},
		{name: "vendor/ excludes root dir nested file", patterns: []string{"vendor/"}, path: "vendor/sub/b.go", want: true},
		{name: "vendor/ excludes nested dir file", patterns: []string{"vendor/"}, path: "src/vendor/a.go", want: true},
		{name: "vendor/ excludes deeply nested dir file", patterns: []string{"vendor/"}, path: "a/b/vendor/c/d.go", want: true},
		{name: "vendor/ does not exclude root regular file", patterns: []string{"vendor/"}, path: "vendor", want: false},
		{name: "vendor/ does not exclude nested regular file", patterns: []string{"vendor/"}, path: "src/vendor", want: false},
		{name: "vendor/ does not exclude prefix match", patterns: []string{"vendor/"}, path: "vendor2/a.go", want: false},
		{name: "vendor/ does not exclude suffix match", patterns: []string{"vendor/"}, path: "myvendor/a.go", want: false},

		// Root-anchored directory-only: /vendor/
		{name: "/vendor/ excludes root dir file", patterns: []string{"/vendor/"}, path: "vendor/a.go", want: true},
		{name: "/vendor/ excludes root dir nested file", patterns: []string{"/vendor/"}, path: "vendor/sub/b.go", want: true},
		{name: "/vendor/ does not exclude root regular file", patterns: []string{"/vendor/"}, path: "vendor", want: false},
		{name: "/vendor/ does not exclude nested dir file", patterns: []string{"/vendor/"}, path: "src/vendor/a.go", want: false},
		{name: "/vendor/ does not exclude nested regular file", patterns: []string{"/vendor/"}, path: "src/vendor", want: false},

		// Unanchored without trailing slash: vendor
		{name: "vendor excludes root regular file", patterns: []string{"vendor"}, path: "vendor", want: true},
		{name: "vendor excludes root dir file", patterns: []string{"vendor"}, path: "vendor/a.go", want: true},
		{name: "vendor excludes root dir nested file", patterns: []string{"vendor"}, path: "vendor/sub/b.go", want: true},
		{name: "vendor excludes nested regular file", patterns: []string{"vendor"}, path: "src/vendor", want: true},
		{name: "vendor excludes nested dir file", patterns: []string{"vendor"}, path: "src/vendor/a.go", want: true},
		{name: "vendor excludes nested dir subtree", patterns: []string{"vendor"}, path: "src/vendor/sub/b.go", want: true},
		{name: "vendor does not exclude vendor2", patterns: []string{"vendor"}, path: "vendor2", want: false},
		{name: "vendor does not exclude myvendor/a.go", patterns: []string{"vendor"}, path: "myvendor/a.go", want: false},

		// Root-anchored without trailing slash: /vendor
		{name: "/vendor excludes root regular file", patterns: []string{"/vendor"}, path: "vendor", want: true},
		{name: "/vendor excludes root dir file", patterns: []string{"/vendor"}, path: "vendor/a.go", want: true},
		{name: "/vendor does not exclude nested regular file", patterns: []string{"/vendor"}, path: "src/vendor", want: false},
		{name: "/vendor does not exclude nested dir file", patterns: []string{"/vendor"}, path: "src/vendor/a.go", want: false},

		// Anchored vs unanchored globs: /*.go vs *.go
		{name: "/*.go excludes root go file", patterns: []string{"/*.go"}, path: "main.go", want: true},
		{name: "/*.go does not exclude nested go file", patterns: []string{"/*.go"}, path: "src/main.go", want: false},
		{name: "*.go excludes root go file", patterns: []string{"*.go"}, path: "main.go", want: true},
		{name: "*.go excludes nested go file", patterns: []string{"*.go"}, path: "src/main.go", want: true},
		{name: "*.go excludes deep go file", patterns: []string{"*.go"}, path: "a/b/c/main.go", want: true},

		// Doublestar patterns
		{name: "/** excludes root file", patterns: []string{"/**"}, path: "main.go", want: true},
		{name: "/** excludes nested file", patterns: []string{"/**"}, path: "src/sub/main.go", want: true},
		{name: "** excludes root file", patterns: []string{"**"}, path: "main.go", want: true},
		{name: "** excludes nested file", patterns: []string{"**"}, path: "src/sub/main.go", want: true},
		{name: "vendor/** excludes direct child", patterns: []string{"vendor/**"}, path: "vendor/a.go", want: true},
		{name: "vendor/** excludes nested child", patterns: []string{"vendor/**"}, path: "vendor/sub/b.go", want: true},
		{name: "vendor/** does not exclude regular file vendor", patterns: []string{"vendor/**"}, path: "vendor", want: false},
		{name: "vendor/** does not exclude src/vendor/a.go", patterns: []string{"vendor/**"}, path: "src/vendor/a.go", want: false},
		{name: "a/b/** excludes direct child", patterns: []string{"a/b/**"}, path: "a/b/c.go", want: true},
		{name: "a/b/** excludes nested child", patterns: []string{"a/b/**"}, path: "a/b/c/d.go", want: true},
		{name: "a/b/** does not exclude a/b", patterns: []string{"a/b/**"}, path: "a/b", want: false},
		{name: "a/b/** does not exclude x/a/b/c.go", patterns: []string{"a/b/**"}, path: "x/a/b/c.go", want: false},
		{name: "src/**.go matches src/main.go", patterns: []string{"src/**.go"}, path: "src/main.go", want: true},
		{name: "src/**.go does not match src/sub/main.go", patterns: []string{"src/**.go"}, path: "src/sub/main.go", want: false},
		{name: "**/b/c matches b/c", patterns: []string{"**/b/c"}, path: "b/c", want: true},
		{name: "**/b/c matches a/b/c", patterns: []string{"**/b/c"}, path: "a/b/c", want: true},
		{name: "**/b/c backtracks on x/b/y/b/c", patterns: []string{"**/b/c"}, path: "x/b/y/b/c", want: true},
		{name: "**/b/c excludes subtree x/b/y/b/c/d.go", patterns: []string{"**/b/c"}, path: "x/b/y/b/c/d.go", want: true},
		{name: "**/b/c does not match x/b/y/c", patterns: []string{"**/b/c"}, path: "x/b/y/c", want: false},
		{name: "**/ does not exclude root file", patterns: []string{"**/"}, path: "main.go", want: false},
		{name: "**/ excludes nested file", patterns: []string{"**/"}, path: "src/main.go", want: true},
		{name: "/**/ does not exclude root file", patterns: []string{"/**/"}, path: "main.go", want: false},
		{name: "/**/ excludes nested file", patterns: []string{"/**/"}, path: "src/main.go", want: true},
		{name: "dir/**/ excludes nested dir file", patterns: []string{"dir/**/"}, path: "dir/sub/a.go", want: true},
		{name: "dir/**/ does not exclude direct child", patterns: []string{"dir/**/"}, path: "dir/a.go", want: false},
		{name: "dir/**/ does not exclude regular file dir", patterns: []string{"dir/**/"}, path: "dir", want: false},
		{name: "foo/* excludes direct child", patterns: []string{"foo/*"}, path: "foo/a.go", want: true},
		{name: "foo/* excludes nested child in subdir", patterns: []string{"foo/*"}, path: "foo/sub/b.go", want: true},
		{name: "foo/* does not exclude foo itself", patterns: []string{"foo/*"}, path: "foo", want: false},
		{name: "foo/* does not exclude bar/foo/a.go", patterns: []string{"foo/*"}, path: "bar/foo/a.go", want: false},

		// Negation and last-match-wins
		{name: "negate file inside excluded parent dir", patterns: []string{"build/", "!build/keep.go"}, path: "build/keep.go", want: false},
		{name: "sibling inside excluded parent dir stays excluded", patterns: []string{"build/", "!build/keep.go"}, path: "build/drop.go", want: true},
		{name: "negate directory subtree", patterns: []string{"vendor/", "!vendor/sub/"}, path: "vendor/sub/a.go", want: false},
		{name: "negate directory subtree deep file", patterns: []string{"vendor/", "!vendor/sub/"}, path: "vendor/sub/deep/b.go", want: false},
		{name: "negate directory does not re-include sibling", patterns: []string{"vendor/", "!vendor/sub/"}, path: "vendor/other.go", want: true},
		{name: "negate directory does not re-include regular file of same name", patterns: []string{"vendor/", "!vendor/sub/"}, path: "vendor/sub", want: true},
		{name: "exclude negate re-exclude cycle matches re-excluded", patterns: []string{"*.log", "!a.log", "a.log"}, path: "a.log", want: true},
		{name: "exclude negate re-exclude cycle leaves other excluded", patterns: []string{"*.log", "!a.log", "a.log"}, path: "b.log", want: true},
		{name: "unanchored negation matches nested file", patterns: []string{"*.log", "!keep.log"}, path: "sub/keep.log", want: false},
		{name: "anchored negation matches only root file", patterns: []string{"*.log", "!/keep.log"}, path: "keep.log", want: false},
		{name: "anchored negation does not match nested file", patterns: []string{"*.log", "!/keep.log"}, path: "sub/keep.log", want: true},

		// Ignored empty / degenerate rules
		{name: "empty pattern ignored", patterns: []string{""}, path: "a.go", want: false},
		{name: "bare ! ignored", patterns: []string{"*.go", "!"}, path: "a.go", want: true},
		{name: "bare / ignored", patterns: []string{"*.go", "/"}, path: "a.go", want: true},
		{name: "bare // ignored", patterns: []string{"//"}, path: "a.go", want: false},
		{name: "bare !/ ignored", patterns: []string{"*.go", "!/"}, path: "a.go", want: true},
		{name: "bare !// ignored", patterns: []string{"*.go", "!//"}, path: "a.go", want: true},

		// Brace expansion disabled
		{name: "*.{js,ts} does not match a.js", patterns: []string{"*.{js,ts}"}, path: "a.js", want: false},
		{name: "*.{js,ts} does not match a.ts", patterns: []string{"*.{js,ts}"}, path: "a.ts", want: false},
		{name: "*.{js,ts} matches literal a.{js,ts}", patterns: []string{"*.{js,ts}"}, path: "a.{js,ts}", want: true},
		{name: "*.{js,ts} matches nested literal", patterns: []string{"*.{js,ts}"}, path: "src/a.{js,ts}", want: true},
		{name: "/{a,b}.txt does not match a.txt", patterns: []string{"/{a,b}.txt"}, path: "a.txt", want: false},
		{name: "/{a,b}.txt matches root literal", patterns: []string{"/{a,b}.txt"}, path: "{a,b}.txt", want: true},
		{name: "/{a,b}.txt does not match nested literal", patterns: []string{"/{a,b}.txt"}, path: "src/{a,b}.txt", want: false},
		{name: `escaped \{a,b\} matches literal {a,b}`, patterns: []string{`\{a,b\}`}, path: "{a,b}", want: true},
		{name: `escaped \{a,b\} does not match a`, patterns: []string{`\{a,b\}`}, path: "a", want: false},
		{name: `escaped \\{a,b} matches literal \{a,b}`, patterns: []string{`\\{a,b}`}, path: `\{a,b}`, want: true},
		{name: `escaped \\{a,b} does not match {a,b}`, patterns: []string{`\\{a,b}`}, path: "{a,b}", want: false},
		{name: "unmatched open brace matches literal", patterns: []string{"foo{bar"}, path: "foo{bar", want: true},

		// Escapes
		{name: `\#foo matches #foo`, patterns: []string{`\#foo`}, path: "#foo", want: true},
		{name: `\#foo matches nested #foo`, patterns: []string{`\#foo`}, path: "dir/#foo", want: true},
		{name: `\!foo matches !foo`, patterns: []string{`\!foo`}, path: "!foo", want: true},
		{name: `\!foo matches nested !foo`, patterns: []string{`\!foo`}, path: "dir/!foo", want: true},
		{name: `\!foo does not negate foo`, patterns: []string{"foo", `\!foo`}, path: "foo", want: true},
		{name: `foo\ matches trailing space`, patterns: []string{`foo\ `}, path: "foo ", want: true},
		{name: `foo\ matches nested trailing space`, patterns: []string{`foo\ `}, path: "dir/foo ", want: true},
		{name: `foo\ does not match without space`, patterns: []string{`foo\ `}, path: "foo", want: false},
		{name: `a\/b matches a/b (git behavior)`, patterns: []string{`a\/b`}, path: "a/b", want: true},
		{name: `a\/b is anchored and does not match x/a/b`, patterns: []string{`a\/b`}, path: "x/a/b", want: false},
		{name: `foo\/ is not dirOnly for foo/bar`, patterns: []string{`foo\/`}, path: "foo/bar", want: false},
		{name: `foo\/ does not match foo`, patterns: []string{`foo\/`}, path: "foo", want: false},
		{name: `vendor\\/ is dirOnly for backslash-named dir`, patterns: []string{`vendor\\/`}, path: `vendor\/a.go`, want: true},
		{name: `braces inside character class match literal`, patterns: []string{`file[{a,b}].txt`}, path: "file{.txt", want: true},
		{name: `braces inside character class match comma`, patterns: []string{`file[{a,b}].txt`}, path: "file,.txt", want: true},
		{name: `braces inside character class do not match x`, patterns: []string{`file[{a,b}].txt`}, path: "filex.txt", want: false},
		{name: "spaces and unicode in path", patterns: []string{"docs/日本語 dir/*.md"}, path: "docs/日本語 dir/メモ.md", want: true},

		// Malformed patterns
		{name: "malformed [abc ignored without error", patterns: []string{"[abc"}, path: "a", want: false},
		{name: "malformed [abc does not break subsequent rule", patterns: []string{"[abc", "*.log"}, path: "app.log", want: true},
		{name: "malformed [abc does not clobber earlier rule", patterns: []string{"*.log", "[abc"}, path: "app.log", want: true},

		// Leading slash normalization on input path
		{name: "leading slash normalized for unanchored dir rule", patterns: []string{"vendor/"}, path: "/vendor/a.go", want: true},
		{name: "leading slash normalized for anchored dir rule", patterns: []string{"/vendor/"}, path: "/vendor/a.go", want: true},
		{name: "leading slash normalized respects anchor", patterns: []string{"/vendor/"}, path: "/src/vendor/a.go", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := NewPathFilter("", tt.patterns)
			got := f.IsExcluded(tt.path)
			if got != tt.want {
				t.Errorf("IsExcluded(%q) with %v = %v, want %v", tt.path, tt.patterns, got, tt.want)
			}
		})
	}
}

func TestCompileRule_Helpers(t *testing.T) {
	t.Run("isEscapedAt", func(t *testing.T) {
		cases := []struct {
			s    string
			idx  int
			want bool
		}{
			{"abc", 0, false},
			{`\ `, 1, true},
			{`\\ `, 2, false},
			{`\\\ `, 3, true},
			{`\\\\ `, 4, false},
		}
		for _, tc := range cases {
			if got := isEscapedAt(tc.s, tc.idx); got != tc.want {
				t.Errorf("isEscapedAt(%q, %d) = %v, want %v", tc.s, tc.idx, got, tc.want)
			}
		}
	})

	t.Run("trimUnescapedTrailingSpaces", func(t *testing.T) {
		cases := []struct {
			in   string
			want string
		}{
			{"", ""},
			{"   ", ""},
			{"\t", "\t"},
			{"  foo  ", "  foo"},
			{`foo\ `, `foo\ `},
			{`foo\   `, `foo\ `},
			{`foo\\ `, `foo\\`},
			{`foo\\\ `, `foo\\\ `},
			{`foo\\\   `, `foo\\\ `},
			{`\ `, `\ `},
		}
		for _, tc := range cases {
			if got := trimUnescapedTrailingSpaces(tc.in); got != tc.want {
				t.Errorf("trimUnescapedTrailingSpaces(%q) = %q, want %q", tc.in, got, tc.want)
			}
		}
	})

	t.Run("escapeBraces", func(t *testing.T) {
		cases := []struct {
			in   string
			want string
		}{
			{"*.go", "*.go"},
			{"*.{js,ts}", `*.\{js,ts\}`},
			{`\{a,b\}`, `\{a,b\}`},
			{`\\{a,b}`, `\\\{a,b\}`},
			{`trail\`, `trail\`},
			{`foo{bar`, `foo\{bar`},
		}
		for _, tc := range cases {
			if got := escapeBraces(tc.in); got != tc.want {
				t.Errorf("escapeBraces(%q) = %q, want %q", tc.in, got, tc.want)
			}
		}
	})
}

func TestLoadPatternsFromFile(t *testing.T) {
	tempDir := t.TempDir()

	t.Run("strict gitignore line semantics", func(t *testing.T) {
		filePath := filepath.Join(tempDir, ".testignore")
		content := "" +
			"# Comment line\n" +
			"\n" +
			"   \n" +
			"\t\n" +
			"  node_modules/**  \n" +
			"  # indented is not a comment  \n" +
			"# Another comment\n" +
			"*.log\r\n" +
			"*.bak\r\r\n" +
			"*.txt # inline is not a comment\n" +
			`\#foo` + "\n" +
			`\!foo` + "\n" +
			`foo\ ` + "\n" +
			`bar\   ` + "\n" +
			`baz\\ ` + "\n" +
			`qux\\\   ` + "\n" +
			`\ ` + "\n" +
			"vendor/**   \r"

		if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
			t.Fatalf("failed to write test file: %v", err)
		}

		patterns, err := LoadPatternsFromFile(filePath)
		if err != nil {
			t.Fatalf("LoadPatternsFromFile failed: %v", err)
		}

		expected := []string{
			"\t",
			"  node_modules/**",
			"  # indented is not a comment",
			"*.log",
			"*.bak",
			"*.txt # inline is not a comment",
			`\#foo`,
			`\!foo`,
			`foo\ `,
			`bar\ `,
			`baz\\`,
			`qux\\\ `,
			`\ `,
			"vendor/**",
		}
		if !reflect.DeepEqual(patterns, expected) {
			t.Errorf("LoadPatternsFromFile got:\n  %q\nwant:\n  %q", patterns, expected)
		}
	})

	t.Run("non-existent file returns error", func(t *testing.T) {
		_, err := LoadPatternsFromFile(filepath.Join(tempDir, "non_existent"))
		if err == nil {
			t.Errorf("expected error for non-existent file, got nil")
		}
	})

	t.Run("directory returns error", func(t *testing.T) {
		_, err := LoadPatternsFromFile(tempDir)
		if err == nil {
			t.Errorf("expected error for directory, got nil")
		}
	})

	t.Run("pattern longer than 64 KiB loads without ErrTooLong", func(t *testing.T) {
		filePath := filepath.Join(tempDir, ".longignore")
		longPattern := strings.Repeat("a", 100*1024) + ".log"
		content := longPattern + "\n*.tmp\n"
		if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
			t.Fatalf("failed to write long pattern file: %v", err)
		}

		patterns, err := LoadPatternsFromFile(filePath)
		if err != nil {
			t.Fatalf("LoadPatternsFromFile failed for >64 KiB line: %v", err)
		}
		want := []string{longPattern, "*.tmp"}
		if len(patterns) != len(want) {
			t.Fatalf("got %d patterns, want %d", len(patterns), len(want))
		}
		if !reflect.DeepEqual(patterns, want) {
			t.Errorf("got pattern len[0]=%d, want len[0]=%d", len(patterns[0]), len(want[0]))
		}
	})
}
