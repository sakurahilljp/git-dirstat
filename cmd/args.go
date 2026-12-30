package cmd

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
	"github.com/spf13/cobra"
)

// DefaultIgnoreFileName is the default exclude pattern file automatically loaded
// from the repository root when --exclude-from is not explicitly specified.
const DefaultIgnoreFileName = ".git-dirstat-ignore"

// resolveExcludePatterns appends patterns from <repoRoot>/.git-dirstat-ignore when
// --exclude-from was not explicitly specified on cmd.
// Missing default files (including dangling symlinks) are silently ignored; unreadable
// files or directories return an Exit Code 2 input error.
func resolveExcludePatterns(cmd *cobra.Command, repoRoot string, exclude []string) ([]string, error) {
	if repoRoot == "" || cmd.Flags().Changed("exclude-from") {
		return exclude, nil
	}

	ignorePath := filepath.Join(repoRoot, DefaultIgnoreFileName)
	patterns, err := filter.LoadPatternsFromFile(ignorePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return exclude, nil
		}
		return nil, model.NewInputError("failed to read default exclude file %q: %w", ignorePath, err)
	}

	if len(patterns) == 0 {
		return exclude, nil
	}
	merged := make([]string, 0, len(patterns)+len(exclude))
	merged = append(merged, patterns...)
	merged = append(merged, exclude...)
	return merged, nil
}

// parseThresholdFlags reads and validates optional --min-percent and --min-lines flags.
func parseThresholdFlags(cmd *cobra.Command) (float64, int, error) {
	var minPercent float64
	if cmd.Flags().Lookup("min-percent") != nil {
		v, err := cmd.Flags().GetFloat64("min-percent")
		if err != nil {
			return 0, 0, model.NewInputError("invalid --min-percent flag: %w", err)
		}
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 100 {
			return 0, 0, model.NewInputError("--min-percent must be between 0 and 100, got %v", v)
		}
		minPercent = v
	}

	var minLines int
	if cmd.Flags().Lookup("min-lines") != nil {
		v, err := cmd.Flags().GetInt("min-lines")
		if err != nil {
			return 0, 0, model.NewInputError("invalid --min-lines flag: %w", err)
		}
		if v < 0 {
			return 0, 0, model.NewInputError("--min-lines must be greater than or equal to 0, got %d", v)
		}
		minLines = v
	}

	return minPercent, minLines, nil
}

func parseDepthFlag(cmd *cobra.Command) (int, error) {
	depth, err := cmd.Flags().GetInt("depth")
	if err != nil {
		return 0, model.NewInputError("invalid depth flag: %w", err)
	}
	if depth < 1 {
		return 0, model.NewInputError("depth must be greater than or equal to 1, got %d", depth)
	}
	return depth, nil
}

func parseExcludeFlags(cmd *cobra.Command) ([]string, error) {
	cliExclude, _ := cmd.Flags().GetStringArray("exclude")
	excludeFrom, _ := cmd.Flags().GetStringArray("exclude-from")

	exclude := make([]string, 0, len(cliExclude))
	for _, ef := range excludeFrom {
		patterns, err := filter.LoadPatternsFromFile(ef)
		if err != nil {
			return nil, model.NewInputError("failed to read exclude file %q: %w", ef, err)
		}
		exclude = append(exclude, patterns...)
	}
	exclude = append(exclude, cliExclude...)
	return exclude, nil
}

func parsePositionalAndTarget(cmd *cobra.Command, args []string) (commitArgs []string, targetPath string, err error) {
	flagTarget, _ := cmd.Flags().GetString("target")
	targetChanged := cmd.Flags().Changed("target")

	dashIndex := cmd.ArgsLenAtDash()
	var dashTarget string

	if dashIndex >= 0 {
		commitArgs = args[:dashIndex]
		postDash := args[dashIndex:]
		if len(postDash) == 1 {
			dashTarget = postDash[0]
		} else if len(postDash) > 1 {
			return nil, "", model.NewInputError("only one target path can be specified after '--'")
		}
	} else {
		commitArgs = args
	}

	targetPath = "."
	if dashTarget != "" && targetChanged {
		return nil, "", model.NewInputError("cannot specify both -t/--target and '-- <target-path>'")
	}
	if dashTarget != "" {
		targetPath = dashTarget
	} else if targetChanged || flagTarget != "" {
		targetPath = flagTarget
	}
	return commitArgs, targetPath, nil
}

// ParseAndValidate parses positional arguments and flags from a Cobra command.
// The --depth and --sort flags are required on cmd, while --format is optional
// (defaulting to model.FormatTable when not defined).
func ParseAndValidate(cmd *cobra.Command, args []string) (*model.Config, error) {
	// 1. Validate flags
	depth, err := parseDepthFlag(cmd)
	if err != nil {
		return nil, err
	}

	sortField, err := cmd.Flags().GetString("sort")
	if err != nil {
		return nil, model.NewInputError("invalid sort flag: %w", err)
	}
	switch sortField {
	case model.SortFiles, model.SortAdded, model.SortDeleted, model.SortNet, model.SortPath, model.SortPercent:
	default:
		return nil, model.NewInputError("invalid sort field: %q (allowed: files, added, deleted, net, path, percent)", sortField)
	}

	format := model.FormatTable
	if cmd.Flags().Lookup("format") != nil {
		format, err = cmd.Flags().GetString("format")
		if err != nil {
			return nil, model.NewInputError("invalid format flag: %w", err)
		}
		switch format {
		case model.FormatTable, model.FormatJSON, model.FormatCSV, model.FormatTSV, model.FormatMarkdown, "md", model.FormatTree:
			if format == "md" {
				format = model.FormatMarkdown
			}
		default:
			return nil, model.NewInputError("invalid format: %q (allowed: table, json, csv, tsv, markdown, tree)", format)
		}
	}

	tree, _ := cmd.Flags().GetBool("tree")
	interactive, _ := cmd.Flags().GetBool("interactive")
	ignoreWhitespace, _ := cmd.Flags().GetBool("ignore-all-space")
	minPercent, minLines, err := parseThresholdFlags(cmd)
	if err != nil {
		return nil, err
	}
	if tree {
		format = model.FormatTree
	}

	reverse, _ := cmd.Flags().GetBool("reverse")
	noColor, _ := cmd.Flags().GetBool("no-color")
	percent, _ := cmd.Flags().GetBool("percent")
	graph, _ := cmd.Flags().GetBool("graph")
	stat, _ := cmd.Flags().GetBool("stat")
	if stat {
		percent = true
		graph = true
	}
	exclude, err := parseExcludeFlags(cmd)
	if err != nil {
		return nil, err
	}

	// 2. Separate commit positional args from `-- <target-path>` & resolve target path
	commitArgs, targetPath, err := parsePositionalAndTarget(cmd, args)
	if err != nil {
		return nil, err
	}

	// 4. Parse commit arguments
	commitOpts, err := parseCommitArgs(commitArgs)
	if err != nil {
		return nil, err
	}

	return &model.Config{
		CommitOpts:       *commitOpts,
		TargetPath:       targetPath,
		Depth:            depth,
		Sort:             sortField,
		Reverse:          reverse,
		Format:           format,
		Exclude:          exclude,
		NoColor:          noColor,
		ShowPercent:      percent,
		ShowGraph:        graph,
		Tree:             tree,
		Interactive:      interactive,
		IgnoreWhitespace: ignoreWhitespace,
		MinPercent:       minPercent,
		MinLines:         minLines,
	}, nil
}

func parseCommitArgs(args []string) (*model.CommitOptions, error) {
	if len(args) == 0 {
		return &model.CommitOptions{
			SpecType: model.CommitSpecWorkingTree,
		}, nil
	}

	// Check if any argument contains range notation
	hasRange := false
	for _, arg := range args {
		if strings.Contains(arg, "..") {
			hasRange = true
			break
		}
	}

	if hasRange {
		if len(args) > 1 {
			return nil, model.NewInputError("cannot combine range notation ('..' or '...') with additional commit arguments")
		}
		left, right, isThreeDot, err := splitCommitRange(args[0])
		if err != nil {
			return nil, err
		}
		if left == "" {
			left = "HEAD"
		}
		if right == "" {
			right = "HEAD"
		}
		if isThreeDot {
			return &model.CommitOptions{
				SpecType: model.CommitSpecThreeDot,
				Commit1:  left,
				Commit2:  right,
			}, nil
		}
		return &model.CommitOptions{
			SpecType:   model.CommitSpecTwoDot,
			FromCommit: left,
			ToCommit:   right,
		}, nil
	}

	if len(args) == 1 {
		return &model.CommitOptions{
			SpecType:   model.CommitSpecCommitToHead,
			FromCommit: args[0],
			ToCommit:   "HEAD",
		}, nil
	}

	if len(args) == 2 {
		return &model.CommitOptions{
			SpecType:   model.CommitSpecTwoCommits,
			FromCommit: args[0],
			ToCommit:   args[1],
		}, nil
	}

	return nil, model.NewInputError("too many commit arguments (expected at most 2, got %d)", len(args))
}

func splitCommitRange(rangeArg string) (left, right string, isThreeDot bool, err error) {
	if strings.Contains(rangeArg, "....") {
		return "", "", false, model.NewInputError("malformed range notation: %q", rangeArg)
	}
	if l, r, ok := strings.Cut(rangeArg, "..."); ok {
		if strings.Contains(l, "..") || strings.Contains(r, "..") {
			return "", "", false, model.NewInputError("malformed range notation: %q", rangeArg)
		}
		return l, r, true, nil
	}
	l, r, ok := strings.Cut(rangeArg, "..")
	if !ok || strings.Contains(r, "..") {
		return "", "", false, model.NewInputError("malformed range notation: %q", rangeArg)
	}
	return l, r, false, nil
}
