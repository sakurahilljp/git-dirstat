package gitutil

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const signalStreamBufferSize = 64 * 1024

// SignalOptions configures added-line signal scanning across a diff.
type SignalOptions struct {
	PathFilter       *filter.PathFilter
	IgnoreWhitespace bool
}

// SignalProvider scans added diff lines for attention keywords (e.g. TODO, FIXME, HACK,
// XXX, BUG, TEMP, panic() using the external git CLI (`git diff-tree -p -U0` / `git diff -p -U0`)
// in a streaming pass without retaining patch bodies in memory.
// It performs no git I/O during construction; repository errors are surfaced on LoadContext.
type SignalProvider struct {
	providerBase
	gitDir        string
	repoRoot      string
	isWorkingTree bool
	fromHash      string
	toHash        string
	headHash      string
	opts          SignalOptions
}

// NewSignalProvider creates a SignalProvider bound to the resolved comparison target.
// It performs only in-memory validation without spawning git subprocesses.
func NewSignalProvider(resolved *ResolvedCommits, repoCtx *RepositoryContext, opts SignalOptions) (*SignalProvider, error) {
	if resolved == nil {
		return nil, model.NewRuntimeError("resolved commits must not be nil")
	}
	if repoCtx == nil {
		return nil, model.NewRuntimeError("repository context must not be nil")
	}
	p := &SignalProvider{
		providerBase:  newProviderBase("signal"),
		gitDir:        filepath.Clean(strings.TrimSpace(repoCtx.GitDir)),
		repoRoot:      filepath.Clean(strings.TrimSpace(repoCtx.RepoRoot)),
		isWorkingTree: resolved.IsWorkingTree,
		opts:          opts,
	}
	if resolved.IsWorkingTree {
		if !repoCtx.HasWorkTree || strings.TrimSpace(repoCtx.RepoRoot) == "" {
			return nil, model.NewRuntimeError("working tree signal scan requires a git worktree")
		}
		headNorm := normalizeObjectHash(resolved.HeadHash)
		if !isValidObjectHash(headNorm) || isZeroObjectHash(headNorm) {
			return nil, model.NewRuntimeError("invalid HEAD commit hash %q", resolved.HeadHash)
		}
		p.headHash = headNorm
	} else {
		if strings.TrimSpace(repoCtx.GitDir) == "" {
			return nil, model.NewRuntimeError("repository context with git directory is required for signal scan")
		}
		fromNorm := normalizeObjectHash(resolved.FromHash)
		if !isValidObjectHash(fromNorm) || isZeroObjectHash(fromNorm) {
			return nil, model.NewRuntimeError("invalid base commit hash %q", resolved.FromHash)
		}
		toNorm := normalizeObjectHash(resolved.ToHash)
		if !isValidObjectHash(toNorm) || isZeroObjectHash(toNorm) {
			return nil, model.NewRuntimeError("invalid target commit hash %q", resolved.ToHash)
		}
		p.fromHash = fromNorm
		p.toHash = toNorm
	}
	return p, nil
}

// LoadContext scans added lines in the configured diff and returns aggregated signal counts
// per file and per ancestor directory.
func (p *SignalProvider) LoadContext(ctx context.Context) (model.SignalReport, error) {
	runCtx, done, err := p.requestContext(ctx)
	if err != nil {
		return model.SignalReport{}, err
	}
	defer done()

	if !p.isWorkingTree && p.fromHash == p.toHash {
		return model.SignalReport{
			Files: make(map[string]model.SignalCounts),
			Dirs:  make(map[string]model.SignalCounts),
		}, nil
	}

	var args []string
	var runStream func(fn func(io.Reader) error) error
	if p.isWorkingTree {
		rawArgs := []string{"diff", "-p", "-U0"}
		if p.opts.IgnoreWhitespace {
			rawArgs = append(rawArgs, "-w")
		}
		rawArgs = append(rawArgs,
			"--no-ext-diff",
			"--no-textconv",
			"--no-color",
			"--ignore-submodules=none",
			p.headHash,
			"--",
		)
		if ps, ok := gitTargetPathspec(p.opts.PathFilter); ok {
			rawArgs = append(rawArgs, ps)
		}
		args = withGitDiffConfigArgs(rawArgs...)
		runStream = func(fn func(io.Reader) error) error {
			return runGitCommandWithStream(runCtx, p.repoRoot, args, fn)
		}
	} else {
		rawArgs := []string{"diff-tree", "-p", "-U0", "-r", "--no-commit-id"}
		if p.opts.IgnoreWhitespace {
			rawArgs = append(rawArgs, "-w")
		}
		rawArgs = append(rawArgs,
			"--no-ext-diff",
			"--no-textconv",
			"--no-color",
			"--ignore-submodules=none",
			p.fromHash,
			p.toHash,
			"--",
		)
		if ps, ok := gitTargetPathspec(p.opts.PathFilter); ok {
			rawArgs = append(rawArgs, ps)
		}
		args = withGitDiffConfigArgs(rawArgs...)
		runStream = func(fn func(io.Reader) error) error {
			return runGitCommandWithGitDirStream(runCtx, p.gitDir, args, fn)
		}
	}

	var report model.SignalReport
	var parseErr error
	err = runStream(func(r io.Reader) error {
		report, parseErr = parseSignalDiffStream(runCtx, r, p.opts.PathFilter)
		return parseErr
	})
	if parseErr != nil {
		if errors.Is(parseErr, context.Canceled) || errors.Is(parseErr, context.DeadlineExceeded) {
			return model.SignalReport{}, parseErr
		}
		return model.SignalReport{}, model.NewRuntimeError("failed to parse signal diff stream: %w", parseErr)
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return model.SignalReport{}, err
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return model.SignalReport{}, err
		}
		return model.SignalReport{}, model.NewRuntimeError("failed to scan diff signals: %w", err)
	}
	if err := runCtx.Err(); err != nil {
		return model.SignalReport{}, err
	}
	return report, nil
}

// parseSignalDiffStream consumes a unified `-p -U0` diff stream line-by-line without
// buffering patch bodies or hitting bufio.Scanner's 64KB token limit.
func parseSignalDiffStream(ctx context.Context, r io.Reader, pf *filter.PathFilter) (model.SignalReport, error) {
	files := make(map[string]model.SignalCounts)
	dirs := make(map[string]model.SignalCounts)

	br := bufio.NewReaderSize(r, signalStreamBufferSize)
	inHeader := false
	inHunk := false
	skipFile := false
	currentPath := ""
	var currentCounts model.SignalCounts

	flushFile := func() {
		if currentPath != "" && currentCounts.Total > 0 {
			existing := files[currentPath]
			existing.Add(currentCounts)
			files[currentPath] = existing
		}
		currentPath = ""
		currentCounts = model.SignalCounts{}
	}

	handleHeaderLine := func(line []byte) {
		if bytes.HasPrefix(line, []byte("diff --git ")) {
			flushFile()
			inHeader = true
			inHunk = false
			skipFile = false
			return
		}
		switch {
		case bytes.HasPrefix(line, []byte("Binary files ")),
			bytes.Equal(line, []byte("GIT binary patch")):
			skipFile = true
			currentPath = ""
			currentCounts = model.SignalCounts{}
		case bytes.Equal(line, []byte("+++ /dev/null")):
			skipFile = true
			currentPath = ""
			currentCounts = model.SignalCounts{}
		case bytes.HasPrefix(line, []byte("+++ b/")),
			bytes.HasPrefix(line, []byte("+++ \"b/")):
			rawPath, ok := parseSignalHeaderPlusPath(line)
			if !ok {
				skipFile = true
				currentPath = ""
				break
			}
			slashPath := filepath.ToSlash(rawPath)
			normPath := model.NormalizeRiskFilePath(slashPath)
			if normPath == "" || (pf != nil && !pf.ShouldProcess(normPath)) {
				skipFile = true
				currentPath = ""
			} else {
				currentPath = normPath
				skipFile = false
			}
		case bytes.HasPrefix(line, []byte("@@ ")) || bytes.Equal(line, []byte("@@")):
			inHeader = false
			inHunk = true
		}
	}

	lineCount := 0
	for {
		lineCount++
		if ctx != nil && lineCount&255 == 0 {
			if err := ctx.Err(); err != nil {
				return model.SignalReport{}, err
			}
		}

		chunk, err := br.ReadSlice('\n')
		isLongLine := errors.Is(err, bufio.ErrBufferFull)
		if err != nil && !isLongLine && !errors.Is(err, io.EOF) {
			return model.SignalReport{}, err
		}
		if len(chunk) == 0 && errors.Is(err, io.EOF) {
			break
		}

		if !isLongLine {
			line := bytes.TrimSuffix(chunk, []byte{'\n'})
			line = bytes.TrimSuffix(line, []byte{'\r'})

			if bytes.HasPrefix(line, []byte("diff --git ")) || inHeader {
				handleHeaderLine(line)
				if errors.Is(err, io.EOF) {
					break
				}
				continue
			}

			if inHunk {
				if bytes.HasPrefix(line, []byte("@@ ")) || bytes.Equal(line, []byte("@@")) {
					if errors.Is(err, io.EOF) {
						break
					}
					continue
				}
				if !skipFile && len(line) > 0 && line[0] == '+' {
					model.ScanLineSignals(string(line[1:]), &currentCounts)
				}
			}

			if errors.Is(err, io.EOF) {
				break
			}
			continue
		}

		// Long line exceeding buffer size:
		// Handle both an active header line and a new >64KB `diff --git ` header.
		if inHeader || bytes.HasPrefix(chunk, []byte("diff --git ")) {
			full := append([]byte(nil), chunk...)
			tail, tailErr := br.ReadBytes('\n')
			if tailErr != nil && !errors.Is(tailErr, io.EOF) {
				return model.SignalReport{}, tailErr
			}
			full = append(full, tail...)
			line := bytes.TrimSuffix(full, []byte{'\n'})
			line = bytes.TrimSuffix(line, []byte{'\r'})
			handleHeaderLine(line)
			if errors.Is(tailErr, io.EOF) {
				break
			}
			continue
		}

		// Long line inside a hunk: inspect leading byte and scan in bounded overlapping
		// chunks so keywords spanning a 64KB boundary are never missed or double-counted.
		isAdded := inHunk && !skipFile && len(chunk) > 0 && chunk[0] == '+'
		var body []byte
		if isAdded {
			body = chunk[1:]
		}
		if err := drainAndScanLongAddedLine(ctx, br, isAdded, body, &currentCounts); err != nil {
			return model.SignalReport{}, err
		}
	}

	flushFile()

	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return model.SignalReport{}, err
		}
	}

	// Roll up file counts into every ancestor directory (including "" root).
	for filePath, counts := range files {
		dir := path.Dir(filePath)
		for {
			normDir := model.NormalizeRiskDirPath(dir)
			agg := dirs[normDir]
			agg.Add(counts)
			dirs[normDir] = agg
			if normDir == "" {
				break
			}
			next := path.Dir(normDir)
			if next == normDir {
				break
			}
			dir = next
		}
	}

	return model.SignalReport{
		Files: files,
		Dirs:  dirs,
	}, nil
}

// parseSignalHeaderPlusPath extracts the repository-relative path from a unified
// diff `+++ b/...` or C-quoted `+++ "b/..."` header line.
func parseSignalHeaderPlusPath(line []byte) (string, bool) {
	if bytes.HasPrefix(line, []byte("+++ b/")) {
		return strings.TrimSuffix(string(line[len("+++ b/"):]), "\t"), true
	}
	if !bytes.HasPrefix(line, []byte("+++ \"b/")) {
		return "", false
	}
	raw := bytes.TrimSuffix(line[len("+++ "):], []byte{'\t'})
	unquoted, err := unquoteGitCPath(raw)
	if err != nil || !strings.HasPrefix(unquoted, "b/") {
		return "", false
	}
	return unquoted[len("b/"):], true
}

func unquoteGitCPath(quoted []byte) (string, error) {
	if len(quoted) < 2 || quoted[0] != '"' || quoted[len(quoted)-1] != '"' {
		return "", errors.New("invalid quoted git path")
	}
	inner := quoted[1 : len(quoted)-1]
	var out []byte
	for i := 0; i < len(inner); i++ {
		if inner[i] != '\\' {
			out = append(out, inner[i])
			continue
		}
		if i+1 >= len(inner) {
			return "", errors.New("truncated escape in quoted git path")
		}
		i++
		switch inner[i] {
		case '\\', '"':
			out = append(out, inner[i])
		case 'a':
			out = append(out, '\a')
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'v':
			out = append(out, '\v')
		case '0', '1', '2', '3', '4', '5', '6', '7':
			if i+2 >= len(inner) {
				return "", errors.New("truncated octal escape in quoted git path")
			}
			v, err := strconv.ParseUint(string(inner[i:i+3]), 8, 8)
			if err != nil {
				return "", err
			}
			out = append(out, byte(v))
			i += 2
		default:
			out = append(out, inner[i])
		}
	}
	return string(out), nil
}

// findLongLineSplit locates the last safe rune boundary in carry (excluding up to
// 3 trailing incomplete UTF-8 bytes) where scanning can split without tearing any
// signal token or its word-boundary context.
func findLongLineSplit(carry []byte) (int, int) {
	end := len(carry)
	for trim := 1; trim <= 3 && trim <= len(carry); trim++ {
		if !utf8.RuneStart(carry[len(carry)-trim]) {
			continue
		}
		if !utf8.FullRune(carry[len(carry)-trim:]) {
			end = len(carry) - trim
		}
		break
	}
	for end > 0 {
		r, size := utf8.DecodeLastRune(carry[:end])
		start := end - size
		if !model.IsSignalWordRune(r) {
			// Keep '(' together with an immediately preceding "panic" token.
			if r == '(' && start >= 5 && string(carry[start-5:start]) == "panic" {
				end = start - 5
				continue
			}
			return start, end
		}
		end = start
	}
	return -1, -1
}

// drainAndScanLongAddedLine consumes the remainder of a line whose first chunk hit
// bufio.ErrBufferFull. When scan is true, it scans complete words across chunk boundaries
// by carrying over the trailing window starting at a non-word delimiter rune.
func drainAndScanLongAddedLine(ctx context.Context, br *bufio.Reader, scan bool, firstChunk []byte, counts *model.SignalCounts) error {
	var carry []byte
	if scan {
		carry = append(carry, firstChunk...)
	}
	processChunk := func(final bool) {
		if !scan || len(carry) == 0 {
			return
		}
		if final {
			s := bytes.TrimSuffix(carry, []byte{'\r'})
			model.ScanLineSignals(string(s), counts)
			carry = carry[:0]
			return
		}
		splitStart, splitEnd := findLongLineSplit(carry)
		if splitStart > 0 {
			model.ScanLineSignals(string(carry[:splitEnd]), counts)
			carry = append(carry[:0], carry[splitStart:]...)
		} else if len(carry) > signalStreamBufferSize*4 {
			// Extremely long unbroken word run cannot match a signal token with boundaries.
			// Preserve a word vs non-word sentinel matching the last decoded rune.
			last, _ := utf8.DecodeLastRune(carry)
			if model.IsSignalWordRune(last) {
				carry = append(carry[:0], 'a')
			} else {
				carry = append(carry[:0], ' ')
			}
		}
	}

	processChunk(false)
	for {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		chunk, err := br.ReadSlice('\n')
		isLong := errors.Is(err, bufio.ErrBufferFull)
		if err != nil && !isLong && !errors.Is(err, io.EOF) {
			return err
		}
		if scan {
			if !isLong {
				chunk = bytes.TrimSuffix(chunk, []byte{'\n'})
			}
			carry = append(carry, chunk...)
			processChunk(!isLong)
		}
		if !isLong {
			return nil
		}
	}
}
