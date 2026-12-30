package cmd

import (
	"context"
	"os"

	"github.com/mattn/go-isatty"
	"github.com/sakurahilljp/git-dirstat/pkg/aggregator"
	"github.com/sakurahilljp/git-dirstat/pkg/gitutil"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
	"github.com/sakurahilljp/git-dirstat/pkg/tui"
	"github.com/spf13/cobra"
)

// NewTUICommand creates the 'tui' subcommand.
func NewTUICommand() *cobra.Command {
	var targetFlag string
	var depthFlag int
	var sortFlag string
	var reverseFlag bool
	var noColorFlag bool
	var percentFlag bool
	var graphFlag bool
	var statFlag bool
	var ignoreWhitespaceFlag bool

	tuiCmd := &cobra.Command{
		Use:           "tui [OPTIONS] [<commit> [<commit>] | <commit>..<commit> | <commit>...<commit>] [-- <target-path>]",
		Short:         "Launch interactive terminal UI to explore directory hierarchy",
		Long:          `tui launches an interactive terminal user interface to explore and drill down the directory diff tree.`,
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return RunInteractiveTUI(cmd, args)
		},
	}

	tuiCmd.Flags().StringVarP(&targetFlag, "target", "t", ".", "Base directory path to scope aggregation (CWD-relative)")
	tuiCmd.Flags().IntVarP(&depthFlag, "depth", "d", 1, "Directory tree depth relative to target path")
	tuiCmd.Flags().StringVarP(&sortFlag, "sort", "s", "added", "Sort field: files, added, deleted, net, path, percent")
	tuiCmd.Flags().BoolVarP(&reverseFlag, "reverse", "r", false, "Sort in ascending order (default: descending)")
	tuiCmd.Flags().StringArrayP("exclude", "e", []string{}, "File/path patterns to exclude (.gitignore syntax)")
	tuiCmd.Flags().StringArray("exclude-from", []string{}, "File containing .gitignore-compatible patterns to exclude (one per line)")
	tuiCmd.Flags().BoolVar(&noColorFlag, "no-color", false, "Suppress ANSI color escapes")
	tuiCmd.Flags().BoolVar(&percentFlag, "percent", false, "Show change percentage column")
	tuiCmd.Flags().BoolVar(&graphFlag, "graph", false, "Show inline change bar graph")
	tuiCmd.Flags().BoolVar(&statFlag, "stat", false, "Show both percentage and inline bar graph")
	tuiCmd.Flags().BoolVarP(&ignoreWhitespaceFlag, "ignore-all-space", "w", false, "Ignore whitespace changes when diffing lines (equivalent to git diff -w)")

	setFlagErrorFunc(tuiCmd)

	return tuiCmd
}

// RunInteractiveTUI parses config and runs the interactive TUI.
func RunInteractiveTUI(cmd *cobra.Command, args []string) error {
	ctx, err := prepareInteractiveTUI(cmd)
	if err != nil {
		return err
	}

	cfg, err := ParseAndValidate(cmd, args)
	if err != nil {
		return err
	}

	return runInteractiveTUIWithContext(ctx, cmd, cfg)
}

func runInteractiveTUI(cmd *cobra.Command, cfg *model.Config) error {
	ctx, err := prepareInteractiveTUI(cmd)
	if err != nil {
		return err
	}

	return runInteractiveTUIWithContext(ctx, cmd, cfg)
}

func prepareInteractiveTUI(cmd *cobra.Command) (context.Context, error) {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Verify terminal environment
	if !isatty.IsTerminal(os.Stdin.Fd()) && !isatty.IsCygwinTerminal(os.Stdin.Fd()) {
		return nil, model.NewInputError("cannot run interactive TUI in non-terminal environment")
	}

	return ctx, nil
}

func runInteractiveTUIWithContext(ctx context.Context, cmd *cobra.Command, cfg *model.Config) error {
	cwd, err := os.Getwd()
	if err != nil {
		return model.NewRuntimeError("failed to get current working directory: %w", err)
	}

	repoCtx, err := gitutil.OpenRepository(ctx, cwd)
	if err != nil {
		return err
	}

	if repoCtx.HasWorkTree {
		cfg.Exclude, err = resolveExcludePatterns(cmd, repoCtx.RepoRoot, cfg.Exclude)
		if err != nil {
			return err
		}
	}

	resolved, err := gitutil.ResolveCommits(ctx, repoCtx, cfg.CommitOpts)
	if err != nil {
		return err
	}

	treeAgg, err := aggregator.NewTreeAggregator(aggregator.AggregatorOptions{
		RepoRoot:   repoCtx.RepoRoot,
		Cwd:        cwd,
		TargetPath: cfg.TargetPath,
		Depth:      cfg.Depth,
		Sort:       cfg.Sort,
		Reverse:    cfg.Reverse,
		Exclude:    cfg.Exclude,
	})
	if err != nil {
		return err
	}

	pathFilter := treeAgg.PathFilter()
	diffOpts := gitutil.DiffOptions{
		PathFilter:       pathFilter,
		IgnoreWhitespace: cfg.IgnoreWhitespace,
	}

	if resolved.IsWorkingTree {
		err = gitutil.DiffWorkingTreeStream(ctx, repoCtx, resolved.HeadHash, diffOpts, treeAgg.Consume)
	} else {
		err = gitutil.DiffCommitsStream(ctx, repoCtx, resolved.FromHash, resolved.ToHash, diffOpts, treeAgg.Consume)
	}
	if err != nil {
		return err
	}

	report, err := treeAgg.Result()
	if err != nil {
		return err
	}

	rangeLabel := gitutil.FormatComparisonRange(ctx, repoCtx, cfg.CommitOpts, resolved)
	if err := ctx.Err(); err != nil {
		return err
	}

	diffProvider, err := gitutil.NewFileDiffProvider(resolved, repoCtx, gitutil.FileDiffOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = diffProvider.Close() }()

	blameProvider, err := gitutil.NewFileBlameProvider(resolved, repoCtx, gitutil.FileBlameOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = blameProvider.Close() }()

	logProvider, err := gitutil.NewFileLogProvider(resolved, repoCtx, gitutil.FileLogOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = logProvider.Close() }()

	fileChanges := collectTreeFileChanges(report.Root)
	riskProvider, err := gitutil.NewRiskProvider(resolved, repoCtx, gitutil.RiskOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = riskProvider.Close() }()
	riskLoader := func(ctx context.Context) (model.RiskReport, error) {
		return riskProvider.LoadContext(ctx, fileChanges)
	}

	signalProvider, err := gitutil.NewSignalProvider(resolved, repoCtx, gitutil.SignalOptions{
		PathFilter:       pathFilter,
		IgnoreWhitespace: cfg.IgnoreWhitespace,
	})
	if err != nil {
		return err
	}
	defer func() { _ = signalProvider.Close() }()

	commitDiffProvider, err := gitutil.NewCommitDiffProvider(repoCtx, gitutil.CommitDiffOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = commitDiffProvider.Close() }()

	return tui.Run(ctx, report, tui.Options{
		ShowPercent:      cfg.ShowPercent,
		ShowGraph:        cfg.ShowGraph,
		NoColor:          cfg.NoColor,
		SortField:        cfg.Sort,
		Reverse:          cfg.Reverse,
		IgnoreWhitespace: cfg.IgnoreWhitespace,
		DiffLoader:       diffProvider.LoadContext,
		BlameLoader:      blameProvider.LoadContext,
		CommitLoader:     blameProvider.LoadCommitContext,
		LogLoader:        logProvider.LoadContext,
		CommitListLoader: func(ctx context.Context, skip, maxEntries int) (model.PathLog, error) {
			return logProvider.LoadPageContext(ctx, ".", true, true, skip, maxEntries)
		},
		LogRangeLabel:     logProvider.RangeLabel(),
		RangeLabel:        rangeLabel,
		RiskLoader:        riskLoader,
		SignalLoader:      signalProvider.LoadContext,
		CommitFilesLoader: commitDiffProvider.LoadCommitFilesContext,
		CommitPatchLoader: commitDiffProvider.LoadCommitFilePatchWithOptionsContext,
	})
}

func collectTreeFileChanges(root *model.TreeNode) map[string]int {
	changes := make(map[string]int)
	var walk func(n *model.TreeNode)
	walk = func(n *model.TreeNode) {
		if n == nil {
			return
		}
		if !n.IsDir {
			if p := model.NormalizeRiskFilePath(n.Path); p != "" {
				changes[p] = n.Added + n.Deleted
			}
			return
		}
		for _, child := range n.Children {
			walk(child)
		}
	}
	walk(root)
	return changes
}
