package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"ipmanlk/plume/internal/apperr"
	"ipmanlk/plume/internal/domain"
	"ipmanlk/plume/internal/port"

	"github.com/google/uuid"
)

// TaskDependencyService manages task blocking relationships.
//
// Semantics: Add(taskID, blocksTaskID) records that taskID is blocked by
// blocksTaskID (blocksTaskID must complete first). The service prevents
// self-dependencies and cycles of any length.
type TaskDependencyService struct {
	depRepo      port.TaskDependencyRepository
	taskRepo     port.TaskRepository
	access       port.AccessChecker
	activityRepo port.TaskActivityRepository
	broadcaster  port.Broadcaster
	addMu        sync.Mutex
}

func NewTaskDependencyService(depRepo port.TaskDependencyRepository, taskRepo port.TaskRepository, access port.AccessChecker, activityRepo port.TaskActivityRepository, broadcaster port.Broadcaster) *TaskDependencyService {
	return &TaskDependencyService{depRepo: depRepo, taskRepo: taskRepo, access: access, activityRepo: activityRepo, broadcaster: broadcaster}
}

var _ port.TaskDependencyService = (*TaskDependencyService)(nil)

// Add records that taskID is blocked by blocksTaskID. Both tasks must exist
// in the caller's org; adding an edge that would create a cycle is rejected.
func (s *TaskDependencyService) Add(ctx context.Context, userID, orgID, taskID, blocksTaskID string) error {
	// Keep the cycle check and edge insertion together with respect to other
	// additions in this process, so simultaneous requests cannot each pass a
	// stale graph check and create a cycle.
	s.addMu.Lock()
	defer s.addMu.Unlock()

	if s.access != nil {
		if err := s.access.RequireTaskAccess(ctx, userID, orgID, taskID, domain.PermTaskEdit); err != nil {
			return err
		}
	}
	if taskID == blocksTaskID {
		return apperr.InvalidInput("a task cannot block itself")
	}
	// Verify both tasks exist in the caller's org.
	if _, err := s.taskRepo.GetByIDAndOrg(ctx, orgID, taskID); err != nil {
		return apperr.NotFound("task", err)
	}
	blockingTask, err := s.taskRepo.GetByIDAndOrg(ctx, orgID, blocksTaskID)
	if err != nil {
		return apperr.NotFound("blocking task", err)
	}
	if s.access != nil {
		if err := s.access.RequireTaskAccess(ctx, userID, orgID, blockingTask.ID, domain.PermTaskView); err != nil {
			return err
		}
	}
	// Adding taskID → blocksTaskID closes a cycle if blocksTaskID already
	// reaches taskID through its blockers.
	createsCycle, err := s.createsCycle(ctx, taskID, blocksTaskID)
	if err != nil {
		return fmt.Errorf("check cycle: %w", err)
	}
	if createsCycle {
		return apperr.InvalidInput("this would create a circular dependency")
	}
	if err := s.depRepo.Add(ctx, taskID, blocksTaskID); err != nil {
		return err
	}

	// Record activity best-effort.
	if s.activityRepo != nil {
		task, err := s.taskRepo.GetByIDAndOrg(ctx, orgID, taskID)
		if err == nil {
			_ = s.activityRepo.Create(ctx, &domain.TaskActivity{
				ID:        uuid.New().String(),
				TaskID:    taskID,
				OrgID:     orgID,
				ProjectID: task.ProjectID,
				ActorID:   userID,
				Action:    domain.ActivityDependencyAdded,
				Field:     "dependency",
				OldValue:  "",
				NewValue:  blockingTask.Title,
				CreatedAt: time.Now(),
			})
			s.broadcastTaskActivity(ctx, orgID, task.ProjectID, taskID)
		}
	}

	return nil
}

// createsCycle reports whether adding taskID → blocksTaskID would create a
// cycle. Dependencies point from a blocked task to the task it waits on, so
// the new edge closes a cycle exactly when taskID is reachable from
// blocksTaskID by following existing blocker edges.
func (s *TaskDependencyService) createsCycle(ctx context.Context, taskID, blocksTaskID string) (bool, error) {
	pending := []string{blocksTaskID}
	visited := make(map[string]struct{})
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if current == taskID {
			return true, nil
		}
		if _, ok := visited[current]; ok {
			continue
		}
		visited[current] = struct{}{}

		blockers, err := s.depRepo.ListBlocking(ctx, current)
		if err != nil {
			return false, err
		}
		for _, blocker := range blockers {
			if blocker != nil {
				pending = append(pending, blocker.ID)
			}
		}
	}
	return false, nil
}

// Remove drops a blocking edge.
func (s *TaskDependencyService) Remove(ctx context.Context, userID, orgID, taskID, blocksTaskID string) error {
	if s.access != nil {
		if err := s.access.RequireTaskAccess(ctx, userID, orgID, taskID, domain.PermTaskEdit); err != nil {
			return err
		}
	}
	if _, err := s.taskRepo.GetByIDAndOrg(ctx, orgID, taskID); err != nil {
		return apperr.NotFound("task", err)
	}

	// The blocking task may belong to a different project. Require view
	// access before removing the edge so callers cannot manipulate hidden
	// dependencies or learn the other task's title through activity history.
	blockingTask, err := s.taskRepo.GetByIDAndOrg(ctx, orgID, blocksTaskID)
	if err != nil {
		return apperr.NotFound("blocking task", err)
	}
	if s.access != nil {
		if err := s.access.RequireTaskAccess(ctx, userID, orgID, blockingTask.ID, domain.PermTaskView); err != nil {
			return err
		}
	}
	blockingTitle := blockingTask.Title

	if err := s.depRepo.Remove(ctx, taskID, blocksTaskID); err != nil {
		return err
	}

	// Record activity best-effort.
	if s.activityRepo != nil && blockingTitle != "" {
		task, err := s.taskRepo.GetByIDAndOrg(ctx, orgID, taskID)
		if err == nil {
			_ = s.activityRepo.Create(ctx, &domain.TaskActivity{
				ID:        uuid.New().String(),
				TaskID:    taskID,
				OrgID:     orgID,
				ProjectID: task.ProjectID,
				ActorID:   userID,
				Action:    domain.ActivityDependencyRemoved,
				Field:     "dependency",
				OldValue:  blockingTitle,
				NewValue:  "",
				CreatedAt: time.Now(),
			})
			s.broadcastTaskActivity(ctx, orgID, task.ProjectID, taskID)
		}
	}

	return nil
}

func (s *TaskDependencyService) broadcastTaskActivity(ctx context.Context, orgID, projectID, taskID string) {
	if s.broadcaster == nil {
		return
	}
	_ = s.broadcaster.Broadcast(
		domain.RoomKeyProject(orgID, projectID),
		string(domain.WsTypeTaskActivityRecorded),
		map[string]any{"task_id": taskID},
	)
}

// ListBlocking returns the tasks blocking the given task. Viewers and guests
// must hold a project membership granting task:view on the task's project.
func (s *TaskDependencyService) ListBlocking(ctx context.Context, userID, orgID, taskID string) ([]*domain.Task, error) {
	if _, err := s.taskRepo.GetByIDAndOrg(ctx, orgID, taskID); err != nil {
		return nil, apperr.NotFound("task", err)
	}
	if s.access != nil {
		if err := s.access.RequireTaskAccess(ctx, userID, orgID, taskID, domain.PermTaskView); err != nil {
			return nil, err
		}
	}
	tasks, err := s.depRepo.ListBlocking(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return s.filterAccessibleTasks(ctx, userID, orgID, tasks), nil
}

// ListBlocked returns the tasks that the given task is blocking. Viewers and
// guests must hold a project membership granting task:view.
func (s *TaskDependencyService) ListBlocked(ctx context.Context, userID, orgID, taskID string) ([]*domain.Task, error) {
	if _, err := s.taskRepo.GetByIDAndOrg(ctx, orgID, taskID); err != nil {
		return nil, apperr.NotFound("task", err)
	}
	if s.access != nil {
		if err := s.access.RequireTaskAccess(ctx, userID, orgID, taskID, domain.PermTaskView); err != nil {
			return nil, err
		}
	}
	tasks, err := s.depRepo.ListBlocked(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return s.filterAccessibleTasks(ctx, userID, orgID, tasks), nil
}

// filterAccessibleTasks prevents dependency edges from exposing task data
// across project boundaries when the caller cannot view the other project.
func (s *TaskDependencyService) filterAccessibleTasks(ctx context.Context, userID, orgID string, tasks []*domain.Task) []*domain.Task {
	if s.access == nil {
		return tasks
	}
	visible := make([]*domain.Task, 0, len(tasks))
	for _, task := range tasks {
		if err := s.access.RequireTaskAccess(ctx, userID, orgID, task.ID, domain.PermTaskView); err == nil {
			visible = append(visible, task)
		}
	}
	return visible
}
