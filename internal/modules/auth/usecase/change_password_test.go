package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/UmedjonQurbonov/CRM/internal/modules/auth/domain"
	"github.com/google/uuid"
)

const testPhone = "+992900000000"

func newPasswordTestUsecase(t *testing.T) (*AuthUsecase, *domain.User, *mockSessionRepo, *time.Time) {
	t.Helper()
	users, sessions := newMockUserRepo(), newMockSessionRepo()
	users.sessions = sessions
	user := &domain.User{ID: uuid.New(), Name: "Owner", Phone: testPhone, PasswordHash: "hashed_old-password", Role: domain.RoleOwner}
	if err := users.Create(context.Background(), user); err != nil {
		t.Fatal(err)
	}
	u := NewAuthUsecase(users, sessions, &mockPasswordHasher{}, NewTokenService("test_secret_key_1234567890123456"))
	now := time.Now()
	u.limiter.now = func() time.Time { return now }
	return u, user, sessions, &now
}

func TestChangePassword_ReplacesPasswordAndEndsOtherSessions(t *testing.T) {
	ctx := context.Background()
	u, user, sessions, _ := newPasswordTestUsecase(t)
	other, _, err := u.Login(ctx, testPhone, "old-password", "Phone", "10.0.0.2")
	if err != nil {
		t.Fatal(err)
	}

	tokens, err := u.ChangePassword(ctx, user.ID, "old-password", "chay-gora-47", "Chrome")
	if err != nil {
		t.Fatalf("change password: %v", err)
	}
	if len(sessions.sessions) != 1 {
		t.Errorf("want only the new session, got %d", len(sessions.sessions))
	}
	if _, err := u.RefreshToken(ctx, other.RefreshToken, "Phone"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("other device should be signed out, got %v", err)
	}
	if _, err := u.RefreshToken(ctx, tokens.RefreshToken, "Chrome"); err != nil {
		t.Errorf("this device should stay signed in: %v", err)
	}
	if _, _, err := u.Login(ctx, testPhone, "old-password", "Chrome", "10.0.0.1"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Errorf("old password should fail, got %v", err)
	}
	if _, _, err := u.Login(ctx, testPhone, "chay-gora-47", "Chrome", "10.0.0.1"); err != nil {
		t.Errorf("new password should work: %v", err)
	}
}

func TestChangePassword_Rejects(t *testing.T) {
	cases := []struct {
		name, current, next string
		want                error
	}{
		{"wrong current", "nope", "chay-gora-47", domain.ErrWrongPassword},
		{"too short", "old-password", "abc1234", domain.ErrWeakPassword},
		{"too long for bcrypt", "old-password", strings.Repeat("я", 37), domain.ErrWeakPassword},
		{"published default", "old-password", "AdminPass123!", domain.ErrWeakPassword},
		{"space at the end", "old-password", "chay-gora-47 ", domain.ErrWeakPassword},
		{"same password", "old-password", "old-password", domain.ErrSamePassword},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u, user, _, _ := newPasswordTestUsecase(t)
			if _, err := u.ChangePassword(context.Background(), user.ID, tc.current, tc.next, ""); !errors.Is(err, tc.want) {
				t.Errorf("got %v, want %v", err, tc.want)
			}
			if user.PasswordHash != "hashed_old-password" {
				t.Error("password must not change")
			}
		})
	}
}

func TestChangePassword_PausesGuessing(t *testing.T) {
	u, user, _, _ := newPasswordTestUsecase(t)
	for range freeAttempts {
		_, _ = u.ChangePassword(context.Background(), user.ID, "guess", "chay-gora-47", "")
	}
	var tooMany *domain.TooManyAttemptsError
	if _, err := u.ChangePassword(context.Background(), user.ID, "old-password", "chay-gora-47", ""); !errors.As(err, &tooMany) {
		t.Errorf("expected a pause, got %v", err)
	}
}

func TestLogin_PausesAfterWrongPasswords(t *testing.T) {
	ctx := context.Background()
	u, _, _, now := newPasswordTestUsecase(t)
	login := func(password, ip string) error {
		_, _, err := u.Login(ctx, testPhone, password, "", ip)
		return err
	}
	var tooMany *domain.TooManyAttemptsError

	for i := range freeAttempts {
		if err := login("guess", "10.0.0.9"); !errors.Is(err, domain.ErrInvalidCredentials) {
			t.Fatalf("attempt %d: got %v", i+1, err)
		}
	}
	if err := login("old-password", "10.0.0.9"); !errors.As(err, &tooMany) || tooMany.RetryAfter != firstPause {
		t.Fatalf("expected a %v pause, got %v", firstPause, err)
	}
	if err := login("old-password", "10.0.0.1"); err != nil {
		t.Errorf("another device must still get in: %v", err)
	}

	// The next wrong try after the pause makes it longer; a correct one clears it.
	*now = now.Add(firstPause + time.Second)
	_ = login("guess", "10.0.0.9")
	if err := login("old-password", "10.0.0.9"); !errors.As(err, &tooMany) || tooMany.RetryAfter != 2*firstPause {
		t.Fatalf("expected a doubled pause, got %v", err)
	}
	*now = now.Add(2*firstPause + time.Second)
	if err := login("old-password", "10.0.0.9"); err != nil {
		t.Fatalf("correct password after the pause: %v", err)
	}
	if err := login("guess", "10.0.0.9"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Errorf("counter should start over after a success, got %v", err)
	}
}

func TestLogin_PausesGuessingFromManyAddresses(t *testing.T) {
	u, _, _, _ := newPasswordTestUsecase(t)
	if _, _, err := u.Login(context.Background(), testPhone, "old-password", "", "owner"); err != nil {
		t.Fatal(err)
	}
	for i := range freeAccountAttempts {
		_, _, _ = u.Login(context.Background(), testPhone, "guess", "", uuid.NewString()+string(rune('a'+i)))
	}
	var tooMany *domain.TooManyAttemptsError
	if _, _, err := u.Login(context.Background(), testPhone, "guess", "", "fresh"); !errors.As(err, &tooMany) || tooMany.RetryAfter > firstPause {
		t.Errorf("expected a short account-wide pause, got %v", err)
	}
	if _, _, err := u.Login(context.Background(), testPhone, "old-password", "", "owner"); err != nil {
		t.Errorf("a device that signed in before must not be locked out: %v", err)
	}
}
