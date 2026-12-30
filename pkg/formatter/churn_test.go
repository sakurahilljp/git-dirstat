package formatter

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func sampleChurnReport() *model.ChurnReport {
	return &model.ChurnReport{
		Target: ".",
		Depth:  1,
		Summary: model.ChurnSummary{
			TotalCommits: 10,
			TotalFiles:   5,
			TotalAdded:   100,
			TotalDeleted: 20,
			TotalChurn:   120,
		},
		Entries: []model.ChurnEntry{
			{
				Path:    "pkg/",
				IsRoot:  false,
				Commits: 8,
				Files:   3,
				Added:   80,
				Deleted: 15,
				Churn:   95,
				Percent: 79.2,
			},
			{
				Path:    "cmd/",
				IsRoot:  false,
				Commits: 4,
				Files:   2,
				Added:   20,
				Deleted: 5,
				Churn:   25,
				Percent: 20.8,
			},
		},
	}
}

func TestChurnTableFormatter(t *testing.T) {
	rep := sampleChurnReport()
	f := NewChurnTableFormatter(true, true, true)
	var buf bytes.Buffer
	err := f.FormatChurn(&buf, rep)
	if err != nil {
		t.Fatalf("FormatChurn failed: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "Directory") || !strings.Contains(out, "Commits") || !strings.Contains(out, "Churn") {
		t.Errorf("output missing expected headers: %s", out)
	}
	if !strings.Contains(out, "pkg/") || !strings.Contains(out, "cmd/") {
		t.Errorf("output missing directory rows: %s", out)
	}
	if !strings.Contains(out, "TOTAL") {
		t.Errorf("output missing TOTAL row: %s", out)
	}
}

func TestChurnMarkdownFormatter(t *testing.T) {
	rep := sampleChurnReport()
	f := NewChurnMarkdownFormatterWithOptions(true, true)
	var buf bytes.Buffer
	err := f.FormatChurn(&buf, rep)
	if err != nil {
		t.Fatalf("FormatChurn failed: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "| Directory | Commits | Files | Added | Deleted | Churn | Percent | Graph |") {
		t.Errorf("markdown header mismatch: %s", out)
	}
	if !strings.Contains(out, "`pkg/`") {
		t.Errorf("markdown row missing pkg/: %s", out)
	}
}

func TestChurnJSONFormatter(t *testing.T) {
	rep := sampleChurnReport()
	f := NewChurnJSONFormatter()
	var buf bytes.Buffer
	err := f.FormatChurn(&buf, rep)
	if err != nil {
		t.Fatalf("FormatChurn failed: %v", err)
	}

	var parsed model.ChurnReport
	err = json.Unmarshal(buf.Bytes(), &parsed)
	if err != nil {
		t.Fatalf("failed to parse JSON output: %v", err)
	}
	if parsed.Summary.TotalCommits != 10 {
		t.Errorf("expected 10 commits, got %d", parsed.Summary.TotalCommits)
	}
}

func TestChurnDelimitedFormatter(t *testing.T) {
	rep := sampleChurnReport()
	csvFmt := NewChurnCSVFormatterWithPercent(true)
	var buf bytes.Buffer
	err := csvFmt.FormatChurn(&buf, rep)
	if err != nil {
		t.Fatalf("FormatChurn CSV failed: %v", err)
	}

	csvOut := buf.String()
	if !strings.Contains(csvOut, "path,commits,files,added,deleted,churn,percent") {
		t.Errorf("unexpected CSV header: %s", csvOut)
	}

	tsvFmt := NewChurnTSVFormatterWithPercent(false)
	buf.Reset()
	err = tsvFmt.FormatChurn(&buf, rep)
	if err != nil {
		t.Fatalf("FormatChurn TSV failed: %v", err)
	}

	tsvOut := buf.String()
	if !strings.Contains(tsvOut, "path\tcommits\tfiles\tadded\tdeleted\tchurn") {
		t.Errorf("unexpected TSV header: %s", tsvOut)
	}
}

type failOnWrite struct {
	failAt int
	calls  int
	err    error
}

func (f *failOnWrite) Write(p []byte) (int, error) {
	f.calls++
	if f.calls == f.failAt {
		return 0, f.err
	}
	return len(p), nil
}

func TestChurnFormatters_TotalPercentEdgeCases(t *testing.T) {
	cases := []struct {
		name         string
		summary      model.ChurnSummary
		wantTable    string
		notWantTable string
		wantMarkdown string
		notWantMD    string
	}{
		{
			name:         "empty report outputs 0.0%",
			summary:      model.ChurnSummary{TotalCommits: 0, TotalChurn: 0},
			wantTable:    "  0.0% ",
			notWantTable: "100.0%",
			wantMarkdown: "| **0.0%** |",
			notWantMD:    "| **100.0%** |",
		},
		{
			name:         "binary-only report outputs 100.0%",
			summary:      model.ChurnSummary{TotalCommits: 2, TotalFiles: 1, TotalChurn: 0},
			wantTable:    " 100.0% ",
			notWantTable: "  0.0% ",
			wantMarkdown: "| **100.0%** |",
			notWantMD:    "| **0.0%** |",
		},
		{
			name:         "non-empty report outputs 100.0%",
			summary:      model.ChurnSummary{TotalCommits: 3, TotalFiles: 2, TotalAdded: 10, TotalDeleted: 5, TotalChurn: 15},
			wantTable:    " 100.0% ",
			notWantTable: "  0.0% ",
			wantMarkdown: "| **100.0%** |",
			notWantMD:    "| **0.0%** |",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := &model.ChurnReport{
				Target:  ".",
				Depth:   1,
				Summary: tc.summary,
				Entries: []model.ChurnEntry{},
			}

			var tableBuf bytes.Buffer
			tf := NewChurnTableFormatter(true, true, true)
			if err := tf.FormatChurn(&tableBuf, rep); err != nil {
				t.Fatalf("ChurnTableFormatter failed: %v", err)
			}
			tableOut := tableBuf.String()
			if !strings.Contains(tableOut, tc.wantTable) || strings.Contains(tableOut, tc.notWantTable) {
				t.Errorf("table output = %q, want %q and not %q", tableOut, tc.wantTable, tc.notWantTable)
			}

			var mdBuf bytes.Buffer
			mf := NewChurnMarkdownFormatterWithOptions(true, true)
			if err := mf.FormatChurn(&mdBuf, rep); err != nil {
				t.Fatalf("ChurnMarkdownFormatter failed: %v", err)
			}
			mdOut := mdBuf.String()
			if !strings.Contains(mdOut, tc.wantMarkdown) || strings.Contains(mdOut, tc.notWantMD) {
				t.Errorf("markdown output = %q, want %q and not %q", mdOut, tc.wantMarkdown, tc.notWantMD)
			}
		})
	}
}

func TestChurnMarkdownFormatter_PathEscaping(t *testing.T) {
	rep := &model.ChurnReport{
		Target: ".",
		Depth:  1,
		Summary: model.ChurnSummary{
			TotalCommits: 2,
			TotalFiles:   3,
			TotalAdded:   6,
			TotalDeleted: 2,
			TotalChurn:   8,
		},
		Entries: []model.ChurnEntry{
			{Path: "src/`bad_dir`/", Commits: 1, Files: 1, Added: 2, Deleted: 1, Churn: 3, Percent: 37.5},
			{Path: "src/a|b/", Commits: 1, Files: 1, Added: 2, Deleted: 0, Churn: 2, Percent: 25.0},
			{Path: "src/`x|y`/", Commits: 1, Files: 1, Added: 2, Deleted: 1, Churn: 3, Percent: 37.5},
		},
	}

	var buf bytes.Buffer
	mf := NewChurnMarkdownFormatterWithOptions(true, false)
	if err := mf.FormatChurn(&buf, rep); err != nil {
		t.Fatalf("FormatChurn failed: %v", err)
	}

	out := buf.String()
	if strings.Contains(out, "```") {
		t.Errorf("unexpected triple backticks in output: %s", out)
	}
	if !strings.Contains(out, "| `src/bad_dir/` |") {
		t.Errorf("expected backticks stripped from path cell, got: %s", out)
	}
	if !strings.Contains(out, "| `src/a\\|b/` |") {
		t.Errorf("expected pipe escaped in path cell, got: %s", out)
	}
	if !strings.Contains(out, "| `src/x\\|y/` |") {
		t.Errorf("expected backticks stripped and pipe escaped in path cell, got: %s", out)
	}
}

func TestChurnFormatters_WriteError(t *testing.T) {
	rep := sampleChurnReport()
	tf := NewChurnTableFormatter(true, true, true)
	mf := NewChurnMarkdownFormatterWithOptions(true, true)

	if err := tf.FormatChurn(&errWriter{}, rep); err == nil {
		t.Error("ChurnTableFormatter: expected error from errWriter, got nil")
	}
	if err := mf.FormatChurn(&errWriter{}, rep); err == nil {
		t.Error("ChurnMarkdownFormatter: expected error from errWriter, got nil")
	}

	sentinel := errors.New("write boom")
	t.Run("churn table propagates error on every write", func(t *testing.T) {
		// header, top sep, 2 data rows, bottom sep, total row = 6 writes
		for failAt := 1; failAt <= 6; failAt++ {
			w := &failOnWrite{failAt: failAt, err: sentinel}
			if err := tf.FormatChurn(w, rep); !errors.Is(err, sentinel) {
				t.Errorf("failAt=%d: got err=%v, want %v", failAt, err, sentinel)
			}
		}
	})
	t.Run("churn markdown propagates error on every write", func(t *testing.T) {
		// header, alignment, 2 data rows, total row = 5 writes
		for failAt := 1; failAt <= 5; failAt++ {
			w := &failOnWrite{failAt: failAt, err: sentinel}
			if err := mf.FormatChurn(w, rep); !errors.Is(err, sentinel) {
				t.Errorf("failAt=%d: got err=%v, want %v", failAt, err, sentinel)
			}
		}
	})
}

func TestChurnTableFormatter_MultibyteAlignmentAndMinGraphWidth(t *testing.T) {
	rep := &model.ChurnReport{
		Target: ".",
		Depth:  1,
		Summary: model.ChurnSummary{
			TotalCommits: 3,
			TotalFiles:   3,
			TotalAdded:   30,
			TotalDeleted: 10,
			TotalChurn:   40,
		},
		Entries: []model.ChurnEntry{
			{Path: "日本語ディレクトリ/", Commits: 1, Files: 1, Added: 10, Deleted: 0, Churn: 10, Percent: 25.0},
			{Path: "café/", Commits: 1, Files: 1, Added: 10, Deleted: 5, Churn: 15, Percent: 37.5},
			{Path: "日本語/", Commits: 1, Files: 1, Added: 10, Deleted: 5, Churn: 15, Percent: 37.5},
		},
	}

	tf := NewChurnTableFormatter(true, true, true)
	tf.MaxGraphLen = 1

	var buf bytes.Buffer
	if err := tf.FormatChurn(&buf, rep); err != nil {
		t.Fatalf("FormatChurn failed: %v", err)
	}

	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	// header, sep, 3 rows, sep, total = 7 lines
	if len(lines) != 7 {
		t.Fatalf("expected 7 lines, got %d:\n%s", len(lines), buf.String())
	}

	header := lines[0]
	sepTop := lines[1]
	sepBottom := lines[5]
	headerRunes := utf8.RuneCountInString(header)
	if len(sepTop) != headerRunes || len(sepBottom) != headerRunes {
		t.Errorf("separator width mismatch with MaxGraphLen=1: header=%d sepTop=%d sepBottom=%d\n%s",
			headerRunes, len(sepTop), len(sepBottom), buf.String())
	}

	// Compare rune column position where the right-aligned Commits value ends across header, rows, and TOTAL.
	commitsByteIdx := strings.Index(header, "Commits")
	wantDirFieldEnd := utf8.RuneCountInString(header[:commitsByteIdx])
	wantCommitsEnd := wantDirFieldEnd + len("Commits")
	for _, idx := range []int{2, 3, 4, 6} {
		line := lines[idx]
		firstSpaceAfterDir := strings.Index(line, " ")
		trimmedRest := strings.TrimLeft(line[firstSpaceAfterDir:], " ")
		secondColStart := len(line) - len(trimmedRest)
		secondColEnd := secondColStart + strings.Index(line[secondColStart:], " ")
		gotRuneEnd := utf8.RuneCountInString(line[:secondColEnd])
		if gotRuneEnd != wantCommitsEnd {
			t.Errorf("line %d (%q): Commits column ends at rune %d, want %d\n%s",
				idx, line, gotRuneEnd, wantCommitsEnd, buf.String())
		}
		if gotDirStartPad := utf8.RuneCountInString(line[:firstSpaceAfterDir]); gotDirStartPad > wantDirFieldEnd-1 {
			t.Errorf("line %d (%q): directory rune length %d exceeds dirWidth %d\n%s",
				idx, line, gotDirStartPad, wantDirFieldEnd-1, buf.String())
		}
	}
}
