package cmd

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestCollectTreeFileChanges(t *testing.T) {
	t.Run("nil_root", func(t *testing.T) {
		got := collectTreeFileChanges(nil)
		if got == nil || len(got) != 0 {
			t.Errorf("collectTreeFileChanges(nil) = %#v, want empty non-nil map", got)
		}
	})

	t.Run("nested_tree_and_normalization", func(t *testing.T) {
		root := &model.TreeNode{
			Name:  ".",
			Path:  ".",
			IsDir: true,
			Children: []*model.TreeNode{
				nil,
				{
					Name:    "README.md",
					Path:    "/README.md",
					IsDir:   false,
					Added:   12,
					Deleted: 3,
				},
				{
					Name:    "empty-path",
					Path:    "/",
					IsDir:   false,
					Added:   5,
					Deleted: 5,
				},
				{
					Name:    "pkg/",
					Path:    "pkg/",
					IsDir:   true,
					Added:   100,
					Deleted: 20,
					Children: []*model.TreeNode{
						{
							Name:    "sub/",
							Path:    "pkg/sub/",
							IsDir:   true,
							Added:   7,
							Deleted: 2,
							Children: []*model.TreeNode{
								{
									Name:    "a.go",
									Path:    "pkg/sub/a.go",
									IsDir:   false,
									Added:   7,
									Deleted: 2,
								},
							},
						},
						{
							Name:    "zero.go",
							Path:    "pkg/zero.go",
							IsDir:   false,
							Added:   0,
							Deleted: 0,
						},
					},
				},
			},
		}

		got := collectTreeFileChanges(root)
		want := map[string]int{
			"README.md":    15,
			"pkg/sub/a.go": 9,
			"pkg/zero.go":  0,
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("collectTreeFileChanges() = %v, want %v", got, want)
		}
	})

	t.Run("edge_paths_and_duplicates", func(t *testing.T) {
		root := &model.TreeNode{
			Name:  ".",
			Path:  ".",
			IsDir: true,
			Children: []*model.TreeNode{
				{Name: "a.go", Path: "./pkg/a.go", IsDir: false, Added: 4, Deleted: 1},
				{Name: "b.go", Path: "//pkg/b.go", IsDir: false, Added: 2, Deleted: 3},
				{Name: "d.go", Path: "./pkg//c/../d.go", IsDir: false, Added: 6, Deleted: 0},
				{Name: "dup1", Path: "pkg/dup.go", IsDir: false, Added: 3, Deleted: 2},
				{Name: "dup2", Path: "./pkg/dup.go", IsDir: false, Added: 10, Deleted: 1},
				{Name: "dup3", Path: "pkg/dup_shrink.go", IsDir: false, Added: 9, Deleted: 1},
				{Name: "dup4", Path: "//pkg/dup_shrink.go", IsDir: false, Added: 1, Deleted: 1},
				{Name: "empty", Path: "", IsDir: false, Added: 5, Deleted: 5},
				{Name: "spaces", Path: "   ", IsDir: false, Added: 5, Deleted: 5},
				{Name: "dot", Path: ".", IsDir: false, Added: 5, Deleted: 5},
				{Name: "dotslash", Path: "./", IsDir: false, Added: 5, Deleted: 5},
				{Name: "slashes", Path: "///", IsDir: false, Added: 5, Deleted: 5},
			},
		}

		got := collectTreeFileChanges(root)
		want := map[string]int{
			"pkg/a.go":          5,
			"pkg/b.go":          5,
			"pkg/d.go":          6,
			"pkg/dup.go":        11,
			"pkg/dup_shrink.go": 2,
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("collectTreeFileChanges() = %v, want %v", got, want)
		}
	})
}

func TestRunInteractiveTUI_CanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	root := NewRootCommand()
	root.SetArgs([]string{"tui"})
	err := root.ExecuteContext(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got err=%v, want context.Canceled", err)
	}
	var exitErr *model.ExitCodeError
	if errors.As(err, &exitErr) {
		t.Fatalf("expected raw context.Canceled, not ExitCodeError: %v", err)
	}
}
