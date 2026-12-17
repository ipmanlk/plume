package store

import (
	"context"
	"database/sql"

	"ipmanlk/plume/internal/domain"
	"ipmanlk/plume/internal/port"
	"ipmanlk/plume/internal/store/sqlc"
)

// AccountStore implements port.AccountRepository over sqlc. Accounts own the
// credential (password_hash) + globally-unique login key (email). See
// docs/api/workspaces.md.
type AccountStore struct {
	q  *sqlc.Queries
	db *sql.DB
}

func NewAccountStore(q *sqlc.Queries, db *sql.DB) *AccountStore {
	return &AccountStore{q: q, db: db}
}

var _ port.AccountRepository = (*AccountStore)(nil)

func accountToDomain(a sqlc.Account) domain.Account {
	return domain.Account{
		ID:           a.ID,
		Email:        a.Email,
		PasswordHash: a.PasswordHash,
		CreatedAt:    parseTime(a.CreatedAt),
		UpdatedAt:    parseTime(a.UpdatedAt),
	}
}

func (s *AccountStore) GetByEmail(ctx context.Context, email string) (*domain.Account, error) {
	a, err := s.q.GetAccountByEmail(ctx, email)
	if err != nil {
		return nil, mapScanErr(err)
	}
	d := accountToDomain(a)
	return &d, nil
}

func (s *AccountStore) GetByID(ctx context.Context, id string) (*domain.Account, error) {
	a, err := s.q.GetAccountByID(ctx, id)
	if err != nil {
		return nil, mapScanErr(err)
	}
	d := accountToDomain(a)
	return &d, nil
}

func (s *AccountStore) Create(ctx context.Context, account *domain.Account) error {
	return s.q.CreateAccount(ctx, sqlc.CreateAccountParams{
		ID:           account.ID,
		Email:        account.Email,
		PasswordHash: account.PasswordHash,
	})
}

func (s *AccountStore) UpdatePassword(ctx context.Context, id, passwordHash string) error {
	return s.q.UpdateAccountPassword(ctx, sqlc.UpdateAccountPasswordParams{
		ID:           id,
		PasswordHash: passwordHash,
	})
}

// UpdatePasswordAndRevokeSessions applies an account-wide credential change
// and deletes every session belonging to any of its workspace memberships in
// one transaction. A storage failure therefore cannot leave the new password
// active while old sessions remain valid.
func (s *AccountStore) UpdatePasswordAndRevokeSessions(ctx context.Context, accountID, passwordHash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	q := s.q.WithTx(tx)
	if err := q.UpdateAccountPassword(ctx, sqlc.UpdateAccountPasswordParams{
		ID:           accountID,
		PasswordHash: passwordHash,
	}); err != nil {
		return err
	}
	if err := q.DeleteAccountSessions(ctx, &accountID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *AccountStore) Exists(ctx context.Context) (bool, error) {
	return s.q.AccountExists(ctx)
}
