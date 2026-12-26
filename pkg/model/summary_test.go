package model

import (
	"reflect"
	"testing"
)

func TestDomainCategoryLabel(t *testing.T) {
	tests := []struct {
		name string
		cat  DomainCategory
		want string
	}{
		{name: "code", cat: DomainCode, want: "Code"},
		{name: "test", cat: DomainTest, want: "Tests"},
		{name: "config", cat: DomainConfig, want: "Config/Infra"},
		{name: "docs", cat: DomainDocs, want: "Docs"},
		{name: "other", cat: DomainOther, want: "Other/Bin"},
		{name: "empty fallback", cat: DomainCategory(""), want: "Other/Bin"},
		{name: "unknown fallback", cat: DomainCategory("custom"), want: "Other/Bin"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cat.Label(); got != tc.want {
				t.Errorf("DomainCategory(%q).Label() = %q, want %q", tc.cat, got, tc.want)
			}
		})
	}
}

func TestClassifyFileDomain(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		isBinary bool
		want     DomainCategory
	}{
		// Binary override takes precedence over every other rule.
		{name: "binary go file", path: "pkg/main.go", isBinary: true, want: DomainOther},
		{name: "binary docs file", path: "docs/img.md", isBinary: true, want: DomainOther},
		{name: "binary test file", path: "pkg/foo_test.go", isBinary: true, want: DomainOther},
		{name: "binary config file", path: "go.mod", isBinary: true, want: DomainOther},
		{name: "binary testdata bin", path: "testdata/in.bin", isBinary: true, want: DomainOther},
		{name: "binary empty path", path: "", isBinary: true, want: DomainOther},

		// Empty / root-only paths.
		{name: "empty path", path: "", want: DomainOther},
		{name: "whitespace path", path: "   \t ", want: DomainOther},
		{name: "dot path", path: ".", want: DomainOther},
		{name: "dot slash path", path: "./", want: DomainOther},
		{name: "slash path", path: "/", want: DomainOther},
		{name: "multi slash path", path: "///", want: DomainOther},

		// Test filename patterns (highest non-binary precedence).
		{name: "go unit test", path: "foo_test.go", want: DomainTest},
		{name: "nested go unit test", path: "pkg/foo_test.go", want: DomainTest},
		{name: "tsx dot test", path: "app.test.tsx", want: DomainTest},
		{name: "js dot spec", path: "user.spec.js", want: DomainTest},
		{name: "py test prefix", path: "test_helper.py", want: DomainTest},
		{name: "uppercase py test prefix", path: "TEST_HELPER.PY", want: DomainTest},
		{name: "uppercase go test", path: "PKG/FOO_TEST.GO", want: DomainTest},
		{name: "windows backslash test", path: `pkg\sub\foo_test.go`, want: DomainTest},
		{name: "windows backslash spec", path: `web\user.SPEC.ts`, want: DomainTest},
		{name: "test filename no ext suffix", path: "pkg/helper_test", want: DomainTest},
		{name: "test prefix without ext not matched", path: "test_helper", want: DomainOther},
		{name: "test filename overrides docs", path: "docs/foo_test.md", want: DomainTest},
		{name: "test filename overrides config", path: "go.test.yaml", want: DomainTest},

		// Docs basenames, extensions, and directory segments (before test dirs).
		{name: "readme md", path: "README.md", want: DomainDocs},
		{name: "readme no ext", path: "readme", want: DomainDocs},
		{name: "changelog", path: "CHANGELOG", want: DomainDocs},
		{name: "changelog md", path: "CHANGELOG.md", want: DomainDocs},
		{name: "license", path: "LICENSE", want: DomainDocs},
		{name: "license txt", path: "LICENSE.txt", want: DomainDocs},
		{name: "contributing md", path: "CONTRIBUTING.md", want: DomainDocs},
		{name: "notice", path: "NOTICE", want: DomainDocs},
		{name: "authors", path: "AUTHORS", want: DomainDocs},
		{name: "docs before test dir", path: "docs/test-plan.md", want: DomainDocs},
		{name: "docs dir overrides nested tests dir", path: "docs/tests/plan.go", want: DomainDocs},
		{name: "rst ext", path: "guide.rst", want: DomainDocs},
		{name: "txt ext", path: "notes.txt", want: DomainDocs},
		{name: "doc dir adoc", path: "doc/arch.adoc", want: DomainDocs},
		{name: "mdx ext", path: "content/post.mdx", want: DomainDocs},
		{name: "uppercase docs dir html", path: "site/DOCS/page.html", want: DomainDocs},
		{name: "windows backslash docs dir", path: `doc\arch.adoc`, want: DomainDocs},
		{name: "docs prefix basename", path: "readme_notes.md", want: DomainDocs},

		// Test directories.
		{name: "test and testdata json fixture", path: "test/testdata/fixture.json", want: DomainTest},
		{name: "tests dir go helper", path: "pkg/tests/helper.go", want: DomainTest},
		{name: "jest __tests__ dir", path: "web/__tests__/a.js", want: DomainTest},
		{name: "spec dir ruby", path: "spec/a.rb", want: DomainTest},
		{name: "specs dir ts", path: "specs/b.ts", want: DomainTest},
		{name: "testdata non-binary bin", path: "testdata/in.bin", want: DomainTest},
		{name: "windows backslash tests dir", path: `pkg\tests\helper.go`, want: DomainTest},

		// Config / Infra / Dependencies.
		{name: "go.mod", path: "go.mod", want: DomainConfig},
		{name: "go.sum", path: "go.sum", want: DomainConfig},
		{name: "go.work", path: "go.work", want: DomainConfig},
		{name: "go.work.sum", path: "go.work.sum", want: DomainConfig},
		{name: "package.json", path: "package.json", want: DomainConfig},
		{name: "package-lock.json", path: "package-lock.json", want: DomainConfig},
		{name: "yarn.lock", path: "yarn.lock", want: DomainConfig},
		{name: "pnpm-lock.yaml", path: "pnpm-lock.yaml", want: DomainConfig},
		{name: "Cargo.toml", path: "Cargo.toml", want: DomainConfig},
		{name: "Cargo.lock", path: "Cargo.lock", want: DomainConfig},
		{name: "Gemfile", path: "Gemfile", want: DomainConfig},
		{name: "Gemfile.lock", path: "Gemfile.lock", want: DomainConfig},
		{name: "poetry.lock", path: "poetry.lock", want: DomainConfig},
		{name: "pyproject.toml", path: "pyproject.toml", want: DomainConfig},
		{name: "Makefile", path: "Makefile", want: DomainConfig},
		{name: "GNUmakefile", path: "GNUmakefile", want: DomainConfig},
		{name: "Dockerfile", path: "Dockerfile", want: DomainConfig},
		{name: "Dockerfile.dev", path: "Dockerfile.dev", want: DomainConfig},
		{name: "docker-compose.yml", path: "docker-compose.yml", want: DomainConfig},
		{name: "docker-compose.prod.yaml", path: "docker-compose.prod.yaml", want: DomainConfig},
		{name: "compose.yaml", path: "compose.yaml", want: DomainConfig},
		{name: "compose.yml", path: "compose.yml", want: DomainConfig},
		{name: "compose.go is code not config", path: "compose.go", want: DomainCode},
		{name: "compose.ts is code not config", path: "pkg/compose.ts", want: DomainCode},
		{name: "requirements.txt", path: "requirements.txt", want: DomainConfig},
		{name: "requirements-dev.txt", path: "requirements-dev.txt", want: DomainConfig},
		{name: "requirements.in", path: "requirements.in", want: DomainConfig},
		{name: "requirements.go is code not config", path: "requirements.go", want: DomainCode},
		{name: "requirements.py is code not config", path: "requirements.py", want: DomainCode},
		{name: "github workflow yml", path: ".github/workflows/ci.yml", want: DomainConfig},
		{name: "circleci dir", path: ".circleci/config.yml", want: DomainConfig},
		{name: "migrations sql", path: "migrations/001.sql", want: DomainConfig},
		{name: "migrations dir go", path: "migrations/001_init.go", want: DomainConfig},
		{name: "env local", path: ".env.local", want: DomainConfig},
		{name: "env production", path: "deploy/.env.production", want: DomainConfig},
		{name: "app.yaml", path: "app.yaml", want: DomainConfig},
		{name: "app.yml", path: "app.yml", want: DomainConfig},
		{name: "cfg.toml", path: "cfg.toml", want: DomainConfig},
		{name: "data.json", path: "data.json", want: DomainConfig},
		{name: "ini ext", path: "config.ini", want: DomainConfig},
		{name: "cfg ext", path: "config.cfg", want: DomainConfig},
		{name: "conf ext", path: "nginx.conf", want: DomainConfig},
		{name: "env ext", path: "service.env", want: DomainConfig},
		{name: "sql ext", path: "schema.sql", want: DomainConfig},
		{name: "tf ext", path: "infra/main.tf", want: DomainConfig},
		{name: "tfvars ext", path: "infra/prod.tfvars", want: DomainConfig},
		{name: "hcl ext", path: "infra/policy.hcl", want: DomainConfig},
		{name: "proto ext", path: "api/v1.proto", want: DomainConfig},
		{name: "lock ext", path: "deps/custom.lock", want: DomainConfig},
		{name: "golangci prefix", path: ".golangci.yml", want: DomainConfig},
		{name: "goreleaser prefix", path: ".goreleaser.yaml", want: DomainConfig},
		{name: "gitlab-ci prefix", path: ".gitlab-ci.yml", want: DomainConfig},
		{name: "gitignore", path: ".gitignore", want: DomainConfig},
		{name: "git-dirstat-ignore", path: ".git-dirstat-ignore", want: DomainConfig},
		{name: "editorconfig", path: ".editorconfig", want: DomainConfig},

		// Source code extensions.
		{name: "go", path: "cmd/main.go", want: DomainCode},
		{name: "ts", path: "web/index.ts", want: DomainCode},
		{name: "tsx", path: "web/App.tsx", want: DomainCode},
		{name: "js", path: "web/index.js", want: DomainCode},
		{name: "jsx", path: "web/App.jsx", want: DomainCode},
		{name: "mjs", path: "web/mod.mjs", want: DomainCode},
		{name: "cjs", path: "web/mod.cjs", want: DomainCode},
		{name: "py", path: "scripts/run.py", want: DomainCode},
		{name: "rs", path: "src/lib.rs", want: DomainCode},
		{name: "java", path: "src/Main.java", want: DomainCode},
		{name: "kt", path: "src/Main.kt", want: DomainCode},
		{name: "kts", path: "build.gradle.kts", want: DomainCode},
		{name: "scala", path: "src/App.scala", want: DomainCode},
		{name: "c", path: "src/core.c", want: DomainCode},
		{name: "cc", path: "src/core.cc", want: DomainCode},
		{name: "cpp", path: "src/core.cpp", want: DomainCode},
		{name: "cxx", path: "src/core.cxx", want: DomainCode},
		{name: "h", path: "include/core.h", want: DomainCode},
		{name: "hh", path: "include/core.hh", want: DomainCode},
		{name: "hpp", path: "include/core.hpp", want: DomainCode},
		{name: "cs", path: "src/Program.cs", want: DomainCode},
		{name: "rb", path: "lib/app.rb", want: DomainCode},
		{name: "php", path: "src/index.php", want: DomainCode},
		{name: "swift", path: "ios/App.swift", want: DomainCode},
		{name: "m", path: "ios/Bridge.m", want: DomainCode},
		{name: "mm", path: "ios/Bridge.mm", want: DomainCode},
		{name: "sh", path: "scripts/build.sh", want: DomainCode},
		{name: "bash", path: "scripts/build.bash", want: DomainCode},
		{name: "zsh", path: "scripts/build.zsh", want: DomainCode},
		{name: "fish", path: "scripts/build.fish", want: DomainCode},
		{name: "ps1", path: "scripts/build.ps1", want: DomainCode},
		{name: "css", path: "web/app.css", want: DomainCode},
		{name: "scss", path: "web/app.scss", want: DomainCode},
		{name: "sass", path: "web/app.sass", want: DomainCode},
		{name: "less", path: "web/app.less", want: DomainCode},
		{name: "html", path: "web/index.html", want: DomainCode},
		{name: "htm", path: "web/index.htm", want: DomainCode},
		{name: "vue", path: "web/App.vue", want: DomainCode},
		{name: "svelte", path: "web/App.svelte", want: DomainCode},
		{name: "dart", path: "lib/main.dart", want: DomainCode},
		{name: "ex", path: "lib/app.ex", want: DomainCode},
		{name: "exs", path: "mix.exs", want: DomainCode},
		{name: "erl", path: "src/app.erl", want: DomainCode},
		{name: "hs", path: "src/Main.hs", want: DomainCode},
		{name: "lua", path: "scripts/init.lua", want: DomainCode},
		{name: "r", path: "analysis/model.r", want: DomainCode},
		{name: "zig", path: "src/main.zig", want: DomainCode},
		{name: "nim", path: "src/main.nim", want: DomainCode},
		{name: "uppercase go ext", path: "pkg/MAIN.GO", want: DomainCode},

		// Path normalization, spaces, unicode.
		{name: "dot slash normalized", path: "./pkg/sub/../app.go", want: DomainCode},
		{name: "leading slash normalized", path: "/pkg/app.go", want: DomainCode},
		{name: "spaces and unicode code", path: "pkg/日本語 ファイル.go", want: DomainCode},

		// Other / unknown.
		{name: "no extension binary-like name", path: "bin/mytool", want: DomainOther},
		{name: "unknown extension", path: "assets/data.xyz", want: DomainOther},
		{name: "svg asset", path: "assets/logo.svg", want: DomainOther},
		{name: "xml file", path: "data/feed.xml", want: DomainOther},
		{name: "csv file", path: "data/export.csv", want: DomainOther},
		{name: "makefile2 not exact", path: "Makefile2", want: DomainOther},
		{name: "tar gz archive", path: "dist/release.tar.gz", want: DomainOther},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyFileDomain(tc.path, tc.isBinary)
			if got != tc.want {
				t.Errorf("ClassifyFileDomain(%q, %v) = %q, want %q", tc.path, tc.isBinary, got, tc.want)
			}
		})
	}
}

func TestBuildReleaseSummary(t *testing.T) {
	wantOrder := []DomainCategory{
		DomainCode,
		DomainTest,
		DomainConfig,
		DomainDocs,
		DomainOther,
	}

	assertEmptySummary := func(t *testing.T, s ReleaseSummary) {
		t.Helper()
		if s.TotalFiles != 0 || s.TotalAdded != 0 || s.TotalDeleted != 0 || s.Net != 0 {
			t.Errorf("totals = (%d, %d, %d, %d), want all 0", s.TotalFiles, s.TotalAdded, s.TotalDeleted, s.Net)
		}
		if s.Status != (StatusBreakdown{}) {
			t.Errorf("Status = %+v, want zero", s.Status)
		}
		if len(s.TopDirs) != 0 {
			t.Errorf("TopDirs = %+v, want empty", s.TopDirs)
		}
		if len(s.Domains) != len(wantOrder) {
			t.Fatalf("len(Domains) = %d, want %d", len(s.Domains), len(wantOrder))
		}
		for i, cat := range wantOrder {
			ds := s.Domains[i]
			if ds.Category != cat || ds.Files != 0 || ds.Changes != 0 || ds.FilePercent != 0 || ds.ChangePercent != 0 {
				t.Errorf("Domains[%d] = %+v, want zero %q", i, ds, cat)
			}
		}
	}

	t.Run("nil report", func(t *testing.T) {
		assertEmptySummary(t, BuildReleaseSummary(nil))
	})

	t.Run("nil root", func(t *testing.T) {
		assertEmptySummary(t, BuildReleaseSummary(&TreeReport{Target: "."}))
	})

	t.Run("empty tree with nil child", func(t *testing.T) {
		report := &TreeReport{
			Target: ".",
			Root: &TreeNode{
				Name:     ".",
				Path:     ".",
				IsDir:    true,
				Children: []*TreeNode{nil},
			},
		}
		assertEmptySummary(t, BuildReleaseSummary(report))
	})

	t.Run("dedup_status_domains_and_rounding", func(t *testing.T) {
		dupLeaf := &TreeNode{
			Name:    "main.go",
			Path:    "./pkg/main.go",
			IsDir:   false,
			Added:   999,
			Deleted: 999,
			Status:  FileStatusDeleted,
		}
		report := &TreeReport{
			Target: "repo",
			Root: &TreeNode{
				Name:  ".",
				Path:  ".",
				IsDir: true,
				Children: []*TreeNode{
					{
						Name:    "pkg/",
						Path:    "pkg/",
						IsDir:   true,
						Files:   3,
						Added:   2,
						Deleted: 1,
						Children: []*TreeNode{
							{Name: "main.go", Path: "pkg/main.go", Added: 1, Deleted: 0, Status: FileStatusAdded},
							dupLeaf, // normalized key matches pkg/main.go -> must be deduped
							{Name: "main_test.go", Path: "pkg/main_test.go", Added: 1, Deleted: 0, Status: FileStatusModified},
							{Name: "old.bin", Path: "pkg/old.bin", Added: 0, Deleted: 1, Status: FileStatusDeleted, IsBinary: true},
							nil,
						},
					},
					{
						Name:    "go.mod",
						Path:    "go.mod",
						IsDir:   false,
						Added:   0,
						Deleted: 0,
						Status:  FileStatusUnknown,
					},
					{
						Name:     "README.md",
						Path:     "README.md",
						IsDir:    false,
						Added:    0,
						Deleted:  0,
						Status:   FileStatusAdded,
						IsBinary: true, // Binary overrides Docs -> Other, and increments both Added and Binary.
					},
					{
						Name:    "",
						Path:    "",
						IsDir:   false,
						Added:   0,
						Deleted: 0,
						Status:  FileChangeStatus("custom"), // falls into Unknown bucket
					},
					{
						Name:    "",
						Path:    "",
						IsDir:   false,
						Added:   50,
						Deleted: 50,
						Status:  FileStatusModified, // duplicate empty key -> must be deduped
					},
				},
			},
		}

		got := BuildReleaseSummary(report)
		if got.TotalFiles != 6 {
			t.Fatalf("TotalFiles = %d, want 6", got.TotalFiles)
		}
		if got.TotalAdded != 2 || got.TotalDeleted != 1 || got.Net != 1 {
			t.Fatalf("totals = (+%d / -%d, Net=%d), want (+2 / -1, Net=1)", got.TotalAdded, got.TotalDeleted, got.Net)
		}
		wantStatus := StatusBreakdown{
			Added:    2, // pkg/main.go, README.md
			Modified: 1, // pkg/main_test.go
			Deleted:  1, // pkg/old.bin
			Unknown:  2, // go.mod, ""
			Binary:   2, // pkg/old.bin, README.md
		}
		if got.Status != wantStatus {
			t.Errorf("Status = %+v, want %+v", got.Status, wantStatus)
		}

		wantCats := make([]DomainCategory, len(got.Domains))
		for i, d := range got.Domains {
			wantCats[i] = d.Category
		}
		if !reflect.DeepEqual(wantCats, wantOrder) {
			t.Fatalf("domain order = %v, want %v", wantCats, wantOrder)
		}

		// Domain expectations:
		// Code: 1 file (16.7%), 1 change (33.3%)
		// Test: 1 file (16.7%), 1 change (33.3%)
		// Config: 1 file (16.7%), 0 changes (0%)
		// Docs: 0 files (0%), 0 changes (0%)
		// Other: 3 files (50%), 1 change (33.3%)
		wantDomains := []DomainStat{
			{Category: DomainCode, Files: 1, Added: 1, Deleted: 0, Changes: 1, FilePercent: 16.7, ChangePercent: 33.3},
			{Category: DomainTest, Files: 1, Added: 1, Deleted: 0, Changes: 1, FilePercent: 16.7, ChangePercent: 33.3},
			{Category: DomainConfig, Files: 1, Added: 0, Deleted: 0, Changes: 0, FilePercent: 16.7, ChangePercent: 0},
			{Category: DomainDocs, Files: 0, Added: 0, Deleted: 0, Changes: 0, FilePercent: 0, ChangePercent: 0},
			{Category: DomainOther, Files: 3, Added: 0, Deleted: 1, Changes: 1, FilePercent: 50, ChangePercent: 33.3},
		}
		if !reflect.DeepEqual(got.Domains, wantDomains) {
			t.Errorf("Domains = %+v, want %+v", got.Domains, wantDomains)
		}
	})

	t.Run("zero_changes_safe_percentages", func(t *testing.T) {
		report := &TreeReport{
			Target: ".",
			Root: &TreeNode{
				Name:  ".",
				Path:  ".",
				IsDir: true,
				Children: []*TreeNode{
					{Name: "a.go", Path: "a.go", Added: 0, Deleted: 0, Status: FileStatusModified, IsBinary: true},
					{Name: "b.go", Path: "b.go", Added: 0, Deleted: 0, Status: FileStatusAdded},
				},
			},
		}
		got := BuildReleaseSummary(report)
		if got.TotalFiles != 2 || got.TotalAdded != 0 || got.TotalDeleted != 0 || got.Net != 0 {
			t.Fatalf("unexpected totals: %+v", got)
		}
		if got.Domains[0].FilePercent != 50 || got.Domains[0].ChangePercent != 0 {
			t.Errorf("Code domain = %+v, want FilePercent=50 ChangePercent=0", got.Domains[0])
		}
		if got.Domains[4].FilePercent != 50 || got.Domains[4].ChangePercent != 0 {
			t.Errorf("Other domain = %+v, want FilePercent=50 ChangePercent=0", got.Domains[4])
		}
		if len(got.TopDirs) != 1 || got.TopDirs[0].Path != "(root files)" || got.TopDirs[0].Percent != 0 {
			t.Errorf("TopDirs = %+v, want single (root files) with 0%%", got.TopDirs)
		}
	})

	t.Run("top_dirs_sort_tiebreak_root_grouping_and_cap_5", func(t *testing.T) {
		// Total changes across leaf files: 100 + 80 + 50 + 50 + 50 + 30 + (10 + 10) = 380.
		report := &TreeReport{
			Target: ".",
			Root: &TreeNode{
				Name:  ".",
				Path:  ".",
				IsDir: true,
				Children: []*TreeNode{
					nil,
					{
						Name: "zeta/", Path: "zeta/", IsDir: true, Files: 2, Added: 60, Deleted: 40,
						Children: []*TreeNode{{Name: "z.go", Path: "zeta/z.go", Added: 60, Deleted: 40}},
					},
					{
						Name: "alpha/", Path: "alpha/", IsDir: true, Files: 1, Added: 80, Deleted: 0,
						Children: []*TreeNode{{Name: "a.go", Path: "alpha/a.go", Added: 80}},
					},
					// Tie on Changes=50: Files desc puts tie_more_files first.
					{
						Name: "tie_b/", Path: "tie_b/", IsDir: true, Files: 2, Added: 25, Deleted: 25,
						Children: []*TreeNode{{Name: "b.go", Path: "tie_b/b.go", Added: 25, Deleted: 25}},
					},
					// Tie on Changes=50 and Files=2: Path asc puts tie_a before tie_b.
					{
						Name: "tie_a/", Path: "tie_a/", IsDir: true, Files: 2, Added: 30, Deleted: 20,
						Children: []*TreeNode{{Name: "a.go", Path: "tie_a/a.go", Added: 30, Deleted: 20}},
					},
					// Tie on Changes=50, fewer Files=1 -> comes after tie_a and tie_b.
					{
						Name: "tie_few/", Path: "tie_few/", IsDir: true, Files: 1, Added: 50, Deleted: 0,
						Children: []*TreeNode{{Name: "f.go", Path: "tie_few/f.go", Added: 50}},
					},
					// 6th dir -> capped out.
					{
						Name: "small/", Path: "small/", IsDir: true, Files: 1, Added: 30, Deleted: 0,
						Children: []*TreeNode{{Name: "s.go", Path: "small/s.go", Added: 30}},
					},
					// Root files total 20 -> capped out here (checked separately when large).
					{Name: "README.md", Path: "README.md", Added: 10, Deleted: 0},
					{Name: "go.mod", Path: "go.mod", Added: 5, Deleted: 5},
				},
			},
		}

		got := BuildReleaseSummary(report)
		if len(got.TopDirs) != 5 {
			t.Fatalf("len(TopDirs) = %d, want 5", len(got.TopDirs))
		}
		wantPaths := []string{"zeta/", "alpha/", "tie_a/", "tie_b/", "tie_few/"}
		gotPaths := make([]string, len(got.TopDirs))
		for i, td := range got.TopDirs {
			gotPaths[i] = td.Path
		}
		if !reflect.DeepEqual(gotPaths, wantPaths) {
			t.Errorf("TopDirs paths = %v, want %v (full: %+v)", gotPaths, wantPaths, got.TopDirs)
		}
		// Verify percent for zeta/: 100 / 380 = 26.3%
		if got.TopDirs[0].Percent != 26.3 || got.TopDirs[0].Changes != 100 || got.TopDirs[0].Files != 2 {
			t.Errorf("TopDirs[0] = %+v, want Changes=100 Files=2 Percent=26.3", got.TopDirs[0])
		}

		// When root files have the largest changes, "(root files)" is grouped and ranked first.
		reportRootTop := &TreeReport{
			Target: ".",
			Root: &TreeNode{
				Name:  ".",
				Path:  ".",
				IsDir: true,
				Children: []*TreeNode{
					{Name: "r1.go", Path: "r1.go", Added: 40, Deleted: 10},
					{Name: "r2.md", Path: "r2.md", Added: 20, Deleted: 5},
					{
						Name: "pkg/", Path: "pkg/", IsDir: true, Files: 1, Added: 25, Deleted: 0,
						Children: []*TreeNode{{Name: "p.go", Path: "pkg/p.go", Added: 25}},
					},
				},
			},
		}
		gotRootTop := BuildReleaseSummary(reportRootTop)
		if len(gotRootTop.TopDirs) != 2 {
			t.Fatalf("len(TopDirs) = %d, want 2", len(gotRootTop.TopDirs))
		}
		wantRoot := TopDirStat{Path: "(root files)", Files: 2, Added: 60, Deleted: 15, Changes: 75, Percent: 75}
		if gotRootTop.TopDirs[0] != wantRoot {
			t.Errorf("TopDirs[0] = %+v, want %+v", gotRootTop.TopDirs[0], wantRoot)
		}
		if gotRootTop.TopDirs[1].Path != "pkg/" || gotRootTop.TopDirs[1].Percent != 25 {
			t.Errorf("TopDirs[1] = %+v, want pkg/ 25%%", gotRootTop.TopDirs[1])
		}
	})
}
