package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"ipmanlk/plume/internal/apperr"
	"ipmanlk/plume/internal/domain"
	"ipmanlk/plume/internal/port"
	"ipmanlk/plume/internal/store/sqlc"
)

type CommentStore struct {
	q *sqlc.Queries
}

func NewCommentStore(q *sqlc.Queries) *CommentStore {
	return &CommentStore{q: q}
}

var _ port.CommentRepository = (*CommentStore)(nil)

type commentCursor struct {
	CreatedAt string `json:"created_at"`
	ID        string `json:"id"`
}

func encodeCommentCursor(createdAt time.Time, id string) string {
	cursor, _ := json.Marshal(commentCursor{
		CreatedAt: createdAt.Format("2006-01-02 15:04:05.999999999"),
		ID:        id,
	})
	return base64.RawURLEncoding.EncodeToString(cursor)
}

func decodeCommentCursor(cursor string) (string, string, error) {
	if cursor == "" {
		return "", "", nil
	}

	data, err := base64.RawURLEncoding.DecodeString(cursor)
	if err == nil {
		var parsed commentCursor
		if json.Unmarshal(data, &parsed) == nil && parsed.CreatedAt != "" && parsed.ID != "" {
			if _, parseErr := time.Parse("2006-01-02 15:04:05.999999999", parsed.CreatedAt); parseErr == nil {
				return parsed.CreatedAt, parsed.ID, nil
			}
		}
	}

	// Accept legacy timestamp-only cursors during rolling upgrades. New
	// responses always include the ID tie-breaker.
	for _, layout := range timeLayouts {
		if parsed, parseErr := time.Parse(layout, cursor); parseErr == nil {
			return parsed.Format("2006-01-02 15:04:05.999999999"), "", nil
		}
	}
	if parsed, parseErr := time.Parse(time.RFC3339Nano, cursor); parseErr == nil {
		return parsed.Format("2006-01-02 15:04:05.999999999"), "", nil
	}
	return "", "", apperr.InvalidInput("invalid comment cursor")
}

func (s *CommentStore) GetByID(ctx context.Context, orgID, id string) (*domain.Comment, error) {
	c, err := s.q.GetCommentByID(ctx, sqlc.GetCommentByIDParams{ID: id, OrgID: orgID})
	if err != nil {
		return nil, mapScanErr(err)
	}
	return commentByIDRowToDomain(c), nil
}

func (s *CommentStore) ListByTask(ctx context.Context, filter domain.CommentFilter) (*domain.CommentListResult, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	beforeCreatedAt, beforeID, err := decodeCommentCursor(filter.BeforeCursor)
	if err != nil {
		return nil, fmt.Errorf("decode comment cursor: %w", err)
	}
	var beforeIDPtr *string
	if beforeID != "" {
		beforeIDPtr = &beforeID
	}
	rows, err := s.q.ListCommentsByTask(ctx, sqlc.ListCommentsByTaskParams{
		TaskID:          filter.TaskID,
		OrgID:           filter.OrgID,
		BeforeCreatedAt: beforeCreatedAt,
		BeforeID:        beforeIDPtr,
		Limit:           int64(limit),
	})
	if err != nil {
		return nil, err
	}
	items := make([]*domain.Comment, len(rows))
	for i, r := range rows {
		items[i] = commentListRowToDomain(r)
	}
	// Rows are DESC (newest first). Reverse to ASC for display.
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	result := &domain.CommentListResult{Items: items}
	if len(items) == limit {
		result.HasMore = true
		result.NextCursor = encodeCommentCursor(items[0].CreatedAt, items[0].ID)
	}
	return result, nil
}

func (s *CommentStore) Create(ctx context.Context, comment *domain.Comment) error {
	return s.q.CreateComment(ctx, sqlc.CreateCommentParams{
		ID:        comment.ID,
		OrgID:     comment.OrgID,
		TaskID:    comment.TaskID,
		ProjectID: comment.ProjectID,
		AuthorID:  comment.AuthorID,
		Content:   comment.Content,
		ParentID:  comment.ParentID,
	})
}

func (s *CommentStore) Update(ctx context.Context, comment *domain.Comment) error {
	return s.q.UpdateComment(ctx, sqlc.UpdateCommentParams{
		Content: comment.Content,
		ID:      comment.ID,
		OrgID:   comment.OrgID,
	})
}

func (s *CommentStore) SoftDelete(ctx context.Context, orgID, id string) error {
	return s.q.SoftDeleteComment(ctx, sqlc.SoftDeleteCommentParams{ID: id, OrgID: orgID})
}

func commentByIDRowToDomain(c sqlc.GetCommentByIDRow) *domain.Comment {
	return &domain.Comment{
		ID:              c.ID,
		OrgID:           c.OrgID,
		TaskID:          c.TaskID,
		ProjectID:       c.ProjectID,
		AuthorID:        c.AuthorID,
		Content:         c.Content,
		ParentID:        c.ParentID,
		CreatedAt:       parseTime(c.CreatedAt),
		UpdatedAt:       parseTime(c.UpdatedAt),
		EditedAt:        parseTimePtr(c.EditedAt),
		DeletedAt:       parseTimePtr(c.DeletedAt),
		AuthorName:      c.AuthorName,
		AuthorEmail:     c.AuthorEmail,
		AuthorAvatarURL: c.AuthorAvatarUrl,
	}
}

func commentListRowToDomain(r sqlc.ListCommentsByTaskRow) *domain.Comment {
	return &domain.Comment{
		ID:              r.ID,
		OrgID:           r.OrgID,
		TaskID:          r.TaskID,
		ProjectID:       r.ProjectID,
		AuthorID:        r.AuthorID,
		Content:         r.Content,
		ParentID:        r.ParentID,
		CreatedAt:       parseTime(r.CreatedAt),
		UpdatedAt:       parseTime(r.UpdatedAt),
		EditedAt:        parseTimePtr(r.EditedAt),
		DeletedAt:       parseTimePtr(r.DeletedAt),
		AuthorName:      r.AuthorName,
		AuthorEmail:     r.AuthorEmail,
		AuthorAvatarURL: r.AuthorAvatarUrl,
	}
}
