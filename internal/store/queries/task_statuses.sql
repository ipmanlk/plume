-- name: ListStatusesByProject :many
SELECT id, project_id, name, color, position, category, is_default
FROM task_statuses
WHERE project_id = ?
ORDER BY position ASC;

-- name: GetStatusByID :one
SELECT id, project_id, name, color, position, category, is_default
FROM task_statuses
WHERE id = ?;

-- name: GetTaskStatusCategory :one
SELECT category
FROM task_statuses
WHERE id = ?;

-- name: CreateStatus :exec
INSERT INTO task_statuses (id, project_id, name, color, position, category, is_default)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: UpdateStatus :exec
UPDATE task_statuses
SET name = ?, color = ?, position = ?, category = ?
WHERE id = ? AND project_id = ?;

-- name: SyncTaskCompletionForStatusCategory :exec
UPDATE tasks
SET completed_at = CASE
        WHEN @was_completed = 0 AND @will_be_completed = 1 THEN datetime('now')
        WHEN @was_completed = 1 AND @will_be_completed = 0 THEN NULL
        ELSE completed_at
    END,
    updated_at = CASE
        WHEN @was_completed != @will_be_completed THEN datetime('now')
        ELSE updated_at
    END
WHERE status_id = @status_id;

-- name: DeleteStatus :exec
DELETE FROM task_statuses
WHERE id = ? AND project_id = ?;

-- name: ReassignTasksOnStatusDelete :exec
UPDATE tasks
SET status_id = @new_status_id
WHERE status_id = @old_status_id AND project_id = @project_id;

-- name: CountTasksByStatus :one
SELECT COUNT(*) FROM tasks WHERE status_id = ? AND project_id = ?;

-- name: GetMaxStatusPosition :one
SELECT COALESCE(MAX(position), -1) FROM task_statuses WHERE project_id = ?;
