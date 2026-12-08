package importer

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// cloned is a shallow clone in a private temporary directory.
type cloned struct {
	dir    string
	commit string
}

// cloneRepo shallow-clones repo/branch into a unique temp dir. The caller must
// call cleanup. Nothing from the clone is ever executed: git hooks are disabled
// and no checkout filters run (we only read files afterwards).
func cloneRepo(ctx context.Context, repo, branch string, timeout time.Duration) (cloned, func(), error) {
	dir, err := os.MkdirTemp("", "import-clone-*")
	if err != nil {
		return cloned{}, func() {}, fmt.Errorf("create temp dir: %w", err)
	}
	cleanup := func() { os.RemoveAll(dir) }

	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	run := func(args ...string) (string, error) {
		cmd := exec.CommandContext(cctx, "git", args...)
		// Prompts would hang a scheduled job; fail instead.
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https:file")
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	// `--` stops a hostile repo value being parsed as a git option.
	args := []string{"-c", "core.hooksPath=/dev/null", "clone", "--depth", "1", "--single-branch", "--no-tags"}
	if branch != "" { // empty branch = the remote's default branch
		args = append(args, "--branch", branch)
	}
	if out, err := run(append(args, "--", repo, dir)...); err != nil {
		cleanup()
		return cloned{}, func() {}, fmt.Errorf("git clone: %w: %s", err, out)
	}
	sha, err := run("-C", dir, "rev-parse", "HEAD")
	if err != nil {
		cleanup()
		return cloned{}, func() {}, fmt.Errorf("git rev-parse: %w: %s", err, sha)
	}
	return cloned{dir: dir, commit: sha}, cleanup, nil
}

// readDataFiles reads only the listed files. Symlinks, directories and files
// over maxBytes are rejected, so a clone cannot make us read outside itself.
func readDataFiles(root string, paths []string, maxBytes int64) (map[string][]byte, error) {
	files := make(map[string][]byte, len(paths))
	for _, rel := range paths {
		full := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Lstat(full)
		if err != nil {
			return nil, fmt.Errorf("data file %s: %w", rel, err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("data file %s is not a regular file", rel)
		}
		if info.Size() > maxBytes {
			return nil, fmt.Errorf("data file %s exceeds %d bytes", rel, maxBytes)
		}
		f, err := os.Open(full)
		if err != nil {
			return nil, fmt.Errorf("open %s: %w", rel, err)
		}
		// LimitReader guards against a file that grew after Lstat.
		data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", rel, err)
		}
		if int64(len(data)) > maxBytes {
			return nil, fmt.Errorf("data file %s exceeds %d bytes", rel, maxBytes)
		}
		files[rel] = data
	}
	return files, nil
}

// cloneWithRetry clones again after a transient network failure, with bounded
// backoff. A missing repository or branch is deterministic and fails at once.
// Each attempt starts from a fresh temporary directory (cloneRepo cleans up after itself).
func cloneWithRetry(ctx context.Context, repo, branch string, timeout time.Duration, policy RetryPolicy) (cloned, func(), error) {
	var c cloned
	var cleanup func()
	err := retry(ctx, policy, isTransientClone, func() error {
		var e error
		c, cleanup, e = cloneRepo(ctx, repo, branch, timeout)
		return e
	})
	return c, cleanup, err
}
