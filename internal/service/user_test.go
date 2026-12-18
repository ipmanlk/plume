package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"ipmanlk/plume/internal/apperr"
	"ipmanlk/plume/internal/auth"
	"ipmanlk/plume/internal/domain"
	"ipmanlk/plume/internal/storage"
)

// newTestUserService wires a UserService with the standard mocks + a temp-dir
// local storage backend. accountRepo and userRepo are returned so the caller
// can seed data.
func newTestUserService(t *testing.T) (svc *UserService, userRepo *mockUserRepo, accountRepo *mockAccountRepo, sessionRepo *mockSessionRepo) {
	t.Helper()
	userRepo = newMockUserRepo()
	accountRepo = newMockAccountRepo()
	sessionRepo = newMockSessionRepo()
	accountRepo.userRepo = userRepo
	accountRepo.sessionRepo = sessionRepo
	store := storage.NewLocal(t.TempDir())
	svc = NewUserService(userRepo, sessionRepo, accountRepo, store, newMockPasswordResetRepo())
	return
}

func TestUserService_UpdateProfile_Success(t *testing.T) {
	svc, userRepo, accountRepo, _ := newTestUserService(t)

	user, acct := addTestUserWithAccount(userRepo, accountRepo, "acct-1", "user-1", "org-1", "Original", "orig@x.com", "pw")

	updated, err := svc.UpdateProfile(context.Background(), user.OrgID, user.ID, "New Name", nil)
	if err != nil {
		t.Fatalf("UpdateProfile() error = %v", err)
	}
	if updated.Name != "New Name" {
		t.Errorf("updated.Name = %q, want New Name", updated.Name)
	}

	// The display name must be synced across ALL of the account's memberships.
	for _, u := range userRepo.usersByID {
		if u.AccountID == acct.ID && u.Name != "New Name" {
			t.Errorf("membership %s name = %q, want synced New Name", u.ID, u.Name)
		}
	}
}

func TestUserService_UpdateProfile_EmptyName(t *testing.T) {
	svc, userRepo, _, _ := newTestUserService(t)
	addTestUserWithAccount(userRepo, newMockAccountRepo(), "acct-1", "user-1", "org-1", "Original", "o@x.com", "pw")

	_, err := svc.UpdateProfile(context.Background(), "org-1", "user-1", "   ", nil)
	if !errors.Is(err, apperr.ErrInvalidInput) {
		t.Errorf("UpdateProfile() error = %v, want ErrInvalidInput", err)
	}
}

func TestUserService_UpdateProfile_NotFound(t *testing.T) {
	svc, _, _, _ := newTestUserService(t)

	_, err := svc.UpdateProfile(context.Background(), "org-1", "missing", "Name", nil)
	if err == nil {
		t.Error("UpdateProfile() expected error for missing user")
	}
}

func TestUserService_UploadAvatar_RejectsActiveContentWithImageMime(t *testing.T) {
	svc, userRepo, accountRepo, _ := newTestUserService(t)
	user, _ := addTestUserWithAccount(userRepo, accountRepo, "acct-avatar", "user-avatar", "org-1", "Alice", "avatar@example.test", "pw")

	for _, filename := range []string{"avatar.html", "avatar.js", "avatar.svg"} {
		t.Run(filename, func(t *testing.T) {
			updated, err := svc.UploadAvatar(
				context.Background(), user.OrgID, user.ID,
				strings.NewReader("<script>alert(1)</script>"),
				filename, "image/png", int64(len("<script>alert(1)</script>")),
			)
			if !errors.Is(err, apperr.ErrInvalidInput) {
				t.Fatalf("UploadAvatar() error = %v, want invalid image rejection", err)
			}
			if updated != nil {
				t.Fatal("UploadAvatar() returned an updated user for active content")
			}
			if userRepo.usersByID[user.ID].AvatarURL != nil {
				t.Fatal("active content upload changed the user's avatar")
			}
		})
	}
}

func TestUserService_UploadAvatar_ReencodesValidPNG(t *testing.T) {
	svc, userRepo, accountRepo, _ := newTestUserService(t)
	user, _ := addTestUserWithAccount(userRepo, accountRepo, "acct-avatar", "user-avatar", "org-1", "Alice", "avatar@example.test", "pw")

	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var input bytes.Buffer
	if err := png.Encode(&input, img); err != nil {
		t.Fatalf("encode test image: %v", err)
	}

	updated, err := svc.UploadAvatar(
		context.Background(), user.OrgID, user.ID,
		bytes.NewReader(input.Bytes()), "attacker.html", "text/html", int64(input.Len()),
	)
	if err != nil {
		t.Fatalf("UploadAvatar() error = %v", err)
	}
	if updated.AvatarURL == nil || !strings.HasSuffix(*updated.AvatarURL, ".png") {
		t.Fatalf("avatar URL = %v, want canonical .png URL", updated.AvatarURL)
	}
}

func TestUserService_ChangePassword_Success(t *testing.T) {
	svc, userRepo, accountRepo, sessionRepo := newTestUserService(t)
	user, acct := addTestUserWithAccount(userRepo, accountRepo, acctID("a"), "user-1", "org-1", "Alice", "a@x.com", "old-password")
	originalHash := acct.PasswordHash

	// Seed an existing session for the user that should be revoked.
	sessionRepo.Create(context.Background(), &domain.Session{ID: "sess-1", UserID: user.ID, OrgID: "org-1"})

	if err := svc.ChangePassword(context.Background(), user.OrgID, user.ID, "old-password", "newpass123"); err != nil {
		t.Fatalf("ChangePassword() error = %v", err)
	}

	// Password hash must have changed.
	updated, _ := accountRepo.GetByID(context.Background(), acct.ID)
	if updated.PasswordHash == originalHash {
		t.Error("password hash was not updated")
	}
	// New password verifies.
	if !auth.CheckPassword("newpass123", updated.PasswordHash) {
		t.Error("new password does not verify against the updated hash")
	}
}

func TestUserService_ChangePassword_InvalidatesOutstandingResetTokens(t *testing.T) {
	userRepo := newMockUserRepo()
	accountRepo := newMockAccountRepo()
	sessionRepo := newMockSessionRepo()
	resetRepo := newMockPasswordResetRepo()
	store := storage.NewLocal(t.TempDir())
	svc := NewUserService(userRepo, sessionRepo, accountRepo, store, resetRepo)

	user, acct := addTestUserWithAccount(userRepo, accountRepo, acctID("reset"), "user-reset", "org-1", "Alice", "a@x.com", "old-password")
	expires := time.Now().UTC().Add(time.Hour)
	ownReset := &domain.PasswordReset{ID: "reset-1", AccountID: acct.ID, TokenHash: "own-hash", ExpiresAt: expires}
	otherReset := &domain.PasswordReset{ID: "reset-2", AccountID: "acct-other", TokenHash: "other-hash", ExpiresAt: expires}
	if err := resetRepo.Create(context.Background(), ownReset); err != nil {
		t.Fatalf("seed own reset: %v", err)
	}
	if err := resetRepo.Create(context.Background(), otherReset); err != nil {
		t.Fatalf("seed other reset: %v", err)
	}

	if err := svc.ChangePassword(context.Background(), user.OrgID, user.ID, "old-password", "newpass123"); err != nil {
		t.Fatalf("ChangePassword() error = %v", err)
	}

	if ownReset.UsedAt == nil {
		t.Error("outstanding reset token for the account was not invalidated")
	}
	if otherReset.UsedAt != nil {
		t.Error("reset token for a different account was invalidated")
	}
}

func TestUserService_ChangePassword_RevokesSessionsAcrossWorkspaces(t *testing.T) {
	svc, userRepo, accountRepo, sessionRepo := newTestUserService(t)
	user, acct := addTestUserWithAccount(
		userRepo, accountRepo, "acct-shared", "user-org-1", "org-1",
		"Alice", "a@x.com", "old-password",
	)
	userRepo.usersByID["user-org-2"] = &domain.User{
		ID:        "user-org-2",
		AccountID: acct.ID,
		OrgID:     "org-2",
		Email:     user.Email,
		Name:      user.Name,
		Role:      domain.RoleMember,
		IsActive:  true,
	}
	userRepo.usersByID["user-other-account"] = &domain.User{
		ID:        "user-other-account",
		AccountID: "acct-other",
		OrgID:     "org-2",
		Email:     "other@x.com",
		Name:      "Bob",
		Role:      domain.RoleMember,
		IsActive:  true,
	}

	for _, session := range []*domain.Session{
		{ID: "session-org-1", UserID: "user-org-1", OrgID: "org-1"},
		{ID: "session-org-2", UserID: "user-org-2", OrgID: "org-2"},
		{ID: "session-other-account", UserID: "user-other-account", OrgID: "org-2"},
	} {
		if err := sessionRepo.Create(context.Background(), session); err != nil {
			t.Fatalf("Create(%s): %v", session.ID, err)
		}
	}

	if err := svc.ChangePassword(
		context.Background(), user.OrgID, user.ID, "old-password", "newpass123",
	); err != nil {
		t.Fatalf("ChangePassword() error = %v", err)
	}

	for _, sessionID := range []string{"session-org-1", "session-org-2"} {
		if _, ok := sessionRepo.sessionsByID[sessionID]; ok {
			t.Errorf("session %s for the changed account was not revoked", sessionID)
		}
	}
	if _, ok := sessionRepo.sessionsByID["session-other-account"]; !ok {
		t.Error("session belonging to another account was revoked")
	}
}

func TestUserService_ChangePassword_ReturnsSessionRevocationError(t *testing.T) {
	svc, userRepo, accountRepo, sessionRepo := newTestUserService(t)
	user, account := addTestUserWithAccount(
		userRepo, accountRepo, "acct-revoke-error", "user-revoke-error", "org-1",
		"Alice", "revoke-error@x.com", "old-password",
	)
	originalHash := account.PasswordHash
	if err := sessionRepo.Create(context.Background(), &domain.Session{
		ID: "revoke-error-session", UserID: user.ID, OrgID: user.OrgID,
	}); err != nil {
		t.Fatalf("Create session: %v", err)
	}
	accountRepo.updatePasswordAndRevokeError = errors.New("session db unavailable")

	err := svc.ChangePassword(context.Background(), user.OrgID, user.ID, "old-password", "newpass123")
	if err == nil || !strings.Contains(err.Error(), "session db unavailable") {
		t.Fatalf("ChangePassword() error = %v, want session revocation error", err)
	}
	if account.PasswordHash != originalHash {
		t.Error("password changed despite atomic session-revocation failure")
	}
	if _, err := sessionRepo.GetByID(context.Background(), "revoke-error-session"); err != nil {
		t.Errorf("session was deleted despite atomic operation failure: %v", err)
	}
}

func TestUserService_ChangePassword_WrongCurrent(t *testing.T) {
	svc, userRepo, accountRepo, _ := newTestUserService(t)
	user, _ := addTestUserWithAccount(userRepo, accountRepo, acctID("a"), "user-1", "org-1", "Alice", "a@x.com", "correct")

	err := svc.ChangePassword(context.Background(), user.OrgID, user.ID, "wrong-current", "newpass123")
	if !errors.Is(err, apperr.ErrInvalidCreds) {
		t.Errorf("ChangePassword() error = %v, want ErrInvalidCreds", err)
	}
}

func TestUserService_ChangePassword_TooShort(t *testing.T) {
	svc, userRepo, accountRepo, _ := newTestUserService(t)
	user, _ := addTestUserWithAccount(userRepo, accountRepo, acctID("a"), "user-1", "org-1", "Alice", "a@x.com", "pw")

	err := svc.ChangePassword(context.Background(), user.OrgID, user.ID, "pw", "short")
	if !errors.Is(err, apperr.ErrInvalidInput) {
		t.Errorf("ChangePassword() error = %v, want ErrInvalidInput", err)
	}
}

// addTestUserWithAccount seeds an account + membership and returns both so
// tests can assert on either. Mirrors the existing addTestUser helper but lets
// the caller control IDs/org.
func addTestUserWithAccount(userRepo *mockUserRepo, accountRepo *mockAccountRepo, accountID, userID, orgID, name, email, password string) (*domain.User, *domain.Account) {
	hash, _ := auth.HashPassword(password)
	acct := &domain.Account{ID: accountID, Email: email, PasswordHash: hash}
	accountRepo.accountsByEmail[email] = acct
	accountRepo.accountsByID[accountID] = acct
	user := &domain.User{
		ID:        userID,
		AccountID: accountID,
		OrgID:     orgID,
		Email:     email,
		Name:      name,
		Role:      domain.RoleMember,
		IsActive:  true,
	}
	userRepo.usersByID[userID] = user
	userRepo.usersByEmail[email] = user
	return user, acct
}

func TestUserService_UpdateActive_DeactivationDeleteSessionsFailure(t *testing.T) {
	svc, userRepo, accountRepo, sessionRepo := newTestUserService(t)
	user, _ := addTestUserWithAccount(userRepo, accountRepo, acctID("da"), "user-da", "org-1", "Deact", "deact@x.com", "pw")

	sessionRepo.deleteByUserErr = errors.New("session db unavailable")

	err := svc.UpdateActive(context.Background(), user.OrgID, user.ID, false, domain.RoleOwner, "someone-else")
	if err == nil {
		t.Fatal("UpdateActive() expected error when session deletion fails, got nil")
	}
	if !strings.Contains(err.Error(), "session db unavailable") {
		t.Errorf("UpdateActive() error = %v, want error wrapping 'session db unavailable'", err)
	}

	// The user should still be marked inactive despite the session-revocation
	// failure (UpdateActive completes before DeleteByUser is attempted).
	fetched, err := userRepo.GetByID(context.Background(), user.OrgID, user.ID)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if fetched.IsActive {
		t.Error("user.IsActive should be false even when session deletion fails")
	}
}

func TestUserService_UpdateActive_ReactivationDoesNotDeleteSessions(t *testing.T) {
	svc, userRepo, accountRepo, sessionRepo := newTestUserService(t)
	user, _ := addTestUserWithAccount(userRepo, accountRepo, acctID("ra"), "user-ra", "org-1", "React", "react@x.com", "pw")

	// Start with an inactive user.
	user.IsActive = false

	// Seed an existing session so we can detect deletion.
	sessionRepo.Create(context.Background(), &domain.Session{ID: "react-sess", UserID: user.ID, OrgID: user.OrgID})

	err := svc.UpdateActive(context.Background(), user.OrgID, user.ID, true, domain.RoleOwner, "someone-else")
	if err != nil {
		t.Fatalf("UpdateActive() reactivation error = %v", err)
	}

	// The session should still exist (no DeleteByUser call on activation).
	_, err = sessionRepo.GetByID(context.Background(), "react-sess")
	if err != nil {
		t.Errorf("session was deleted after reactivation: %v", err)
	}

	fetched, err := userRepo.GetByID(context.Background(), user.OrgID, user.ID)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if !fetched.IsActive {
		t.Error("user.IsActive should be true after reactivation")
	}
}

func acctID(s string) string { return "acct-" + s }
