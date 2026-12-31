package gitutil

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const (
	errGitNotFoundMsg = "git executable not found in PATH; external git CLI is required"
	binarySniffLen    = 8000
	rawStreamBufSize  = 64 * 1024
)

// errStreamStop signals runGitCommandWithStream to terminate the child process cleanly
// and return nil when the consumer stopped intentionally before EOF (e.g., cap reached).
var errStreamStop = errors.New("stop git stream")

type gitCommandError struct {
	args     []string
	exitCode int
	stderr   string
	err      error
}

func (e *gitCommandError) Error() string {
	subcmd := extractGitSubcommand(e.args)
	if e.stderr != "" {
		if subcmd != "" {
			return fmt.Sprintf("git %s failed (exit %d): %s", subcmd, e.exitCode, e.stderr)
		}
		return fmt.Sprintf("git failed (exit %d): %s", e.exitCode, e.stderr)
	}
	if subcmd != "" {
		return fmt.Sprintf("git %s failed (exit %d): %v", subcmd, e.exitCode, e.err)
	}
	return fmt.Sprintf("git failed (exit %d): %v", e.exitCode, e.err)
}

func extractGitSubcommand(args []string) string {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-c" || arg == "-C" || arg == "--git-dir" || arg == "--work-tree" || arg == "--exec-path" || arg == "--namespace" || arg == "--config-env":
			i++
			continue
		case arg == "--no-pager" || arg == "--bare" || arg == "--literal-pathspecs":
			continue
		case strings.HasPrefix(arg, "--git-dir=") || strings.HasPrefix(arg, "--work-tree=") || strings.HasPrefix(arg, "--exec-path="):
			continue
		case strings.HasPrefix(arg, "-"):
			continue
		default:
			return arg
		}
	}
	return ""
}

func (e *gitCommandError) Unwrap() error {
	return e.err
}

// isGitSilentExitCode1 reports whether err is (or wraps) a *gitCommandError with
// exit code 1 and empty stderr, which commands such as rev-parse --verify --quiet,
// merge-base, and show-ref --tags return for normal "not found / no match" outcomes.
func isGitSilentExitCode1(err error) bool {
	var cmdErr *gitCommandError
	return errors.As(err, &cmdErr) && cmdErr != nil && cmdErr.exitCode == 1 && cmdErr.stderr == ""
}

type gitExecOverrideKey struct{}

type gitExecOverride struct {
	gitBin  string
	gitErr  error
	baseEnv []string
}

func gitExecOptionsFromContext(ctx context.Context) gitExecOverride {
	if ctx == nil {
		return gitExecOverride{}
	}
	if ov, ok := ctx.Value(gitExecOverrideKey{}).(gitExecOverride); ok {
		return ov
	}
	return gitExecOverride{}
}

func buildGitEnv() []string {
	return buildGitEnvFrom(os.Environ())
}

func buildGitEnvForContext(ctx context.Context) []string {
	if ov := gitExecOptionsFromContext(ctx); ov.baseEnv != nil {
		return buildGitEnvFrom(ov.baseEnv)
	}
	return buildGitEnvFrom(os.Environ())
}

func buildGitEnvFrom(base []string) []string {
	overrides := map[string]string{
		"GIT_OPTIONAL_LOCKS":  "0",
		"LC_MESSAGES":         "C",
		"GIT_TERMINAL_PROMPT": "0",
	}
	out := make([]string, 0, len(base)+len(overrides)+1)
	var lcAllVal string
	hasLCCType := false
	for _, entry := range base {
		key, val, hasEq := strings.Cut(entry, "=")
		if hasEq {
			if key == "LC_ALL" {
				// Strip LC_ALL so it cannot override LC_MESSAGES=C on POSIX systems.
				lcAllVal = val
				continue
			}
			if key == "LC_CTYPE" {
				hasLCCType = val != ""
			}
			if isGitRepoOverrideEnv(key) {
				continue
			}
			if _, override := overrides[key]; override {
				continue
			}
		}
		out = append(out, entry)
	}
	if !hasLCCType && lcAllVal != "" {
		out = append(out, "LC_CTYPE="+lcAllVal)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func isGitRepoOverrideEnv(key string) bool {
	switch key {
	case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR",
		"GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES":
		return true
	default:
		return false
	}
}

func withGitDiffConfigArgs(args ...string) []string {
	prefix := []string{
		"-c", "diff.algorithm=myers",
		"-c", "diff.noprefix=false",
		"-c", "diff.mnemonicPrefix=false",
		"-c", "diff.relative=false",
		"-c", "diff.renames=false",
		"-c", "diff.interHunkContext=0",
	}
	out := make([]string, 0, len(prefix)+len(args))
	out = append(out, prefix...)
	out = append(out, args...)
	return out
}

func hasDotDotSegment(slashPath string) bool {
	for _, seg := range strings.Split(slashPath, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

// gitTargetPathspec returns a literal directory pathspec derived from pf.TargetPrefix()
// when it is safe to push down to Git (>= 2.0.0) without pathspec magic or glob interpretation.
// Any prefix containing Git pathspec magic/glob metacharacters (`:`, `*`, `?`, `[`, `]`, `\`),
// a leading slash, or a `..` segment falls back to full traversal (`--` only) + Go-side PathFilter.
func gitTargetPathspec(pf *filter.PathFilter) (string, bool) {
	if pf == nil {
		return "", false
	}
	prefix := pf.TargetPrefix()
	if prefix == "" || strings.HasPrefix(prefix, "/") || hasDotDotSegment(prefix) {
		return "", false
	}
	if strings.ContainsAny(prefix, ":*?[]\\") {
		return "", false
	}
	return prefix, true
}

func isHexChar(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// isValidObjectHash reports whether s is a valid 40-char (SHA-1) or 64-char (SHA-256) hex object hash.
func isValidObjectHash(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isHexChar(s[i]) {
			return false
		}
	}
	return true
}

func normalizeObjectHash(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func isZeroObjectHash(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return true
	}
	if len(trimmed) != 40 && len(trimmed) != 64 {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != '0' {
			return false
		}
	}
	return true
}

func isBinaryBytes(data []byte) bool {
	if len(data) > binarySniffLen {
		data = data[:binarySniffLen]
	}
	return bytes.IndexByte(data, 0) >= 0
}

func isBinaryReader(r io.Reader) (bool, error) {
	if r == nil {
		return false, nil
	}
	var buf [binarySniffLen]byte
	n, err := io.ReadFull(r, buf[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}
	return isBinaryBytes(buf[:n]), nil
}

func isFileBinary(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	return isBinaryReader(f)
}

func mapRawGitStatus(statusField string) model.FileChangeStatus {
	if statusField == "" {
		return model.FileStatusModified
	}
	switch statusField[0] {
	case 'A':
		return model.FileStatusAdded
	case 'D':
		return model.FileStatusDeleted
	case 'M', 'T':
		return model.FileStatusModified
	default:
		return model.FileStatusModified
	}
}

func readZToken(br *bufio.Reader) ([]byte, bool, error) {
	tok, err := br.ReadBytes(0)
	if err != nil {
		if errors.Is(err, io.EOF) {
			if len(tok) == 0 {
				return nil, false, nil
			}
			return nil, false, io.ErrUnexpectedEOF
		}
		return nil, false, err
	}
	return tok[:len(tok)-1], true, nil
}

// parseGitRawNumstatZStream parses a single combined `--raw --numstat -z` stream emitted by
// `git diff`, `git diff-tree`, or `git log -n 1`, invoking onEntry for each numstat record.
func parseGitRawNumstatZStream(r io.Reader, onEntry func(model.FileDiff) error) error {
	if onEntry == nil {
		return nil
	}
	br := bufio.NewReaderSize(r, rawStreamBufSize)
	statusByPath := make(map[string]model.FileChangeStatus)

	for {
		tok, ok, err := readZToken(br)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}

		// Tolerate optional leading NUL / newline boundaries (e.g., after `git log --format=... -z`).
		for len(tok) > 0 && tok[0] == '\n' {
			tok = tok[1:]
		}
		if len(tok) == 0 {
			continue
		}

		if tok[0] == ':' {
			fields := strings.Fields(string(tok[1:]))
			statusField := ""
			if len(fields) > 0 {
				statusField = fields[len(fields)-1]
			}
			status := mapRawGitStatus(statusField)

			if len(statusField) > 0 && (statusField[0] == 'R' || statusField[0] == 'C') {
				// Defensive handling for rename/copy records under -z: <oldPath>\0<newPath>\0
				if _, ok, err := readZToken(br); err != nil {
					return err
				} else if !ok {
					return fmt.Errorf("unexpected EOF reading raw rename source path")
				}
				dstTok, ok, err := readZToken(br)
				if err != nil {
					return err
				}
				if !ok {
					return fmt.Errorf("unexpected EOF reading raw rename destination path")
				}
				if statusField[0] == 'C' {
					statusByPath[string(dstTok)] = model.FileStatusAdded
				} else {
					statusByPath[string(dstTok)] = model.FileStatusModified
				}
				continue
			}

			pathTok, ok, err := readZToken(br)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("unexpected EOF reading raw path")
			}
			statusByPath[string(pathTok)] = status
			continue
		}

		tab1 := bytes.IndexByte(tok, '\t')
		if tab1 < 0 {
			continue
		}
		tab2Rel := bytes.IndexByte(tok[tab1+1:], '\t')
		if tab2Rel < 0 {
			continue
		}
		tab2 := tab1 + 1 + tab2Rel

		addStr := string(tok[:tab1])
		delStr := string(tok[tab1+1 : tab2])
		filePath := string(tok[tab2+1:])

		if filePath == "" {
			// Defensive handling for rename/copy numstat records under -z:
			// "<added>\t<deleted>\t\0<oldPath>\0<newPath>\0"
			if _, ok, err := readZToken(br); err != nil {
				return err
			} else if !ok {
				return fmt.Errorf("unexpected EOF reading numstat rename source path")
			}
			dstTok, ok, err := readZToken(br)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("unexpected EOF reading numstat rename destination path")
			}
			filePath = string(dstTok)
		}

		var (
			added    int
			deleted  int
			isBinary bool
		)
		if addStr == "-" || delStr == "-" {
			isBinary = true
		} else {
			nAdd, err := strconv.Atoi(addStr)
			if err != nil {
				return fmt.Errorf("invalid numstat added count %q for %q: %w", addStr, filePath, err)
			}
			nDel, err := strconv.Atoi(delStr)
			if err != nil {
				return fmt.Errorf("invalid numstat deleted count %q for %q: %w", delStr, filePath, err)
			}
			added = nAdd
			deleted = nDel
		}

		status, exists := statusByPath[filePath]
		if exists {
			delete(statusByPath, filePath)
		} else {
			status = model.FileStatusModified
		}

		if err := onEntry(model.FileDiff{
			Path:     filePath,
			Added:    added,
			Deleted:  deleted,
			IsBinary: isBinary,
			Status:   status,
		}); err != nil {
			return err
		}
	}
}

func buildGitArgs(repoRoot string, args []string) []string {
	base := []string{
		"--no-pager",
		"-C", repoRoot,
		"-c", "core.quotepath=false",
		"-c", "i18n.logOutputEncoding=UTF-8",
		"-c", "log.showSignature=false",
	}
	full := make([]string, 0, len(base)+len(args))
	full = append(full, base...)
	full = append(full, args...)
	return full
}

func buildGitDirArgs(gitDir string, args []string) []string {
	// Pin CWD (-C), --git-dir, and --work-tree to gitDir so Git never computes a
	// non-empty subdirectory prefix from the caller's process CWD (e.g. inside a
	// Git submodule or a repository with core.worktree configured).
	base := []string{
		"--no-pager",
		"-C", gitDir,
		"--git-dir=.",
		"--work-tree=.",
		"-c", "core.quotepath=false",
		"-c", "i18n.logOutputEncoding=UTF-8",
		"-c", "log.showSignature=false",
	}
	full := make([]string, 0, len(base)+len(args))
	full = append(full, base...)
	full = append(full, args...)
	return full
}

func wrapGitExecError(ctx context.Context, args []string, stderr string, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, exec.ErrNotFound) {
		return model.NewRuntimeError("%s: %w", errGitNotFoundMsg, err)
	}
	exitCode := -1
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		exitCode = exitErr.ExitCode()
	}
	return &gitCommandError{
		args:     args,
		exitCode: exitCode,
		stderr:   strings.TrimSpace(stderr),
		err:      err,
	}
}

func newGitCommand(execCtx, overrideCtx context.Context, fullArgs, env, rawArgs []string) (*exec.Cmd, error) {
	ov := gitExecOptionsFromContext(overrideCtx)
	if ov.gitErr != nil {
		return nil, wrapGitExecError(overrideCtx, rawArgs, "", ov.gitErr)
	}
	bin := ov.gitBin
	if bin == "" {
		bin = "git"
	}
	cmd := exec.CommandContext(execCtx, bin, fullArgs...)
	cmd.Env = env
	return cmd, nil
}

func runGitCommandExec(ctx context.Context, fullArgs, env []string, stdin io.Reader, rawArgs []string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cmd, err := newGitCommand(ctx, ctx, fullArgs, env, rawArgs)
	if err != nil {
		return nil, err
	}
	if stdin != nil {
		cmd.Stdin = stdin
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()
	if err != nil {
		return nil, wrapGitExecError(ctx, rawArgs, stderr.String(), err)
	}
	return stdout.Bytes(), nil
}

func runGitCommand(ctx context.Context, repoRoot string, stdin io.Reader, args ...string) ([]byte, error) {
	return runGitCommandExec(ctx, buildGitArgs(repoRoot, args), buildGitEnvForContext(ctx), stdin, args)
}

func runGitCommandWithGitDir(ctx context.Context, gitDir string, stdin io.Reader, args ...string) ([]byte, error) {
	return runGitCommandExec(ctx, buildGitDirArgs(gitDir, args), buildGitEnvForContext(ctx), stdin, args)
}

type eofTrackingReader struct {
	r   io.Reader
	eof bool
}

func (t *eofTrackingReader) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if errors.Is(err, io.EOF) {
		t.eof = true
	}
	return n, err
}

func runGitCommandWithStreamExec(ctx context.Context, fullArgs, env []string, rawArgs []string, fn func(io.Reader) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd, err := newGitCommand(streamCtx, ctx, fullArgs, env, rawArgs)
	if err != nil {
		return err
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return model.NewRuntimeError("failed to create git stdout pipe: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return wrapGitExecError(ctx, rawArgs, stderr.String(), err)
	}

	tracker := &eofTrackingReader{r: stdout}
	fnErr := fn(tracker)
	earlyStop := errors.Is(fnErr, errStreamStop)
	if fnErr != nil || !tracker.eof {
		// Stop the child process if the callback returned early (with or without error)
		// to prevent blocking Wait() on a full pipe buffer.
		cancel()
	}
	waitErr := cmd.Wait()

	if ctx.Err() != nil {
		return ctx.Err()
	}
	if earlyStop {
		return nil
	}
	if fnErr != nil {
		return fnErr
	}
	if waitErr != nil {
		return wrapGitExecError(ctx, rawArgs, stderr.String(), waitErr)
	}
	return nil
}

func runGitCommandWithStream(ctx context.Context, repoRoot string, args []string, fn func(io.Reader) error) error {
	return runGitCommandWithStreamExec(ctx, buildGitArgs(repoRoot, args), buildGitEnvForContext(ctx), args, fn)
}

func runGitCommandWithGitDirStream(ctx context.Context, gitDir string, args []string, fn func(io.Reader) error) error {
	return runGitCommandWithStreamExec(ctx, buildGitDirArgs(gitDir, args), buildGitEnvForContext(ctx), args, fn)
}

type providerBase struct {
	name       string
	mu         sync.RWMutex
	closed     bool
	rootCtx    context.Context
	rootCancel context.CancelFunc
}

func newProviderBase(name string) providerBase {
	rootCtx, rootCancel := context.WithCancel(context.Background())
	return providerBase{
		name:       name,
		rootCtx:    rootCtx,
		rootCancel: rootCancel,
	}
}

// Close cancels any in-flight git commands owned by the provider and prevents subsequent loads.
// It is non-blocking and idempotent (safe on a zero-value provider).
func (b *providerBase) Close() error {
	b.mu.Lock()
	b.closed = true
	cancel := b.rootCancel
	b.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (b *providerBase) requestContext(ctx context.Context) (context.Context, context.CancelFunc, error) {
	b.mu.RLock()
	closed := b.closed
	rootCtx := b.rootCtx
	name := b.name
	b.mu.RUnlock()
	if closed {
		if name == "" {
			return nil, nil, model.NewRuntimeError("provider is closed")
		}
		return nil, nil, model.NewRuntimeError("%s provider is closed", name)
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	reqCtx, cancel := combineContexts(ctx, rootCtx)
	return reqCtx, cancel, nil
}

func combineContexts(parent, root context.Context) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	if root == nil {
		return context.WithCancel(parent)
	}
	ctx, cancel := context.WithCancel(parent)
	if root.Err() != nil {
		cancel()
		return ctx, cancel
	}
	stop := context.AfterFunc(root, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}
