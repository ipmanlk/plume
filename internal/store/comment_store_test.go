package store

import (
	"testing"

	"ipmanlk/plume/internal/domain"
	"ipmanlk/plume/internal/store/sqlc"
)

func TestCommentStore_ListByTaskCursorAdvancesWithinSameTimestamp(t *testing.T) {
	ctx, _, conn, ids := setupTimeEntryStoreTest(t)
	commentStore := NewCommentStore(sqlc.New(conn))

	for _, id := range []string{"comment-a", "comment-b"} {
		if err := commentStore.Create(ctx, &domain.Comment{
			ID:        id,
			OrgID:     ids.org,
			TaskID:    ids.taskA,
			ProjectID: "proj-1",
			AuthorID:  ids.user,
			Content:   id,
		}); err != nil {
			t.Fatalf("Create(%s): %v", id, err)
		}
	}

	firstPage, err := commentStore.ListByTask(ctx, domain.CommentFilter{
		OrgID: ids.org, TaskID: ids.taskA, Limit: 1,
	})
	if err != nil {
		t.Fatalf("ListByTask(first page): %v", err)
	}
	if len(firstPage.Items) != 1 || !firstPage.HasMore {
		t.Fatalf("first page = %+v, want one item and has_more", firstPage)
	}

	secondPage, err := commentStore.ListByTask(ctx, domain.CommentFilter{
		OrgID: ids.org, TaskID: ids.taskA, Limit: 1,
		BeforeCursor: firstPage.NextCursor,
	})
	if err != nil {
		t.Fatalf("ListByTask(second page): %v", err)
	}
	if len(secondPage.Items) != 1 {
		t.Fatalf("second page = %+v, want one older comment", secondPage)
	}
	if secondPage.Items[0].ID == firstPage.Items[0].ID {
		t.Fatalf("cursor did not advance: page one and page two both returned %q", firstPage.Items[0].ID)
	}
}
