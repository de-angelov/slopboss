package board

import (
	"os"
	"strings"
	"testing"

	"github.com/de-angelov/slopboss/internal/config"
)

func TestAssignIsAtomicAndIdempotent(t *testing.T) {
	withBoardFiles(t, t.TempDir())
	writeBoard(t, config.BacklogFile, "# BACKLOG\n\n## Backlog\n\n### First\nTask ID: A\nCategory: AFK\nOwner: Unassigned\nBranch: agent/1/first\nStatus: Backlog\nDependencies: none\n\n### Second\nTask ID: B\nCategory: AFK\nOwner: Unassigned\nBranch: agent/1/second\nStatus: Backlog\nDependencies: none\n")
	first, err := Assign("A", config.DevAgentRole(1))
	if err != nil {
		t.Fatal(err)
	}
	if first.Owner != config.DevAgentRole(1) || first.Status != "In Progress" {
		t.Fatalf("assignment = %#v", first)
	}
	if _, err = Assign("A", config.DevAgentRole(1)); err != nil {
		t.Fatalf("repeat failed: %v", err)
	}
	if _, err = Assign("B", config.DevAgentRole(1)); err == nil || !strings.Contains(err.Error(), "active work") {
		t.Fatalf("occupied worker accepted: %v", err)
	}
}

func TestAssignRejectsHumanWorkAndUnfinishedDependencies(t *testing.T) {
	withBoardFiles(t, t.TempDir())
	writeBoard(t, config.BacklogFile, "# BACKLOG\n\n## Backlog\n\n### Human\nTask ID: H\nCategory: HITL\nOwner: Unassigned\nStatus: Backlog\n\n### Dependent\nTask ID: D\nCategory: AFK\nOwner: Unassigned\nStatus: Backlog\nDependencies: MISSING\n")
	for _, id := range []string{"H", "D"} {
		if _, err := Assign(id, config.DevAgentRole(1)); err == nil {
			t.Errorf("assigned %s", id)
		}
	}
}

func TestAssignRejectsUnsafeOrSharedBranchesWithoutChangingBoard(t *testing.T) {
	tests := []struct {
		name, branch, other string
	}{
		{"unassigned", "Unassigned", ""},
		{"none", "none", ""},
		{"invalid ref", "bad..ref", ""},
		{"shared active branch", "agent/2/shared", "agent/2/shared"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withBoardFiles(t, t.TempDir())
			writeBoard(t, config.BacklogFile, "# BACKLOG\n\n## Backlog\n\n### Candidate\nTask ID: C\nCategory: AFK\nOwner: Unassigned\nBranch: "+tt.branch+"\nStatus: Backlog\nDependencies: none\n")
			if tt.other != "" {
				writeBoard(t, config.TasksFile, "# TASKS\n\n## Dev Agent 2 In Progress\n\n### Existing\nTask ID: E\nCategory: AFK\nOwner: Dev Agent 2\nBranch: "+tt.other+"\nStatus: In Progress\n")
			}
			beforeBacklog, _ := os.ReadFile(config.BacklogFile)
			beforeTasks, _ := os.ReadFile(config.TasksFile)
			if _, err := Assign("C", config.DevAgentRole(1)); err == nil {
				t.Fatal("unsafe branch was assigned")
			}
			afterBacklog, _ := os.ReadFile(config.BacklogFile)
			afterTasks, _ := os.ReadFile(config.TasksFile)
			if string(beforeBacklog) != string(afterBacklog) || string(beforeTasks) != string(afterTasks) {
				t.Fatal("failed assignment changed board")
			}
		})
	}
}

func TestAssignAcceptsValidDistinctBranch(t *testing.T) {
	withBoardFiles(t, t.TempDir())
	writeBoard(t, config.BacklogFile, "# BACKLOG\n\n## Backlog\n\n### Candidate\nTask ID: C\nCategory: AFK\nOwner: Unassigned\nBranch: agent/1/candidate\nStatus: Backlog\nDependencies: none\n")
	writeBoard(t, config.TasksFile, "# TASKS\n\n## Dev Agent 2 In Progress\n\n### Existing\nTask ID: E\nCategory: AFK\nOwner: Dev Agent 2\nBranch: agent/2/existing\nStatus: In Progress\n")
	got, err := Assign("C", config.DevAgentRole(1))
	if err != nil {
		t.Fatal(err)
	}
	if got.Branch != "agent/1/candidate" || got.Owner != config.DevAgentRole(1) {
		t.Fatalf("assigned task = %#v", got)
	}
}
