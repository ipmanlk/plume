package store

import (
	"testing"
	"time"

	"ipmanlk/plume/internal/domain"
	"ipmanlk/plume/internal/store/sqlc"
)

func TestNotificationPreferenceStore_FindDueNotificationsExcludesInactiveAssignees(t *testing.T) {
	ctx, _, conn, ids := setupTimeEntryStoreTest(t)
	prefStore := NewNotificationPreferenceStore(sqlc.New(conn))

	now := time.Now().UTC().Truncate(time.Second)
	dueAt := now.Add(time.Hour).Format("2006-01-02 15:04:05")
	mustExec(t, conn, `UPDATE tasks SET due_at = ? WHERE id = ?`, dueAt, ids.taskA)
	mustExec(t, conn, `INSERT INTO task_assignees (task_id, user_id) VALUES (?, ?)`, ids.taskA, ids.user)
	mustExec(t, conn, `UPDATE users SET is_active = 0 WHERE id = ?`, ids.user)

	rows, err := prefStore.FindDueNotifications(
		ctx,
		now.Add(-24*time.Hour),
		now,
		now.Add(24*time.Hour),
		string(domain.NotifTaskDueSoon),
		string(domain.NotifTaskOverdue),
	)
	if err != nil {
		t.Fatalf("FindDueNotifications: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("FindDueNotifications returned inactive assignee: %+v", rows)
	}
}
