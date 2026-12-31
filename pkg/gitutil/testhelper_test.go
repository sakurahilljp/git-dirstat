package gitutil

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	normalRepoTemplateDir string
	bareRepoTemplateDir   string
)

func TestMain(m *testing.M) {
	os.Exit(runGitutilTests(m))
}

func runGitutilTests(m *testing.M) int {
	if _, err := exec.LookPath("git"); err == nil {
		tplBase, err := os.MkdirTemp("", "git-dirstat-gitutil-tpl-*")
		if err == nil {
			defer func() { _ = os.RemoveAll(tplBase) }()
			if normDir, ok := createTemplateRepo(filepath.Join(tplBase, "normal"), false); ok {
				normalRepoTemplateDir = normDir
			}
			if bareDir, ok := createTemplateRepo(filepath.Join(tplBase, "bare"), true); ok {
				bareRepoTemplateDir = bareDir
			}
		}
	}
	return m.Run()
}

func createTemplateRepo(dir string, bare bool) (string, bool) {
	args := []string{"init", "-q"}
	if bare {
		args = append(args, "--bare")
	}
	args = append(args, dir)
	cmd := exec.Command("git", args...)
	cmd.Env = gitTestEnv()
	if err := cmd.Run(); err != nil {
		return "", false
	}

	gitDir := dir
	if !bare {
		gitDir = filepath.Join(dir, ".git")
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		return "", false
	}
	if !bare {
		cfgPath := filepath.Join(gitDir, "config")
		existing, err := os.ReadFile(cfgPath)
		if err != nil {
			return "", false
		}
		extra := "\n[user]\n\tname = Test\n\temail = test@example.com\n[commit]\n\tgpgsign = false\n[tag]\n\tgpgsign = false\n"
		if err := os.WriteFile(cfgPath, append(existing, []byte(extra)...), 0o644); err != nil {
			return "", false
		}
	}
	return dir, true
}

func copyDirContents(t testing.TB, src, dst string) {
	t.Helper()
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatalf("failed to read template dir %s: %v", src, err)
	}
	for _, d := range entries {
		srcPath := filepath.Join(src, d.Name())
		dstPath := filepath.Join(dst, d.Name())
		if d.IsDir() {
			info, err := d.Info()
			if err != nil {
				t.Fatalf("failed to stat template dir %s: %v", srcPath, err)
			}
			perm := info.Mode().Perm()
			if perm == 0 {
				perm = 0o755
			}
			if err := os.MkdirAll(dstPath, perm); err != nil {
				t.Fatalf("failed to mkdir %s: %v", dstPath, err)
			}
			copyDirContents(t, srcPath, dstPath)
			continue
		}
		info, err := d.Info()
		if err != nil {
			t.Fatalf("failed to stat template file %s: %v", srcPath, err)
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			t.Fatalf("failed to read template file %s: %v", srcPath, err)
		}
		if err := os.WriteFile(dstPath, data, info.Mode().Perm()); err != nil {
			t.Fatalf("failed to write %s: %v", dstPath, err)
		}
	}
}

func gitTestEnv(extra ...string) []string {
	env := append(buildGitEnv(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	return append(env, extra...)
}

func runTestGit(t testing.TB, dir string, args ...string) string {
	t.Helper()
	return runTestGitWithStdin(t, dir, nil, nil, args...)
}

func runTestGitWithEnv(t testing.TB, dir string, extraEnv []string, args ...string) string {
	t.Helper()
	return runTestGitWithStdin(t, dir, extraEnv, nil, args...)
}

func runTestGitWithStdin(t testing.TB, dir string, extraEnv []string, stdin io.Reader, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available in PATH")
	}

	fullArgs := []string{
		"--no-pager",
		"-c", "commit.gpgsign=false",
		"-c", "tag.gpgsign=false",
		"-c", "core.autocrlf=false",
	}
	if dir != "" {
		fullArgs = append(fullArgs, "-C", dir)
	}
	fullArgs = append(fullArgs, args...)

	cmd := exec.Command("git", fullArgs...)
	cmd.Env = gitTestEnv(extraEnv...)
	cmd.Stdin = stdin

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %s failed: %v\nstderr: %s", strings.Join(args, " "), err, stderr.String())
	}
	return strings.TrimSpace(stdout.String())
}

func tryRevParseHEAD(dir string) string {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--verify", "HEAD")
	cmd.Env = gitTestEnv()
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func initTestGitRepo(t testing.TB) string {
	t.Helper()
	requireGitCLI(t)
	dir := t.TempDir()
	if normalRepoTemplateDir != "" {
		copyDirContents(t, normalRepoTemplateDir, dir)
		return dir
	}
	runTestGit(t, "", "init", dir)
	runTestGit(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	runTestGit(t, dir, "config", "user.name", "Test")
	runTestGit(t, dir, "config", "user.email", "test@example.com")
	runTestGit(t, dir, "config", "commit.gpgsign", "false")
	runTestGit(t, dir, "config", "tag.gpgsign", "false")
	return dir
}

func initTestBareRepo(t testing.TB) string {
	t.Helper()
	requireGitCLI(t)
	dir := t.TempDir()
	if bareRepoTemplateDir != "" {
		copyDirContents(t, bareRepoTemplateDir, dir)
		return dir
	}
	runTestGit(t, "", "init", "--bare", dir)
	runTestGit(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	return dir
}

func formatFastImportCommit(
	buf *bytes.Buffer,
	ref string,
	mark int,
	authorName, authorEmail string,
	when time.Time,
	msg string,
	parents []int,
	files map[string][]byte,
) {
	if len(parents) == 0 {
		fmt.Fprintf(buf, "reset %s\n", ref)
	}
	if when.IsZero() {
		when = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if authorName == "" {
		authorName = "Test"
	}
	if authorEmail == "" {
		authorEmail = "test@example.com"
	}
	if !strings.HasSuffix(msg, "\n") {
		msg += "\n"
	}
	sec := when.Unix()
	fmt.Fprintf(buf, "commit %s\nmark :%d\n", ref, mark)
	fmt.Fprintf(buf, "author %s <%s> %d +0000\n", authorName, authorEmail, sec)
	fmt.Fprintf(buf, "committer %s <%s> %d +0000\n", authorName, authorEmail, sec)
	fmt.Fprintf(buf, "data %d\n%s\n", len(msg), msg)
	if len(parents) > 0 {
		fmt.Fprintf(buf, "from :%d\n", parents[0])
		for _, p := range parents[1:] {
			fmt.Fprintf(buf, "merge :%d\n", p)
		}
	}
	buf.WriteString("deleteall\n")
	if len(files) > 0 {
		paths := make([]string, 0, len(files))
		for p := range files {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			content := files[p]
			fmt.Fprintf(buf, "M 100644 inline %s\ndata %d\n", p, len(content))
			buf.Write(content)
			buf.WriteByte('\n')
		}
	}
}

func fastImportTestRepo(t testing.TB, dir, script string) map[int]string {
	t.Helper()
	marksPath := filepath.Join(t.TempDir(), "marks.txt")
	runTestGitWithStdin(t, dir, nil, strings.NewReader(script), "fast-import", "--quiet", "--done", "--export-marks="+marksPath)

	raw, err := os.ReadFile(marksPath)
	if err != nil {
		t.Fatalf("failed to read fast-import marks %s: %v", marksPath, err)
	}
	marks := make(map[int]string)
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, ":") {
			t.Fatalf("unexpected fast-import mark line: %q", line)
		}
		parts := strings.SplitN(line[1:], " ", 2)
		if len(parts) != 2 {
			t.Fatalf("malformed fast-import mark line: %q", line)
		}
		id, err := strconv.Atoi(parts[0])
		if err != nil {
			t.Fatalf("invalid mark id in %q: %v", line, err)
		}
		marks[id] = strings.TrimSpace(parts[1])
	}
	return marks
}

func commitTestFile(t testing.TB, dir, relPath string, content []byte, msg string) string {
	t.Helper()
	fullPath := filepath.Join(dir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatalf("failed to mkdir %s: %v", filepath.Dir(fullPath), err)
	}
	if err := os.WriteFile(fullPath, content, 0o644); err != nil {
		t.Fatalf("failed to write %s: %v", fullPath, err)
	}
	runTestGit(t, dir, "add", "--", relPath)
	runTestGit(t, dir, "commit", "-m", msg)
	return runTestGit(t, dir, "rev-parse", "HEAD")
}

func stageTestFile(t testing.TB, dir, relPath string, content []byte) {
	t.Helper()
	fullPath := filepath.Join(dir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatalf("failed to mkdir %s: %v", filepath.Dir(fullPath), err)
	}
	if err := os.WriteFile(fullPath, content, 0o644); err != nil {
		t.Fatalf("failed to write %s: %v", fullPath, err)
	}
	runTestGit(t, dir, "add", "--", relPath)
}

func deleteAndStageTestFile(t testing.TB, dir, relPath string) {
	t.Helper()
	runTestGit(t, dir, "rm", "-f", "--", relPath)
}

func writeTestBlob(t testing.TB, dir string, data []byte) string {
	t.Helper()
	return runTestGitWithStdin(t, dir, nil, bytes.NewReader(data), "hash-object", "-t", "blob", "-w", "--stdin")
}

type testTreeEntry struct {
	Mode string
	Type string
	Hash string
	Name string
}

func writeTestTree(t testing.TB, dir string, entries ...testTreeEntry) string {
	t.Helper()
	var buf bytes.Buffer
	for _, e := range entries {
		mode := e.Mode
		if mode == "" {
			mode = "100644"
		}
		typ := e.Type
		if typ == "" {
			if mode == "040000" {
				typ = "tree"
			} else {
				typ = "blob"
			}
		}
		fmt.Fprintf(&buf, "%s %s %s\t%s\n", mode, typ, e.Hash, e.Name)
	}
	return runTestGitWithStdin(t, dir, nil, &buf, "mktree")
}

func writeTestCommit(t testing.TB, dir, treeHash, authorName, authorEmail string, when time.Time, msg string, parents ...string) string {
	t.Helper()
	return writeTestCommitWithTimes(t, dir, treeHash, authorName, authorEmail, when, when, msg, parents...)
}

func writeTestCommitWithTimes(t testing.TB, dir, treeHash, authorName, authorEmail string, authorWhen, committerWhen time.Time, msg string, parents ...string) string {
	t.Helper()
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "tree %s\n", treeHash)
	for _, p := range parents {
		fmt.Fprintf(&buf, "parent %s\n", p)
	}
	aSec := authorWhen.Unix()
	if authorWhen.IsZero() {
		aSec = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	}
	cSec := committerWhen.Unix()
	if committerWhen.IsZero() {
		cSec = aSec
	}
	committerName := authorName
	if committerName == "" {
		committerName = "Test"
	}
	committerEmail := authorEmail
	if committerEmail == "" {
		committerEmail = "test@example.com"
	}
	fmt.Fprintf(&buf, "author %s <%s> %s +0000\n", authorName, authorEmail, strconv.FormatInt(aSec, 10))
	fmt.Fprintf(&buf, "committer %s <%s> %s +0000\n", committerName, committerEmail, strconv.FormatInt(cSec, 10))
	buf.WriteByte('\n')
	buf.WriteString(msg)
	if !strings.HasSuffix(msg, "\n") {
		buf.WriteByte('\n')
	}
	return runTestGitWithStdin(t, dir, nil, &buf, "hash-object", "-t", "commit", "-w", "--stdin")
}

func writeTestTagObject(t testing.TB, dir, tagName, targetHash, targetType, msg string) string {
	t.Helper()
	if targetType == "" {
		targetType = "commit"
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "object %s\n", targetHash)
	fmt.Fprintf(&buf, "type %s\n", targetType)
	fmt.Fprintf(&buf, "tag %s\n", tagName)
	fmt.Fprintf(&buf, "tagger Test <test@example.com> 1735689600 +0000\n")
	buf.WriteByte('\n')
	buf.WriteString(msg)
	if !strings.HasSuffix(msg, "\n") {
		buf.WriteByte('\n')
	}
	return runTestGitWithStdin(t, dir, nil, &buf, "hash-object", "-t", "tag", "-w", "--stdin")
}

func setTestRef(t testing.TB, dir, fullRef, hash string) {
	t.Helper()
	runTestGit(t, dir, "update-ref", fullRef, hash)
}

func setTestSymbolicRef(t testing.TB, dir, symRef, targetRef string) {
	t.Helper()
	runTestGit(t, dir, "symbolic-ref", symRef, targetRef)
}

func commitTestFileWithAuthor(t testing.TB, dir, relPath string, content []byte, msg, authorName, authorEmail string, when time.Time) string {
	t.Helper()
	stageTestFile(t, dir, relPath, content)
	treeHash := runTestGit(t, dir, "write-tree")
	var parents []string
	if head := tryRevParseHEAD(dir); head != "" {
		parents = append(parents, head)
	}
	h := writeTestCommit(t, dir, treeHash, authorName, authorEmail, when, msg, parents...)
	setTestRef(t, dir, "HEAD", h)
	return h
}

func checkoutTestBranch(t testing.TB, dir, name, hash string, create bool) {
	t.Helper()
	if create {
		if hash != "" {
			runTestGit(t, dir, "checkout", "-B", name, hash)
		} else {
			runTestGit(t, dir, "checkout", "-B", name)
		}
		return
	}
	runTestGit(t, dir, "checkout", "-f", name)
	if hash != "" {
		runTestGit(t, dir, "reset", "--hard", hash)
	}
}

func detachTestHead(t testing.TB, dir, hash string) {
	t.Helper()
	runTestGit(t, dir, "checkout", "--detach", "-f", hash)
}

func createTestLightweightTag(t testing.TB, dir, name, hash string) {
	t.Helper()
	runTestGit(t, dir, "tag", "-f", name, hash)
}

func createTestAnnotatedTag(t testing.TB, dir, name, hash, msg string) {
	t.Helper()
	runTestGit(t, dir, "tag", "-f", "-a", name, hash, "-m", msg)
}

func addTestWorktree(t testing.TB, mainDir, branch, ref string) string {
	t.Helper()
	wtDir := filepath.Join(t.TempDir(), "wt-"+branch)
	runTestGit(t, mainDir, "worktree", "add", "-b", branch, wtDir, ref)
	return wtDir
}

func testBaseTime() time.Time {
	return time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
}

func testRepoContext(dir string) *RepositoryContext {
	return &RepositoryContext{
		RepoRoot:    dir,
		GitDir:      filepath.Join(dir, ".git"),
		HasWorkTree: true,
	}
}

func requireGitCLI(t testing.TB) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available in PATH")
	}
}

func mustWriteFile(t *testing.T, fullPath string, content []byte, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatalf("failed to mkdir %s: %v", filepath.Dir(fullPath), err)
	}
	if err := os.WriteFile(fullPath, content, perm); err != nil {
		t.Fatalf("failed to write %s: %v", fullPath, err)
	}
}

func writeFakeGitScript(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script stub is not supported on Windows")
	}
	binDir := t.TempDir()
	scriptPath := filepath.Join(binDir, "git")
	content := "#!/bin/sh\n" + body + "\n"
	if err := os.WriteFile(scriptPath, []byte(content), 0o755); err != nil {
		t.Fatalf("failed to write fake git script: %v", err)
	}
	return binDir
}

func withGitExecOverride(ctx context.Context, mutate func(*gitExecOverride)) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	ov := gitExecOptionsFromContext(ctx)
	if ov.baseEnv != nil {
		baseEnv := make([]string, len(ov.baseEnv))
		copy(baseEnv, ov.baseEnv)
		ov.baseEnv = baseEnv
	}
	mutate(&ov)
	return context.WithValue(ctx, gitExecOverrideKey{}, ov)
}

func withMissingGit(ctx context.Context) context.Context {
	return withGitExecOverride(ctx, func(ov *gitExecOverride) {
		ov.gitBin = ""
		ov.gitErr = exec.ErrNotFound
	})
}

func withFakeGitBin(ctx context.Context, gitBin string) context.Context {
	return withGitExecOverride(ctx, func(ov *gitExecOverride) {
		ov.gitBin = gitBin
		ov.gitErr = nil
	})
}

func withFakeGitScript(t *testing.T, ctx context.Context, scriptBody string) context.Context {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell wrapper test skipped on Windows")
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not available in PATH")
	}

	fakeDir := t.TempDir()
	scriptPath := filepath.Join(fakeDir, "git")
	script := fmt.Sprintf("#!/bin/sh\nREAL_GIT=%q\n%s\n", realGit, scriptBody)
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("failed to write fake git script: %v", err)
	}
	return withFakeGitBin(ctx, scriptPath)
}

func withFakeGitRejectingDiffMerges(t *testing.T, ctx context.Context) context.Context {
	t.Helper()
	return withFakeGitScript(t, ctx, `
for arg in "$@"; do
  if [ "$arg" = "--diff-merges=first-parent" ]; then
    echo "fatal: unrecognized argument: --diff-merges=first-parent" >&2
    exit 128
  fi
done
exec "$REAL_GIT" "$@"
`)
}

func withBogusParentGitEnv(t *testing.T, ctx context.Context) context.Context {
	t.Helper()
	bogusBase := t.TempDir()
	bogus := map[string]string{
		"GIT_DIR":                          filepath.Join(bogusBase, "git_dir"),
		"GIT_WORK_TREE":                    filepath.Join(bogusBase, "git_work_tree"),
		"GIT_COMMON_DIR":                   filepath.Join(bogusBase, "git_common_dir"),
		"GIT_INDEX_FILE":                   filepath.Join(bogusBase, "git_index_file"),
		"GIT_OBJECT_DIRECTORY":             filepath.Join(bogusBase, "git_object_directory"),
		"GIT_ALTERNATE_OBJECT_DIRECTORIES": filepath.Join(bogusBase, "git_alternate_object_directories"),
	}
	return withGitExecOverride(ctx, func(ov *gitExecOverride) {
		src := ov.baseEnv
		if src == nil {
			src = os.Environ()
		}
		env := make([]string, 0, len(src)+len(bogus))
		for _, entry := range src {
			key, _, hasEq := strings.Cut(entry, "=")
			if hasEq {
				if _, skip := bogus[key]; skip {
					continue
				}
			}
			env = append(env, entry)
		}
		for k, v := range bogus {
			env = append(env, k+"="+v)
		}
		ov.baseEnv = env
	})
}
