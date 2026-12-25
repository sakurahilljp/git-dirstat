package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
	"github.com/spf13/cobra"
)

// DefaultIgnoreFileName is the default exclude pattern file automatically loaded
// from the repository root when --exclude-from / --exclude-file is not explicitly specified.
const DefaultIgnoreFileName = ".git-dirstat-ignore"

// resolveExcludePatterns appends patterns from <repoRoot>/.git-dirstat-ignore when
// neither --exclude-from nor --exclude-file was explicitly specified on cmd.
// Missing default files (including dangling symlinks) are silently ignored; unreadable
// files or directories return an Exit Code 2 input error.
func resolveExcludePatterns(cmd *cobra.Command, repoRoot string, exclude []string) ([]string, error) {
	if repoRoot == "" || cmd.Flags().Changed("exclude-from") || cmd.Flags().Changed("exclude-file") {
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

// ParseAndValidate parses positional arguments and flags from a Cobra command.
// The --depth and --sort flags are required on cmd, while --format and --workers
// are optional (defaulting to model.FormatTable and 1 when not defined).
func ParseAndValidate(cmd *cobra.Command, args []string) (*model.Config, error) {
	// 1. Validate flags
	depth, err := cmd.Flags().GetInt("depth")
	if err != nil {
		return nil, model.NewInputError("invalid depth flag: %w", err)
	}
	if depth < 1 {
		return nil, model.NewInputError("depth must be greater than or equal to 1, got %d", depth)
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
	workers := 1
	if cmd.Flags().Lookup("workers") != nil {
		workers, err = cmd.Flags().GetInt("workers")
		if err != nil {
			return nil, model.NewInputError("invalid workers flag: %w", err)
		}
		if workers < 0 {
			return nil, model.NewInputError("workers must be non-negative, got %d", workers)
		}
	}
	if tree {
		format = model.FormatTree
	}

	reverse, _ := cmd.Flags().GetBool("reverse")
	noColor, _ := cmd.Flags().GetBool("no-color")
	showBlameDate := false
	if cmd.Flags().Lookup("blame-date") != nil {
		showBlameDate, err = cmd.Flags().GetBool("blame-date")
		if err != nil {
			return nil, model.NewInputError("invalid blame-date flag: %w", err)
		}
	}
	percent, _ := cmd.Flags().GetBool("percent")
	graph, _ := cmd.Flags().GetBool("graph")
	stat, _ := cmd.Flags().GetBool("stat")
	if stat {
		percent = true
		graph = true
	}
	cliExclude, _ := cmd.Flags().GetStringArray("exclude")
	excludeFrom, _ := cmd.Flags().GetStringArray("exclude-from")
	excludeFile, _ := cmd.Flags().GetStringArray("exclude-file")

	allExcludeFiles := append(excludeFrom, excludeFile...)
	exclude := make([]string, 0, len(cliExclude))
	for _, ef := range allExcludeFiles {
		patterns, err := filter.LoadPatternsFromFile(ef)
		if err != nil {
			return nil, model.NewInputError("failed to read exclude file %q: %w", ef, err)
		}
		exclude = append(exclude, patterns...)
	}
	exclude = append(exclude, cliExclude...)

	flagTarget, _ := cmd.Flags().GetString("target")
	targetChanged := cmd.Flags().Changed("target")

	// 2. Separate commit positional args from `-- <target-path>`
	dashIndex := cmd.ArgsLenAtDash()
	var commitArgs []string
	var dashTarget string

	if dashIndex >= 0 {
		commitArgs = args[:dashIndex]
		postDash := args[dashIndex:]
		if len(postDash) == 1 {
			dashTarget = postDash[0]
		} else if len(postDash) > 1 {
			return nil, model.NewInputError("only one target path can be specified after '--'")
		}
	} else {
		commitArgs = args
	}

	// 3. Resolve target path & check for conflict
	targetPath := "."
	if dashTarget != "" && targetChanged {
		return nil, model.NewInputError("cannot specify both -t/--target and '-- <target-path>'")
	} else if dashTarget != "" {
		targetPath = dashTarget
	} else if targetChanged {
		targetPath = flagTarget
	} else if flagTarget != "" {
		targetPath = flagTarget
	}

	// 4. Parse commit arguments
	commitOpts, err := parseCommitArgs(commitArgs)
	if err != nil {
		return nil, err
	}

	return &model.Config{
		CommitOpts:    *commitOpts,
		TargetPath:    targetPath,
		Depth:         depth,
		Sort:          sortField,
		Reverse:       reverse,
		Format:        format,
		Exclude:       exclude,
		NoColor:       noColor,
		ShowBlameDate: showBlameDate,
		ShowPercent:   percent,
		ShowGraph:     graph,
		Tree:          tree,
		Interactive:   interactive,
		Workers:       workers,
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
		rangeArg := args[0]
		// Check for 4 or more dots, which is malformed
		if strings.Contains(rangeArg, "....") {
			return nil, model.NewInputError("malformed range notation: %q", rangeArg)
		}
		// Three dots
		if strings.Contains(rangeArg, "...") {
			parts := strings.Split(rangeArg, "...")
			if len(parts) != 2 {
				return nil, model.NewInputError("malformed range notation: %q", rangeArg)
			}
			c1 := parts[0]
			c2 := parts[1]
			if c1 == "" {
				c1 = "HEAD"
			}
			if c2 == "" {
				c2 = "HEAD"
			}
			return &model.CommitOptions{
				SpecType: model.CommitSpecThreeDot,
				Commit1:  c1,
				Commit2:  c2,
			}, nil
		}

		// Two dots
		parts := strings.Split(rangeArg, "..")
		if len(parts) != 2 {
			return nil, model.NewInputError("malformed range notation: %q", rangeArg)
		}
		c1 := parts[0]
		c2 := parts[1]
		if c1 == "" {
			c1 = "HEAD"
		}
		if c2 == "" {
			c2 = "HEAD"
		}
		return &model.CommitOptions{
			SpecType:   model.CommitSpecTwoDot,
			FromCommit: c1,
			ToCommit:   c2,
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
