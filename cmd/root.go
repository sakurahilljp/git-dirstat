package cmd

import (
	"context"
	"os"
	"runtime/debug"
	"strings"

	"github.com/sakurahilljp/git-dirstat/pkg/aggregator"
	"github.com/sakurahilljp/git-dirstat/pkg/formatter"
	"github.com/sakurahilljp/git-dirstat/pkg/gitutil"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
	"github.com/spf13/cobra"
)

const defaultVersion = "v0.0.0"

// Version can be overridden at link time via -ldflags; when empty or
// defaultVersion, resolveVersion falls back to Go build info.
var Version = defaultVersion

func currentBuildInfo() *debug.BuildInfo {
	if info, ok := debug.ReadBuildInfo(); ok {
		return info
	}
	return nil
}

// resolveVersion determines the displayed CLI version:
//  1. Explicit -ldflags value (trimmed; anything other than "" or defaultVersion).
//  2. Module version from BuildInfo (e.g. `go install pkg@latest`, `@vX.Y.Z`, or local VCS pseudo-versions on Go 1.24+).
//  3. VCS revision from BuildInfo settings when Main.Version is "(devel)" or "" (e.g. v0.0.0+608ca48[-dirty]).
//  4. defaultVersion ("v0.0.0").
func resolveVersion(base string, info *debug.BuildInfo) string {
	base = strings.TrimSpace(base)
	if base != "" && base != defaultVersion {
		return base
	}
	if info != nil {
		if v := strings.TrimSpace(info.Main.Version); v != "" && v != "(devel)" {
			return v
		}
		var revision string
		var modified bool
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				revision = strings.TrimSpace(setting.Value)
			case "vcs.modified":
				modified = setting.Value == "true"
			}
		}
		if revision != "" {
			if len(revision) > 7 {
				revision = revision[:7]
			}
			if modified {
				revision += "-dirty"
			}
			return defaultVersion + "+" + revision
		}
	}
	return defaultVersion
}

// NewRootCommand creates the root cobra command.
func NewRootCommand() *cobra.Command {
	var targetFlag string
	var depthFlag int
	var sortFlag string
	var reverseFlag bool
	var formatFlag string
	var noColorFlag bool
	var percentFlag bool
	var graphFlag bool
	var statFlag bool
	var treeFlag bool
	var interactiveFlag bool
	var ignoreWhitespaceFlag bool
	var minPercentFlag float64
	var minLinesFlag int

	rootCmd := &cobra.Command{
		Use:           "git-dirstat [OPTIONS] [<commit> [<commit>] | <commit>..<commit> | <commit>...<commit>] [-- <target-path>]",
		Short:         "git-dirstat aggregates git changes by directory",
		Long:          `git-dirstat inspects changes between commits or working tree in a Git repository and aggregates modifications by directory.`,
		Version:       resolveVersion(Version, currentBuildInfo()),
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			cfg, err := ParseAndValidate(cmd, args)
			if err != nil {
				return err
			}

			// If interactive mode requested, invoke TUI handler with the already-validated config.
			if cfg.Interactive {
				return runInteractiveTUI(cmd, cfg)
			}

			cwd, err := os.Getwd()
			if err != nil {
				return model.NewRuntimeError("failed to get current working directory: %w", err)
			}

			// 1. Open Git Repository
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

			// 2. Resolve commits
			resolved, err := gitutil.ResolveCommits(ctx, repoCtx, cfg.CommitOpts)
			if err != nil {
				return err
			}

			// 3. Tree output mode (--tree or -f tree)
			if cfg.Tree || cfg.Format == model.FormatTree {
				treeAgg, err := aggregator.NewTreeAggregator(aggregator.AggregatorOptions{
					RepoRoot:   repoCtx.RepoRoot,
					Cwd:        cwd,
					TargetPath: cfg.TargetPath,
					Depth:      cfg.Depth,
					Sort:       cfg.Sort,
					Reverse:    cfg.Reverse,
					Exclude:    cfg.Exclude,
					MinPercent: cfg.MinPercent,
					MinLines:   cfg.MinLines,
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

				if err := ctx.Err(); err != nil {
					return err
				}

				tf := formatter.NewTreeFormatterWithOptions(cfg.NoColor, cfg.ShowPercent, cfg.ShowGraph, cfg.Depth)
				return tf.Format(cmd.OutOrStdout(), report)
			}

			// 4. Setup Stream Aggregator & Pre-filter for flat reports
			agg, err := aggregator.NewStreamAggregator(aggregator.AggregatorOptions{
				RepoRoot:   repoCtx.RepoRoot,
				Cwd:        cwd,
				TargetPath: cfg.TargetPath,
				Depth:      cfg.Depth,
				Sort:       cfg.Sort,
				Reverse:    cfg.Reverse,
				Exclude:    cfg.Exclude,
				MinPercent: cfg.MinPercent,
				MinLines:   cfg.MinLines,
			})
			if err != nil {
				return err
			}

			pathFilter := agg.PathFilter()

			// 5. Stream Diff & Aggregate
			diffOpts := gitutil.DiffOptions{
				PathFilter:       pathFilter,
				IgnoreWhitespace: cfg.IgnoreWhitespace,
			}
			if resolved.IsWorkingTree {
				err = gitutil.DiffWorkingTreeStream(ctx, repoCtx, resolved.HeadHash, diffOpts, agg.Consume)
			} else {
				err = gitutil.DiffCommitsStream(ctx, repoCtx, resolved.FromHash, resolved.ToHash, diffOpts, agg.Consume)
			}
			if err != nil {
				return err
			}

			report, err := agg.Result()
			if err != nil {
				return err
			}

			if err := ctx.Err(); err != nil {
				return err
			}

			// 6. Format & Output
			var f formatter.Formatter
			switch cfg.Format {
			case model.FormatJSON:
				f = formatter.NewJSONFormatter()
			case model.FormatCSV:
				f = formatter.NewCSVFormatterWithPercent(cfg.ShowPercent)
			case model.FormatTSV:
				f = formatter.NewTSVFormatterWithPercent(cfg.ShowPercent)
			case model.FormatMarkdown:
				f = formatter.NewMarkdownFormatterWithOptions(cfg.ShowPercent, cfg.ShowGraph)
			case model.FormatTable:
				fallthrough
			default:
				f = formatter.NewTableFormatterWithOptions(cfg.NoColor, cfg.ShowPercent, cfg.ShowGraph)
			}

			return f.Format(cmd.OutOrStdout(), report)
		},
	}

	rootCmd.Flags().StringVarP(&targetFlag, "target", "t", ".", "Base directory path to scope aggregation (CWD-relative)")
	rootCmd.Flags().IntVarP(&depthFlag, "depth", "d", 1, "Directory tree depth relative to target path")
	rootCmd.Flags().StringVarP(&sortFlag, "sort", "s", "added", "Sort field: files, added, deleted, net, path, percent")
	rootCmd.Flags().BoolVarP(&reverseFlag, "reverse", "r", false, "Sort in ascending order (default: descending)")
	rootCmd.Flags().StringVarP(&formatFlag, "format", "f", "table", "Output format: table, json, csv, tsv, markdown, tree")
	rootCmd.Flags().StringArrayP("exclude", "e", []string{}, "File/path patterns to exclude (.gitignore syntax)")
	rootCmd.Flags().StringArray("exclude-from", []string{}, "File containing .gitignore-compatible patterns to exclude (one per line)")
	rootCmd.Flags().BoolVar(&noColorFlag, "no-color", false, "Suppress ANSI color escapes")
	rootCmd.Flags().BoolVar(&percentFlag, "percent", false, "Show change percentage column")
	rootCmd.Flags().BoolVar(&graphFlag, "graph", false, "Show inline change bar graph")
	rootCmd.Flags().BoolVar(&statFlag, "stat", false, "Show both percentage and inline bar graph")
	rootCmd.Flags().BoolVar(&treeFlag, "tree", false, "Output hierarchical tree view")
	rootCmd.Flags().BoolVarP(&interactiveFlag, "interactive", "i", false, "Start interactive TUI browser")
	rootCmd.Flags().BoolVarP(&ignoreWhitespaceFlag, "ignore-all-space", "w", false, "Ignore whitespace changes when diffing lines (equivalent to git diff -w)")
	rootCmd.Flags().Float64Var(&minPercentFlag, "min-percent", 0, "Exclude entries below this change percentage (0-100)")
	rootCmd.Flags().IntVar(&minLinesFlag, "min-lines", 0, "Exclude entries with fewer than this many changed lines (added + deleted)")

	setFlagErrorFunc(rootCmd)
	rootCmd.AddCommand(NewChurnCommand())
	rootCmd.AddCommand(NewTUICommand())

	return rootCmd
}

func setFlagErrorFunc(cmd *cobra.Command) {
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		if err == nil {
			return nil
		}
		return &model.ExitCodeError{
			Code: 2,
			Err:  err,
		}
	})
}
