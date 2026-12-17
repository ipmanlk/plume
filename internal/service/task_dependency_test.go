package service

import (
	"context"
	"errors"
	"testing"

	"ipmanlk/plume/internal/apperr"
	"ipmanlk/plume/internal/domain"
)

func TestTaskDependencyService_Add_RejectsSelfAndLongCycle(t *testing.T) {
	taskRepo := newMockTaskRepo()
	depRepo := newMockTaskDepRepo()
	svc := NewTaskDependencyService(depRepo, taskRepo, nil, nil, nil)

	taskRepo.tasksByID["t-a"] = &domain.Task{ID: "t-a", OrgID: "org-1", ProjectID: "proj-1"}
	taskRepo.tasksByID["t-b"] = &domain.Task{ID: "t-b", OrgID: "org-1", ProjectID: "proj-1"}
	taskRepo.tasksByID["t-c"] = &domain.Task{ID: "t-c", OrgID: "org-1", ProjectID: "proj-1"}

	// Self-dependency.
	if err := svc.Add(context.Background(), "", "org-1", "t-a", "t-a"); !errors.Is(err, apperr.ErrInvalidInput) {
		t.Errorf("self-add err = %v, want ErrInvalidInput", err)
	}

	// t-a is blocked by t-b (A waits on B).
	if err := svc.Add(context.Background(), "", "org-1", "t-a", "t-b"); err != nil {
		t.Fatalf("Add t-a<-t-b: %v", err)
	}
	// Now try the reverse (t-b blocked by t-a): must be rejected as a cycle.
	if err := svc.Add(context.Background(), "", "org-1", "t-b", "t-a"); !errors.Is(err, apperr.ErrInvalidInput) {
		t.Errorf("cycle add err = %v, want ErrInvalidInput", err)
	}

	// Extend the graph to a three-task cycle. Each edge is individually
	// non-reversing, but the final edge would deadlock all three tasks.
	if err := svc.Add(context.Background(), "", "org-1", "t-b", "t-c"); err != nil {
		t.Fatalf("Add t-b<-t-c: %v", err)
	}
	if err := svc.Add(context.Background(), "", "org-1", "t-c", "t-a"); !errors.Is(err, apperr.ErrInvalidInput) {
		t.Errorf("long cycle add err = %v, want ErrInvalidInput", err)
	}
}

func TestTaskDependencyService_RemoveRequiresAccessToBlockingTask(t *testing.T) {
	taskRepo := newMockTaskRepo()
	taskRepo.tasksByID["task-a"] = &domain.Task{ID: "task-a", OrgID: "org-1", ProjectID: "project-a"}
	taskRepo.tasksByID["task-b"] = &domain.Task{
		ID: "task-b", OrgID: "org-1", ProjectID: "project-b", Title: "Confidential task",
	}
	depRepo := newMockTaskDepRepo()
	if err := depRepo.Add(context.Background(), "task-a", "task-b"); err != nil {
		t.Fatal(err)
	}
	activityRepo := newMockTaskActivityRepo()
	access := dependencyAccessChecker{visibleTaskIDs: map[string]bool{"task-a": true}}
	svc := NewTaskDependencyService(depRepo, taskRepo, access, activityRepo, nil)

	err := svc.Remove(context.Background(), "viewer", "org-1", "task-a", "task-b")
	if !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("Remove error = %v, want ErrForbidden for inaccessible blocking task", err)
	}
	if !depRepo.edges["task-a"]["task-b"] {
		t.Fatal("inaccessible dependency was removed")
	}
	if len(activityRepo.entries) != 0 {
		t.Fatalf("recorded activity for inaccessible task: %+v", activityRepo.entries)
	}
}

type dependencyAccessChecker struct {
	visibleTaskIDs map[string]bool
}

func (a dependencyAccessChecker) RequireProjectAccess(context.Context, string, string, string, domain.Permission) error {
	return nil
}

func (a dependencyAccessChecker) RequireTaskAccess(_ context.Context, _, _, taskID string, _ domain.Permission) error {
	if !a.visibleTaskIDs[taskID] {
		return apperr.ErrForbidden
	}
	return nil
}

func (a dependencyAccessChecker) RequireOrgAccess(context.Context, string, string, domain.Permission) error {
	return nil
}

// mockTaskDepRepo is an in-memory TaskDependencyRepository for service tests.
type mockTaskDepRepo struct {
	// edges: taskID -> set of blocksTaskID
	edges map[string]map[string]bool
}

func newMockTaskDepRepo() *mockTaskDepRepo {
	return &mockTaskDepRepo{edges: make(map[string]map[string]bool)}
}

func (m *mockTaskDepRepo) Add(_ context.Context, taskID, blocksTaskID string) error {
	if m.edges[taskID] == nil {
		m.edges[taskID] = make(map[string]bool)
	}
	m.edges[taskID][blocksTaskID] = true
	return nil
}

func (m *mockTaskDepRepo) Remove(_ context.Context, taskID, blocksTaskID string) error {
	if s, ok := m.edges[taskID]; ok {
		delete(s, blocksTaskID)
	}
	return nil
}

func (m *mockTaskDepRepo) ListBlocking(_ context.Context, taskID string) ([]*domain.Task, error) {
	out := []*domain.Task{}
	for b := range m.edges[taskID] {
		out = append(out, &domain.Task{ID: b})
	}
	return out, nil
}

func (m *mockTaskDepRepo) ListBlocked(_ context.Context, taskID string) ([]*domain.Task, error) {
	out := []*domain.Task{}
	for taskID2, blocks := range m.edges {
		if blocks[taskID] {
			out = append(out, &domain.Task{ID: taskID2})
		}
	}
	return out, nil
}
