package aggregator

import (
	"testing"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestTreeAggregator_PreservesStatusAndIsBinary(t *testing.T) {
	agg, err := NewTreeAggregator(AggregatorOptions{
		RepoRoot:   "/repo",
		Cwd:        "/repo",
		TargetPath: ".",
		Depth:      10,
		Sort:       model.SortPath,
	})
	if err != nil {
		t.Fatalf("NewTreeAggregator failed: %v", err)
	}

	inputs := []model.FileDiff{
		{Path: "README.md", Added: 5, Deleted: 1, Status: model.FileStatusModified},
		{Path: "NEW_ROOT.txt", Added: 3, Deleted: 0, Status: model.FileStatusAdded},
		{Path: "OLD_ROOT.txt", Added: 0, Deleted: 4, Status: model.FileStatusDeleted},
		{Path: "pkg/a/b/c/d/added.go", Added: 10, Deleted: 0, Status: model.FileStatusAdded},
		{Path: "pkg/a/b/c/d/deleted.go", Added: 0, Deleted: 7, Status: model.FileStatusDeleted},
		{Path: "pkg/a/unknown.go", Added: 2, Deleted: 1, Status: model.FileStatusUnknown},
		{Path: "assets/logo.png", Added: 0, Deleted: 0, IsBinary: true, Status: model.FileStatusAdded},
		{Path: "assets/icon.bin", Added: 0, Deleted: 0, IsBinary: true, Status: model.FileStatusModified},
		{Path: "assets/old.bin", Added: 0, Deleted: 0, IsBinary: true, Status: model.FileStatusDeleted},
		// Duplicate path entries: non-unknown status and IsBinary=true should be preserved.
		{Path: "dup/item.dat", Added: 1, Deleted: 0, IsBinary: false, Status: model.FileStatusAdded},
		{Path: "dup/item.dat", Added: 0, Deleted: 1, IsBinary: true, Status: model.FileStatusUnknown},
	}

	for _, d := range inputs {
		if err := agg.Consume(d); err != nil {
			t.Fatalf("Consume(%+v) failed: %v", d, err)
		}
	}

	report, err := agg.Result()
	if err != nil {
		t.Fatalf("Result failed: %v", err)
	}

	leaves := make(map[string]*model.TreeNode)
	var walk func(n *model.TreeNode)
	walk = func(n *model.TreeNode) {
		if n == nil {
			return
		}
		if n.IsDir {
			if n.Status != model.FileStatusUnknown {
				t.Errorf("directory %q expected empty status, got %q", n.Path, n.Status)
			}
			if n.IsBinary {
				t.Errorf("directory %q expected IsBinary=false", n.Path)
			}
			for _, fd := range n.FileDiffs {
				if fd.Path == "assets/logo.png" && (fd.Status != model.FileStatusAdded || !fd.IsBinary) {
					t.Errorf("dir FileDiff for assets/logo.png lost metadata: %+v", fd)
				}
			}
			for _, ch := range n.Children {
				walk(ch)
			}
			return
		}
		leaves[n.Path] = n
	}
	walk(report.Root)

	want := map[string]struct {
		status   model.FileChangeStatus
		isBinary bool
	}{
		"README.md":              {status: model.FileStatusModified, isBinary: false},
		"NEW_ROOT.txt":           {status: model.FileStatusAdded, isBinary: false},
		"OLD_ROOT.txt":           {status: model.FileStatusDeleted, isBinary: false},
		"pkg/a/b/c/d/added.go":   {status: model.FileStatusAdded, isBinary: false},
		"pkg/a/b/c/d/deleted.go": {status: model.FileStatusDeleted, isBinary: false},
		"pkg/a/unknown.go":       {status: model.FileStatusUnknown, isBinary: false},
		"assets/logo.png":        {status: model.FileStatusAdded, isBinary: true},
		"assets/icon.bin":        {status: model.FileStatusModified, isBinary: true},
		"assets/old.bin":         {status: model.FileStatusDeleted, isBinary: true},
		"dup/item.dat":           {status: model.FileStatusAdded, isBinary: true},
	}

	if len(leaves) != len(want) {
		t.Fatalf("expected %d leaves, got %d", len(want), len(leaves))
	}
	for p, w := range want {
		got, ok := leaves[p]
		if !ok {
			t.Errorf("missing leaf %q", p)
			continue
		}
		if got.Status != w.status || got.IsBinary != w.isBinary {
			t.Errorf("leaf %q got {Status:%q IsBinary:%v}, want {Status:%q IsBinary:%v}",
				p, got.Status, got.IsBinary, w.status, w.isBinary)
		}
	}
}
