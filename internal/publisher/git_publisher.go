package publisher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	DefaultBotName  = "github-actions[bot]"
	DefaultBotEmail = "41898282+github-actions[bot]@users.noreply.github.com"
)

// GitPublisher publishes artifacts to a target Git branch (e.g. an orphan
// "data" branch) with retry-on-conflict and zero force-pushes.
type GitPublisher struct {
	RepoURL         string
	Remote          string // defaults to "origin"
	Branch          string // target branch (e.g. "data")
	BootstrapOrphan bool   // create orphan branch if remote branch does not exist
	AuthorName      string
	AuthorEmail     string
	MaxAttempts     int
	RetryDelay      time.Duration
	WorkDir         string // optional temp dir; created and cleaned up when empty
}

// Name returns "git".
func (p *GitPublisher) Name() string { return "git" }

// Publish clones the target branch (or creates an orphan branch when
// BootstrapOrphan is true and the branch does not yet exist), syncs artifacts,
// skips commit if unchanged, and pushes with bounded rebase/retry.
func (p *GitPublisher) Publish(ctx context.Context, set ArtifactSet) (PublishResult, error) {
	if p.Branch == "" {
		return PublishResult{}, errors.New("git publisher requires non-empty Branch")
	}
	if set.Message == "" {
		return PublishResult{}, errors.New("git publisher requires non-empty commit message")
	}
	remote := p.Remote
	if remote == "" {
		remote = "origin"
	}
	authorName := p.AuthorName
	if authorName == "" {
		authorName = DefaultBotName
	}
	authorEmail := p.AuthorEmail
	if authorEmail == "" {
		authorEmail = DefaultBotEmail
	}
	maxAttempts := p.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 3
	}

	repoURL := p.RepoURL
	if repoURL == "" {
		out, err := exec.CommandContext(ctx, "git", "remote", "get-url", remote).Output()
		if err != nil {
			return PublishResult{}, fmt.Errorf("resolve remote %q url: %w", remote, err)
		}
		repoURL = strings.TrimSpace(string(out))
	}

	workDir := p.WorkDir
	cleanup := false
	if workDir == "" {
		var err error
		workDir, err = os.MkdirTemp("", "catalog-git-pub-*")
		if err != nil {
			return PublishResult{}, err
		}
		cleanup = true
	}
	defer func() {
		if cleanup {
			_ = os.RemoveAll(workDir)
		}
	}()

	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := os.RemoveAll(workDir); err != nil {
			return PublishResult{}, err
		}
		if err := os.MkdirAll(workDir, 0o755); err != nil {
			return PublishResult{}, err
		}

		branchExists, err := remoteBranchExists(ctx, repoURL, p.Branch)
		if err != nil {
			lastErr = err
			if attempt < maxAttempts && p.RetryDelay > 0 {
				if err := waitCtx(ctx, p.RetryDelay); err != nil {
					return PublishResult{}, err
				}
			}
			continue
		}

		if branchExists {
			if err := runGit(ctx, workDir, "clone", "--depth", "1", "--branch", p.Branch, "--single-branch", repoURL, "."); err != nil {
				lastErr = err
				continue
			}
		} else if p.BootstrapOrphan {
			objFmt := detectRemoteObjectFormat(ctx, repoURL)
			if err := runGit(ctx, workDir, "init", "--object-format="+objFmt, "-b", p.Branch); err != nil {
				return PublishResult{}, err
			}
			if err := runGit(ctx, workDir, "remote", "add", "origin", repoURL); err != nil {
				return PublishResult{}, err
			}
		} else {
			return PublishResult{}, fmt.Errorf("remote branch %q does not exist and BootstrapOrphan is false", p.Branch)
		}

		if err := runGit(ctx, workDir, "config", "user.name", authorName); err != nil {
			return PublishResult{}, err
		}
		if err := runGit(ctx, workDir, "config", "user.email", authorEmail); err != nil {
			return PublishResult{}, err
		}

		if err := applyArtifacts(workDir, set); err != nil {
			return PublishResult{}, err
		}

		if err := runGit(ctx, workDir, "add", "-A"); err != nil {
			return PublishResult{}, err
		}

		// Idempotent no-op check: never emit empty commits.
		diffCmd := exec.CommandContext(ctx, "git", "-C", workDir, "diff", "--cached", "--quiet")
		if err := diffCmd.Run(); err == nil {
			sha := headSHA(ctx, workDir)
			return PublishResult{
				Target:  p.Name(),
				Ref:     "refs/heads/" + p.Branch,
				Commit:  sha,
				Skipped: true,
				Reason:  "no-changes",
			}, nil
		}

		if err := runGit(ctx, workDir, "commit", "--quiet", "-m", set.Message); err != nil {
			return PublishResult{}, err
		}

		if err := runGit(ctx, workDir, "push", "origin", "HEAD:refs/heads/"+p.Branch); err == nil {
			return PublishResult{
				Target:  p.Name(),
				Ref:     "refs/heads/" + p.Branch,
				Commit:  headSHA(ctx, workDir),
				Skipped: false,
			}, nil
		} else {
			lastErr = fmt.Errorf("push attempt %d/%d failed: %w", attempt, maxAttempts, err)
			if attempt < maxAttempts && p.RetryDelay > 0 {
				if err := waitCtx(ctx, p.RetryDelay); err != nil {
					return PublishResult{}, err
				}
			}
		}
	}
	return PublishResult{}, fmt.Errorf("git publish failed after %d attempts: %w", maxAttempts, lastErr)
}

func waitCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func detectRemoteObjectFormat(ctx context.Context, repoURL string) string {
	if info, err := os.Stat(repoURL); err == nil && info.IsDir() {
		if out, err := exec.CommandContext(ctx, "git", "-C", repoURL, "rev-parse", "--show-object-format").Output(); err == nil {
			fmtName := strings.TrimSpace(string(out))
			if fmtName == "sha256" || fmtName == "sha1" {
				return fmtName
			}
		}
	}
	if out, err := exec.CommandContext(ctx, "git", "ls-remote", repoURL).Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			switch len(fields[0]) {
			case 64:
				return "sha256"
			case 40:
				return "sha1"
			}
		}
	}
	if out, err := exec.CommandContext(ctx, "git", "rev-parse", "--show-object-format").Output(); err == nil {
		fmtName := strings.TrimSpace(string(out))
		if fmtName == "sha256" || fmtName == "sha1" {
			return fmtName
		}
	}
	return "sha1"
}

func remoteBranchExists(ctx context.Context, repoURL, branch string) (bool, error) {
	out, err := exec.CommandContext(ctx, "git", "ls-remote", "--heads", repoURL, "refs/heads/"+branch).Output()
	if err != nil {
		return false, err
	}
	return len(strings.TrimSpace(string(out))) > 0, nil
}

func headSHA(ctx context.Context, workDir string) string {
	out, err := exec.CommandContext(ctx, "git", "-C", workDir, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func runGit(ctx context.Context, dir string, args ...string) error {
	full := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func cleanRel(p string) (string, error) {
	cleaned := filepath.Clean(p)
	if cleaned == "." || cleaned == "" || filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, "..") {
		return "", fmt.Errorf("unsafe relative path: %q", p)
	}
	return cleaned, nil
}

func applyArtifacts(workDir string, set ArtifactSet) error {
	for _, d := range set.DeleteDirs {
		rel, err := cleanRel(d)
		if err != nil {
			return err
		}
		if err := os.RemoveAll(filepath.Join(workDir, rel)); err != nil {
			return err
		}
	}
	for _, f := range set.Files {
		rel, err := cleanRel(f.Dest)
		if err != nil {
			return err
		}
		dst := filepath.Join(workDir, rel)
		info, err := os.Stat(f.Src)
		if err != nil {
			return fmt.Errorf("stat artifact %s: %w", f.Src, err)
		}
		if info.IsDir() {
			if err := copyDir(f.Src, dst); err != nil {
				return err
			}
		} else {
			if err := copyFile(f.Src, dst); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}
