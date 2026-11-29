package orchestrator

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/de-angelov/slopboss/internal/board"
	"github.com/de-angelov/slopboss/internal/config"
	"github.com/de-angelov/slopboss/internal/git"
	"github.com/de-angelov/slopboss/internal/logx"
)

var mergeTrainMu sync.Mutex
var setLandingBoardTask = board.Set

// FormatCommitMessage formats a commit message for the merge train.
// It ensures the subject starts with "TASK-ID: " and preserves all author body paragraphs.
func FormatCommitMessage(taskID, taskTitle, rawMsg string) string {
	rawMsg = strings.TrimSpace(rawMsg)
	if rawMsg == "" {
		return fmt.Sprintf("%s: %s\n\n(Auto-committed by Slopboss controller after passing verification)", taskID, taskTitle)
	}

	upperID := strings.ToUpper(strings.TrimSpace(taskID))
	upperRaw := strings.ToUpper(rawMsg)

	// Already starts with task ID
	if strings.HasPrefix(upperRaw, upperID+":") || strings.HasPrefix(upperRaw, upperID+" ") {
		return rawMsg
	}

	lines := strings.Split(rawMsg, "\n")
	first := strings.TrimSpace(lines[0])
	lines[0] = fmt.Sprintf("%s: %s", taskID, first)
	return strings.Join(lines, "\n")
}

// RunCommandInWorkspace executes a shell command string in workspace with a timeout
// and isolated process group to prevent orphaned background processes.
func RunCommandInWorkspace(ctx context.Context, workspace, command string) error {
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "bash", "-lc", command)
	cmd.Dir = workspace
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 5 * time.Second
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		time.AfterFunc(2*time.Second, func() {
			if cmd.Process != nil {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
		})
		return nil
	}
	cmd.Stdout = logx.Writer{}
	cmd.Stderr = logx.Writer{}

	if err := cmd.Run(); err != nil {
		if runCtx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("command timed out after 10m: %s", command)
		}
		return fmt.Errorf("command failed: %s (%w)", command, err)
	}
	return nil
}

// LandCompletedTask executes the hybrid merge train pipeline on a completed dev agent workspace.
func LandCompletedTask(ctx context.Context, task board.Task, role, workspace string) (SessionOutcome, string) {
	if task.ID == "" || task.Branch == "" {
		return sessionFailed, "task is missing ID or branch"
	}

	mergeTrainMu.Lock()
	defer mergeTrainMu.Unlock()

	logx.Event("merge train: evaluating %s on branch %s (%s)", task.ID, task.Branch, role)

	// A prior attempt may have pushed the squash commit and then failed while
	// updating the board. Reconcile against the configured remote before looking
	// at the task branch, which may already be behind the landed commit.
	if err := git.FetchBaseBranch(workspace); err != nil {
		return sessionFailed, fmt.Sprintf("failed to fetch origin/%s for landing recovery: %v", config.BaseBranch, err)
	}
	if commitHash, ok, err := landedTaskCommit(workspace, task.ID, config.BaseBranch); err != nil {
		return sessionFailed, fmt.Sprintf("failed to inspect origin/%s for prior landing of %s: %v", config.BaseBranch, task.ID, err)
	} else if ok {
		evidence := fmt.Sprintf("Controller landing recovery evidence:\n- Reconciled previously landed squash commit %s from origin/%s for %s.", commitHash, config.BaseBranch, task.ID)
		today := time.Now().Format("2006-01-02")
		_, err = board.Set(task.ID, board.Update{File: "archive", Section: "Done", Status: "Done", Completed: today, Note: evidence})
		if err != nil {
			return sessionFailed, fmt.Sprintf("%s (archive update failed: %v)", evidence, err)
		}
		return sessionCompleted, evidence
	}

	verificationCmd, err := board.ParseVerification(task.Body)
	if err != nil {
		return sessionFailed, fmt.Sprintf("invalid verification for %s: %v", task.ID, err)
	}

	// Step 1: Check if workspace has uncommitted changes.
	if git.WorkspaceHasChanges(workspace) {
		if verificationCmd == "" {
			return sessionFailed, "workspace has uncommitted changes but task has no verification command"
		}
		logx.Event("merge train: running verification on dirty workspace for %s: %s", task.ID, verificationCmd)
		if err := RunCommandInWorkspace(ctx, workspace, verificationCmd); err != nil {
			return sessionFailed, fmt.Sprintf("uncommitted changes failed verification: %v", err)
		}
		fallbackMsg := FormatCommitMessage(task.ID, task.Title, "")
		if err := git.CommitAll(workspace, fallbackMsg); err != nil {
			return sessionFailed, fmt.Sprintf("failed to auto-commit verified changes: %v", err)
		}
		logx.Event("merge train: auto-committed dirty changes for %s after verification passed", task.ID)
	}

	// Step 2: Check if branch has commits ahead of origin/baseBranch.
	ahead, err := git.CommitsAheadOfBase(workspace, task.Branch, config.BaseBranch)
	if err != nil {
		return sessionFailed, fmt.Sprintf("failed to determine commits ahead of origin/%s: %v", config.BaseBranch, err)
	}
	if ahead == 0 {
		// Zero-commit task (e.g. audit, investigation, or characterization where findings
		// are recorded in the task prose or no code diff was required).
		if verificationCmd != "" {
			logx.Event("merge train: running verification for zero-commit task %s: %s", task.ID, verificationCmd)
			if err := RunCommandInWorkspace(ctx, workspace, verificationCmd); err != nil {
				return sessionFailed, fmt.Sprintf("zero-commit task %s failed verification: %v", task.ID, err)
			}
		}
		verificationEvidence := "Verification: not configured (not run)."
		if verificationCmd != "" {
			verificationEvidence = fmt.Sprintf("Verification: `%s` passed.", verificationCmd)
		}
		evidence := fmt.Sprintf("Controller audit evidence:\n- %s\n- Landing: zero commits ahead of origin/%s; no squash commit was created.", verificationEvidence, config.BaseBranch)
		today := time.Now().Format("2006-01-02")
		_, err = setLandingBoardTask(task.ID, board.Update{
			File:      "archive",
			Section:   "Done",
			Status:    "Done",
			Completed: today,
			Note:      evidence,
		})
		if err != nil {
			return sessionFailed, fmt.Sprintf("failed to archive zero-commit task %s: %v", task.ID, err)
		}
		logx.Event("merge train: completed zero-commit task %s and moved to archive", task.ID)
		return sessionCompleted, evidence
	}

	// Step 3: Extract author commit message.
	rawMsg, _ := git.LastCommitMessage(workspace, task.Branch)
	commitMsg := FormatCommitMessage(task.ID, task.Title, rawMsg)

	// Step 4: Fetch origin and rebase onto origin/baseBranch.
	if err := git.FetchBaseBranch(workspace); err != nil {
		return sessionFailed, fmt.Sprintf("failed to fetch origin/%s: %v", config.BaseBranch, err)
	}
	if err := git.RebaseOnto(workspace, "origin/"+config.BaseBranch); err != nil {
		return sessionFailed, fmt.Sprintf("rebase onto origin/%s failed: %v", config.BaseBranch, err)
	}

	// Step 5: Verification after rebase.
	if verificationCmd != "" {
		logx.Event("merge train: verifying rebased branch for %s: %s", task.ID, verificationCmd)
		if err := RunCommandInWorkspace(ctx, workspace, verificationCmd); err != nil {
			return sessionFailed, fmt.Sprintf("verification failed after rebase onto origin/%s: %v", config.BaseBranch, err)
		}
	}

	// Step 6: Push task branch and squash-merge to base branch.
	_ = git.RunGitChecked(workspace, "push", "-u", "origin", task.Branch, "--force-with-lease")

	commitHash, err := git.SquashMergeAndPush(workspace, task.Branch, config.BaseBranch, commitMsg)
	if err != nil {
		return sessionFailed, fmt.Sprintf("squash merge or push to %s failed: %v", config.BaseBranch, err)
	}
	verificationEvidence := "Verification: not configured (not run)."
	if verificationCmd != "" {
		verificationEvidence = fmt.Sprintf("Verification: `%s` passed after rebase.", verificationCmd)
	}
	evidence := fmt.Sprintf("Controller landing evidence:\n- %s\n- Landed squash commit %s on origin/%s.", verificationEvidence, commitHash, config.BaseBranch)

	// Step 7: Update board to archive.
	today := time.Now().Format("2006-01-02")
	_, err = setLandingBoardTask(task.ID, board.Update{
		File:      "archive",
		Section:   "Done",
		Status:    "Done",
		Completed: today,
		Note:      evidence,
	})
	if err != nil {
		logx.Event("merge train: landed on main (%s) but failed to update archive for %s: %v", commitHash, task.ID, err)
		return sessionFailed, fmt.Sprintf("%s (archive update failed: %v)", evidence, err)
	}

	logx.Event("merge train: successfully landed %s on %s (%s) and moved to archive", task.ID, config.BaseBranch, commitHash)
	return sessionCompleted, evidence
}

// landedTaskCommit finds the task's squash commit on the fetched configured
// remote base. The task ID prefix is the durable marker written by the merge
// train when it creates the squash commit.
func landedTaskCommit(workspace, taskID, baseBranch string) (string, bool, error) {
	out, err := git.GitOutput(workspace, "log", "origin/"+baseBranch, "--format=%H%x00%s")
	if err != nil {
		return "", false, err
	}
	prefix := strings.ToUpper(strings.TrimSpace(taskID)) + ":"
	for _, line := range strings.Split(out, "\n") {
		fields := strings.SplitN(line, "\x00", 2)
		if len(fields) == 2 && strings.HasPrefix(strings.ToUpper(fields[1]), prefix) {
			return strings.TrimSpace(fields[0]), true, nil
		}
	}
	return "", false, nil
}
