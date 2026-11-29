package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrepareBranchPreservesDirtyWorkspaceOnAssignedBranch(t *testing.T) {
	workspace := initGitWorkspace(t)
	runTestGit(t, workspace, "checkout", "-b", "agent/1/current-task")

	dirtyPath := filepath.Join(workspace, "work.txt")
	if err := os.WriteFile(dirtyPath, []byte("dirty work\n"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := PrepareBranchForAssignment(workspace, "agent/1/current-task", true); err != nil {
		t.Fatal(err)
	}

	if got := CurrentBranchName(workspace); got != "agent/1/current-task" {
		t.Fatalf("current branch = %q, want assigned branch", got)
	}

	status := runTestGitOutput(t, workspace, "status", "--porcelain")
	if !strings.Contains(status, "work.txt") {
		t.Fatalf("expected dirty work to remain in workspace, status = %q", status)
	}

	branches := runTestGitOutput(t, workspace, "branch", "--list", "wip/orchestrator/*")
	if strings.TrimSpace(branches) != "" {
		t.Fatalf("expected no WIP branch on restart, got %q", branches)
	}
}

func TestPrepareBranchRejectsUnknownLocalBranchAndPreservesDirtyWorkspace(t *testing.T) {
	workspace := initGitWorkspace(t)
	runTestGit(t, workspace, "branch", "agent/1/claimed")
	dirtyPath := filepath.Join(workspace, "work.txt")
	if err := os.WriteFile(dirtyPath, []byte("keep this\n"), 0644); err != nil {
		t.Fatal(err)
	}
	err := PrepareBranch(workspace, "agent/1/claimed")
	if err == nil || !strings.Contains(err.Error(), "continuation") {
		t.Fatalf("expected safe collision guidance, got %v", err)
	}
	if got := CurrentBranchName(workspace); got != "main" {
		t.Fatalf("branch changed to %q", got)
	}
	if got, _ := os.ReadFile(dirtyPath); string(got) != "keep this\n" {
		t.Fatalf("dirty work changed: %q", got)
	}
}

func TestPrepareBranchRejectsRemoteCollision(t *testing.T) {
	workspace := initGitWorkspace(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	cmd := exec.Command("git", "init", "--bare", remote)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("init bare remote: %v: %s", err, output)
	}
	runTestGit(t, workspace, "remote", "add", "origin", remote)
	runTestGit(t, workspace, "checkout", "-b", "agent/1/claimed")
	runTestGit(t, workspace, "push", "-u", "origin", "agent/1/claimed")
	runTestGit(t, workspace, "checkout", "main")
	err := PrepareBranch(workspace, "agent/1/claimed")
	if err == nil || !strings.Contains(err.Error(), "origin branch") {
		t.Fatalf("expected remote collision guidance, got %v", err)
	}
	if got := CurrentBranchName(workspace); got != "main" {
		t.Fatalf("branch changed to %q", got)
	}
}

func TestPrepareBranchContinuationChecksOutExistingBranch(t *testing.T) {
	workspace := initGitWorkspace(t)
	runTestGit(t, workspace, "checkout", "-b", "agent/1/continued")
	runTestGit(t, workspace, "checkout", "main")
	if err := PrepareBranchForAssignment(workspace, "agent/1/continued", true); err != nil {
		t.Fatal(err)
	}
	if got := CurrentBranchName(workspace); got != "agent/1/continued" {
		t.Fatalf("branch = %q", got)
	}
}

func TestPruneStaleWorktreesReleasesCheckedOutBranch(t *testing.T) {
	workspace := initGitWorkspace(t)
	runTestGit(t, workspace, "checkout", "-b", "agent/1/current-task")

	staleWorktree := filepath.Join(t.TempDir(), "repo-agent-1-main")
	runTestGit(t, workspace, "worktree", "add", staleWorktree, "main")
	if err := os.RemoveAll(staleWorktree); err != nil {
		t.Fatal(err)
	}

	if err := runTestGitErr(workspace, "checkout", "main"); err == nil {
		t.Fatal("expected checkout main to fail while stale worktree metadata owns main")
	}

	if err := pruneStaleWorktrees(workspace); err != nil {
		t.Fatal(err)
	}

	runTestGit(t, workspace, "checkout", "main")
}

func initGitWorkspace(t *testing.T) string {
	t.Helper()

	workspace := t.TempDir()
	runTestGit(t, workspace, "init", "-b", "main")
	runTestGit(t, workspace, "config", "user.email", "test@example.com")
	runTestGit(t, workspace, "config", "user.name", "Test User")

	readmePath := filepath.Join(workspace, "README.md")
	if err := os.WriteFile(readmePath, []byte("# Test\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, workspace, "add", "README.md")
	runTestGit(t, workspace, "commit", "-m", "initial")

	return workspace
}

func runTestGitErr(workspace string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = workspace
	return cmd.Run()
}

func runTestGit(t *testing.T, workspace string, args ...string) {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = workspace
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, output)
	}
}

func runTestGitOutput(t *testing.T, workspace string, args ...string) string {
	t.Helper()

	cmd := exec.Command("git", args...)
	cmd.Dir = workspace
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %s failed: %v", strings.Join(args, " "), err)
	}
	return string(output)
}

func TestLastCommitMessageAndCommitAll(t *testing.T) {
	workspace := initGitWorkspace(t)
	runTestGit(t, workspace, "checkout", "-b", "agent/1/test-task")

	newFile := filepath.Join(workspace, "hello.txt")
	if err := os.WriteFile(newFile, []byte("hello world\n"), 0644); err != nil {
		t.Fatal(err)
	}

	wantMsg := "TASK-999: add hello\n\nDetailed rationale for hello."
	if err := CommitAll(workspace, wantMsg); err != nil {
		t.Fatalf("CommitAll failed: %v", err)
	}

	gotMsg, err := LastCommitMessage(workspace, "agent/1/test-task")
	if err != nil {
		t.Fatalf("LastCommitMessage failed: %v", err)
	}

	if strings.TrimSpace(gotMsg) != wantMsg {
		t.Fatalf("LastCommitMessage() = %q, want %q", gotMsg, wantMsg)
	}
}

func TestCleanStaleIndexLock(t *testing.T) {
	workspace := initGitWorkspace(t)
	lockPath := filepath.Join(workspace, ".git", "index.lock")

	// 1. Fresh lock (< 30s) should NOT be removed
	if err := os.WriteFile(lockPath, []byte(""), 0644); err != nil {
		t.Fatal(err)
	}
	CleanStaleIndexLock(workspace)
	if _, err := os.Stat(lockPath); os.IsNotExist(err) {
		t.Fatal("expected fresh index.lock to NOT be removed")
	}

	// 2. Stale lock (> 30s) should be removed
	oldTime := time.Now().Add(-60 * time.Second)
	if err := os.Chtimes(lockPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	CleanStaleIndexLock(workspace)
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatal("expected stale index.lock to be removed")
	}
}
