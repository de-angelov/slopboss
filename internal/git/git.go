// Package git wraps the git plumbing slopboss needs to prepare per-agent
// workspaces, checkpoint dirty trees, and inspect origin/main. It shells out to
// the git CLI and tees command output to the shared log.
package git

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/de-angelov/slopboss/internal/config"
	"github.com/de-angelov/slopboss/internal/logx"
)

// WorkspaceExists reports whether the workspace directory for role is present.
func WorkspaceExists(role string) bool {
	var path string
	switch {
	case role == config.TeamLeadRole:
		path = config.TeamLeadPath
	default:
		idx, ok := config.DevAgentIndexForRole(role)
		if !ok {
			return false
		}
		path = config.DevAgentWorkspace(idx)
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// CleanStaleIndexLock removes an orphaned .git/index.lock file if it was left behind
// by a crashed, killed, or cancelled git process.
func CleanStaleIndexLock(workspace string) {
	if workspace == "" {
		return
	}
	lockPath := filepath.Join(workspace, ".git", "index.lock")
	info, err := os.Stat(lockPath)
	if err != nil {
		return
	}
	// If the lock file is older than 30 seconds, treat it as orphaned/stale
	if time.Since(info.ModTime()) > 30*time.Second {
		if err := os.Remove(lockPath); err == nil {
			logx.Event("removed stale git index.lock in %s (age %v)", workspace, time.Since(info.ModTime()).Round(time.Second))
		}
	}
}

func CurrentBranchName(workspace string) string {
	CleanStaleIndexLock(workspace)
	cmd := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD")
	cmd.Dir = workspace
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func RunGit(workspace string, args ...string) {
	CleanStaleIndexLock(workspace)
	logx.Event("git %s [%s]", strings.Join(args, " "), workspace)

	cmd := exec.Command("git", args...)
	cmd.Dir = workspace

	cmd.Stdout = logx.Writer{}
	cmd.Stderr = logx.Writer{}

	if err := cmd.Run(); err != nil {
		logx.Event("git failed in %s: %v", workspace, err)
	}
}

func PrepareBranch(workspace string, branch string) error {
	return PrepareBranchForAssignment(workspace, branch, false)
}

// PrepareBranchForAssignment permits reuse of an existing branch only when the
// controller has already validated terminal evidence for this exact assignment.
func PrepareBranchForAssignment(workspace string, branch string, continuation bool) error {
	if err := RunGitChecked(workspace, "fetch", "--all", "--prune"); err != nil {
		return err
	}
	if err := pruneStaleWorktrees(workspace); err != nil {
		return err
	}

	currentBranch := CurrentBranchName(workspace)
	if currentBranch == branch {
		if continuation {
			logx.Event("continuing evidenced assignment on %s; preserving local work", branch)
			return nil
		}
		return branchCollisionError(branch, "local workspace is already on the branch")
	}

	localExists := branchExists(workspace, branch)
	remoteExists := remoteBranchExists(workspace, "origin/"+branch)
	if (localExists || remoteExists) && !continuation {
		return branchCollisionError(branch, "a local or origin branch already exists")
	}
	if localExists || remoteExists {
		if WorkspaceHasChanges(workspace) || mergeInProgress(workspace) {
			return fmt.Errorf("cannot continue %s with dirty or unresolved workspace state; preserve it and retry from a clean workspace", branch)
		}
		if localExists {
			return RunGitChecked(workspace, "checkout", branch)
		}
		return RunGitChecked(workspace, "checkout", "-b", branch, "origin/"+branch)
	}

	if err := checkpointDirtyWorkspace(workspace, branch); err != nil {
		return err
	}

	if err := RunGitChecked(workspace, "checkout", config.BaseBranch); err != nil {
		return err
	}
	if err := RunGitChecked(workspace, "pull", "--rebase", "origin", config.BaseBranch); err != nil {
		return err
	}
	if err := RunGitChecked(workspace, "checkout", "-b", branch); err != nil {
		return err
	}
	return RunGitChecked(workspace, "push", "-u", "origin", branch)
}

func branchCollisionError(branch, reason string) error {
	return fmt.Errorf("cannot prepare branch %s: %s; keep the workspace and branch intact, then request continuation with matching assignment evidence or choose a new branch", branch, reason)
}

func pruneStaleWorktrees(workspace string) error {
	return RunGitChecked(workspace, "worktree", "prune")
}

func checkpointDirtyWorkspace(workspace string, nextBranch string) error {
	if !WorkspaceHasChanges(workspace) && !mergeInProgress(workspace) {
		return nil
	}

	current := CurrentBranchName(workspace)
	if current == "" || current == "HEAD" {
		current = "detached"
	}

	wipBranch := fmt.Sprintf(
		"wip/orchestrator/%s/%s/%d",
		SanitizeBranchPart(current),
		SanitizeBranchPart(nextBranch),
		time.Now().Unix(),
	)

	logx.Event("checkpointing dirty workspace %s on %s before switching to %s", workspace, wipBranch, nextBranch)

	if mergeInProgress(workspace) {
		_ = RunGitChecked(workspace, "merge", "--abort")
		if mergeInProgress(workspace) {
			return fmt.Errorf("workspace has unresolved merge state; manual cleanup required before switching tasks")
		}
	}

	if err := RunGitChecked(workspace, "checkout", "-b", wipBranch); err != nil {
		return err
	}
	if err := RunGitChecked(workspace, "add", "-A"); err != nil {
		return err
	}
	if WorkspaceHasStagedChanges(workspace) {
		if err := RunGitChecked(workspace, "commit", "-m", "WIP before switching to "+nextBranch); err != nil {
			return err
		}
		if err := RunGitChecked(workspace, "push", "-u", "origin", wipBranch); err != nil {
			return err
		}
		logx.Event("saved dirty workspace to %s", wipBranch)
		return nil
	}

	logx.Event("dirty workspace resolved without commit while switching to %s", nextBranch)
	return nil
}

func WorkspaceHasChanges(workspace string) bool {
	out, err := GitOutput(workspace, "status", "--porcelain")
	return err == nil && strings.TrimSpace(out) != ""
}

func WorkspaceHasStagedChanges(workspace string) bool {
	cmd := exec.Command("git", "diff", "--cached", "--quiet")
	cmd.Dir = workspace
	return cmd.Run() != nil
}

func mergeInProgress(workspace string) bool {
	out, err := GitOutput(workspace, "rev-parse", "-q", "--verify", "MERGE_HEAD")
	return err == nil && strings.TrimSpace(out) != ""
}

// MainCommitSubjects returns up to limit recent commit subject lines from the
// workspace's local origin/main ref, newest first. It reads the already-fetched
// ref and never fetches itself, so it adds no network I/O and cannot contend with
// an in-flight session's git operations. Returns nil on any git error (e.g. the
// ref was never fetched), so callers treat "unknown" as "nothing merged".
func MainCommitSubjects(workspace string, limit int) []string {
	out, err := GitOutput(workspace, "log", "origin/"+config.BaseBranch, fmt.Sprintf("-n%d", limit), "--format=%s")
	if err != nil {
		return nil
	}

	var subjects []string
	for _, line := range strings.Split(out, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			subjects = append(subjects, s)
		}
	}
	return subjects
}

// FetchBaseBranch refreshes the local origin/<base> ref used by merge
// reconciliation. Squash commits are new commits, so stale remote-tracking refs
// would otherwise make already-landed work look unmerged until another agent
// happens to fetch.
func FetchBaseBranch(workspace string) error {
	return RunGitChecked(workspace, "fetch", "origin", config.BaseBranch)
}

// MainContainsCommit reports whether commit is reachable from origin/<base>.
// It reads the workspace's already-fetched origin ref and does not fetch.
func MainContainsCommit(workspace string, commit string) bool {
	if strings.TrimSpace(commit) == "" {
		return false
	}
	cmd := exec.Command("git", "merge-base", "--is-ancestor", commit, "origin/"+config.BaseBranch)
	cmd.Dir = workspace
	return cmd.Run() == nil
}

func GitOutput(workspace string, args ...string) (string, error) {
	CleanStaleIndexLock(workspace)
	cmd := exec.Command("git", args...)
	cmd.Dir = workspace
	out, err := cmd.Output()
	return string(out), err
}

func SanitizeBranchPart(value string) string {
	var b strings.Builder
	lastDash := false

	for _, r := range strings.ToLower(value) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case r == '/', r == '-', r == '_', r == '.':
			if !lastDash {
				b.WriteRune('-')
				lastDash = true
			}
		default:
			if !lastDash {
				b.WriteRune('-')
				lastDash = true
			}
		}
	}

	result := strings.Trim(b.String(), "-")
	if result == "" {
		return "unknown"
	}

	return strconv.Itoa(len(result)) + "-" + result
}

func RunGitChecked(workspace string, args ...string) error {
	CleanStaleIndexLock(workspace)
	logx.Event("git %s [%s]", strings.Join(args, " "), workspace)

	cmd := exec.Command("git", args...)
	cmd.Dir = workspace

	cmd.Stdout = logx.Writer{}
	cmd.Stderr = logx.Writer{}

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git %s failed: %w", strings.Join(args, " "), err)
	}

	return nil
}

func branchExists(dir string, branch string) bool {
	cmd := exec.Command("git", "show-ref", "--verify", "refs/heads/"+branch)
	cmd.Dir = dir
	return cmd.Run() == nil
}

func remoteBranchExists(dir string, ref string) bool {
	cmd := exec.Command("git", "show-ref", "--verify", "refs/remotes/"+ref)
	cmd.Dir = dir
	return cmd.Run() == nil
}

// LastCommitMessage returns the full commit message of the latest commit on branch (or HEAD).
func LastCommitMessage(workspace, branch string) (string, error) {
	ref := "HEAD"
	if branch != "" {
		ref = branch
	}
	return GitOutput(workspace, "log", "-1", "--pretty=format:%B", ref)
}

// CommitsAheadOfBase returns how many commits branch is ahead of origin/baseBranch.
func CommitsAheadOfBase(workspace, branch, baseBranch string) (int, error) {
	out, err := GitOutput(workspace, "rev-list", "--count", "origin/"+baseBranch+".."+branch)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// CommitAll stages all changes and creates a commit with the provided message.
func CommitAll(workspace, message string) error {
	if err := RunGitChecked(workspace, "add", "-A"); err != nil {
		return err
	}
	return RunGitChecked(workspace, "commit", "-m", message)
}

// RebaseOnto rebases the current branch onto upstream. If it fails, it aborts the rebase.
func RebaseOnto(workspace, upstream string) error {
	cmd := exec.Command("git", "rebase", upstream)
	cmd.Dir = workspace
	cmd.Stdout = logx.Writer{}
	cmd.Stderr = logx.Writer{}
	if err := cmd.Run(); err != nil {
		_ = RunGitChecked(workspace, "rebase", "--abort")
		return fmt.Errorf("git rebase %s failed: %w", upstream, err)
	}
	return nil
}

// SquashMergeAndPush checkouts baseBranch, pulls latest, squash-merges branch,
// commits with commitMessage, pushes to origin, and returns the resulting squash commit hash.
// It retries on concurrent push collisions and tolerates squash merges where the changes
// are already present on baseBranch.
func SquashMergeAndPush(workspace, branch, baseBranch, commitMessage string) (string, error) {
	const maxRetries = 3
	var lastErr error

	for attempt := 1; attempt <= maxRetries; attempt++ {
		if attempt > 1 {
			time.Sleep(time.Duration(attempt) * 500 * time.Millisecond)
			logx.Event("retrying squash merge and push for %s (attempt %d/%d)", branch, attempt, maxRetries)
			if err := RunGitChecked(workspace, "checkout", branch); err == nil {
				if err := RunGitChecked(workspace, "fetch", "origin", baseBranch); err == nil {
					_ = RunGitChecked(workspace, "rebase", "origin/"+baseBranch)
				}
			}
		}

		if err := RunGitChecked(workspace, "checkout", baseBranch); err != nil {
			lastErr = err
			continue
		}
		if err := RunGitChecked(workspace, "fetch", "origin", baseBranch); err != nil {
			lastErr = err
			continue
		}
		if err := RunGitChecked(workspace, "reset", "--hard", "origin/"+baseBranch); err != nil {
			lastErr = err
			continue
		}
		if err := RunGitChecked(workspace, "merge", "--squash", branch); err != nil {
			_ = RunGitChecked(workspace, "reset", "--hard", "HEAD")
			lastErr = err
			continue
		}
		if !WorkspaceHasStagedChanges(workspace) {
			logx.Event("squash merge of %s produced no new changes (already on %s)", branch, baseBranch)
			commitHash, err := GitOutput(workspace, "rev-parse", "HEAD")
			if err != nil {
				lastErr = err
				continue
			}
			return strings.TrimSpace(commitHash), nil
		}
		if err := RunGitChecked(workspace, "commit", "-m", commitMessage); err != nil {
			_ = RunGitChecked(workspace, "reset", "--hard", "HEAD")
			lastErr = err
			continue
		}
		commitHash, err := GitOutput(workspace, "rev-parse", "HEAD")
		if err != nil {
			lastErr = err
			continue
		}
		commitHash = strings.TrimSpace(commitHash)
		if err := RunGitChecked(workspace, "push", "origin", baseBranch); err != nil {
			_ = RunGitChecked(workspace, "reset", "--hard", "origin/"+baseBranch)
			lastErr = err
			continue
		}
		return commitHash, nil
	}
	return "", fmt.Errorf("squash merge or push failed after %d attempts: %w", maxRetries, lastErr)
}
