package store

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"ipmanlk/plume/internal/store/sqlc"
)

func setupAccountStoreFixture(t *testing.T) (context.Context, *AccountStore, *sql.DB, *sqlc.Queries) {
	t.Helper()
	ctx, _, conn, q := setupOrgStoreTest(t)
	mustExec(t, conn, `INSERT INTO accounts (id, email, password_hash) VALUES ('account', 'account@test.com', 'old-hash')`)
	mustExec(t, conn, `INSERT INTO organizations (id, name, slug) VALUES ('org-1', 'One', 'one')`)
	mustExec(t, conn, `INSERT INTO organizations (id, name, slug) VALUES ('org-2', 'Two', 'two')`)
	mustExec(t, conn, `INSERT INTO users (id, account_id, org_id, name, email) VALUES ('user-1', 'account', 'org-1', 'User', 'account@test.com')`)
	mustExec(t, conn, `INSERT INTO users (id, account_id, org_id, name, email) VALUES ('user-2', 'account', 'org-2', 'User', 'account@test.com')`)
	expiresAt := time.Now().UTC().Add(time.Hour).Format("2006-01-02 15:04:05")
	mustExec(t, conn, `INSERT INTO sessions (id, user_id, org_id, role, expires_at) VALUES ('session-1', 'user-1', 'org-1', 'member', ?)`, expiresAt)
	mustExec(t, conn, `INSERT INTO sessions (id, user_id, org_id, role, expires_at) VALUES ('session-2', 'user-2', 'org-2', 'member', ?)`, expiresAt)
	return ctx, NewAccountStore(q, conn), conn, q
}

func TestAccountStore_UpdatePasswordAndRevokeSessionsAcrossWorkspaces(t *testing.T) {
	ctx, store, _, q := setupAccountStoreFixture(t)

	if err := store.UpdatePasswordAndRevokeSessions(ctx, "account", "new-hash"); err != nil {
		t.Fatalf("UpdatePasswordAndRevokeSessions: %v", err)
	}

	account, err := q.GetAccountByID(ctx, "account")
	if err != nil {
		t.Fatalf("GetAccountByID: %v", err)
	}
	if account.PasswordHash != "new-hash" {
		t.Errorf("password hash = %q, want new-hash", account.PasswordHash)
	}
	for _, sessionID := range []string{"session-1", "session-2"} {
		if _, err := q.GetSessionByID(ctx, sessionID); err == nil {
			t.Errorf("session %s remains after account password change", sessionID)
		}
	}
}

func TestAccountStore_UpdatePasswordAndRevokeSessionsRollsBackOnSessionDeleteError(t *testing.T) {
	ctx, store, conn, q := setupAccountStoreFixture(t)
	mustExec(t, conn, `CREATE TRIGGER reject_session_delete BEFORE DELETE ON sessions BEGIN SELECT RAISE(ABORT, 'session delete failed'); END`)

	if err := store.UpdatePasswordAndRevokeSessions(ctx, "account", "new-hash"); err == nil {
		t.Fatal("UpdatePasswordAndRevokeSessions() error = nil, want trigger error")
	}

	account, err := q.GetAccountByID(ctx, "account")
	if err != nil {
		t.Fatalf("GetAccountByID: %v", err)
	}
	if account.PasswordHash != "old-hash" {
		t.Errorf("password hash = %q after rollback, want old-hash", account.PasswordHash)
	}
	for _, sessionID := range []string{"session-1", "session-2"} {
		if _, err := q.GetSessionByID(ctx, sessionID); err != nil {
			t.Errorf("session %s was deleted despite rollback: %v", sessionID, err)
		}
	}
}
