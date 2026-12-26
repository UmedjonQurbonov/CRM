package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/UmedjonQurbonov/CRM/internal/modules/auth/domain"
	"github.com/UmedjonQurbonov/CRM/internal/platform/hasher"
	"github.com/google/uuid"
)

// AuthUsecase handles user authentication, token refresh, and logout operations.
type AuthUsecase struct {
	userRepo     UserRepository
	sessionRepo  SessionRepository
	hasher       hasher.PasswordHasher
	tokenService *TokenService
	limiter      *attemptLimiter
}

const (
	minPasswordLength = 8
	maxPasswordBytes  = 72 // bcrypt ignores or rejects anything longer
	maxPhoneLength    = 32
)

// Passwords printed in the public docs or tried first by anyone guessing.
var wellKnownPasswords = map[string]bool{
	"adminpass123!":  true,
	"sellerpass123!": true,
	"12345678":       true,
	"123456789":      true,
	"1234567890":     true,
	"password":       true,
	"password1":      true,
	"qwerty123":      true,
	"qwertyuiop":     true,
	"11111111":       true,
	"00000000":       true,
}

func NewAuthUsecase(
	userRepo UserRepository,
	sessionRepo SessionRepository,
	hasher hasher.PasswordHasher,
	tokenService *TokenService,
) *AuthUsecase {
	return &AuthUsecase{
		userRepo:     userRepo,
		sessionRepo:  sessionRepo,
		hasher:       hasher,
		tokenService: tokenService,
		limiter:      newAttemptLimiter(),
	}
}

// Login authenticates user with phone & password and creates a new session.
func (u *AuthUsecase) Login(ctx context.Context, phone, password, deviceInfo, clientIP string) (*TokenPair, *domain.User, error) {
	phone = normalizePhone(phone)
	if phone == "" || len(phone) > maxPhoneLength || strings.TrimSpace(password) == "" {
		return nil, nil, domain.ErrInvalidCredentials
	}

	rules := u.limiter.loginRules(phone, clientIP)
	if wait := u.limiter.take(rules); wait > 0 {
		return nil, nil, &domain.TooManyAttemptsError{RetryAfter: wait}
	}

	user, err := u.userRepo.GetByPhone(ctx, phone)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			return nil, nil, domain.ErrInvalidCredentials
		}
		return nil, nil, err
	}

	if err := u.hasher.Compare(user.PasswordHash, password); err != nil {
		return nil, nil, domain.ErrInvalidCredentials
	}
	u.limiter.reset(rules)

	tokens, err := u.startSession(ctx, user, deviceInfo)
	if err != nil {
		return nil, nil, err
	}
	return tokens, user, nil
}

// ChangePassword replaces the user's password, signs out every device and
// returns a fresh session for the one that made the change.
func (u *AuthUsecase) ChangePassword(ctx context.Context, userID uuid.UUID, currentPassword, newPassword, deviceInfo string) (*TokenPair, error) {
	if utf8.RuneCountInString(newPassword) < minPasswordLength ||
		len(newPassword) > maxPasswordBytes ||
		strings.TrimSpace(newPassword) != newPassword ||
		wellKnownPasswords[strings.ToLower(newPassword)] {
		return nil, domain.ErrWeakPassword
	}

	user, err := u.userRepo.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			return nil, domain.ErrUnauthorized
		}
		return nil, err
	}

	rules := changePasswordRules(userID.String())
	if wait := u.limiter.take(rules); wait > 0 {
		return nil, &domain.TooManyAttemptsError{RetryAfter: wait}
	}
	if err := u.hasher.Compare(user.PasswordHash, currentPassword); err != nil {
		return nil, domain.ErrWrongPassword
	}
	u.limiter.reset(rules)

	if newPassword == currentPassword {
		return nil, domain.ErrSamePassword
	}

	hash, err := u.hasher.Hash(newPassword)
	if err != nil {
		return nil, fmt.Errorf("failed to hash new password: %w", err)
	}
	if err := u.userRepo.UpdatePassword(ctx, userID, hash); err != nil {
		return nil, err
	}

	return u.startSession(ctx, user, deviceInfo)
}

// startSession issues an access token and stores a new refresh session.
func (u *AuthUsecase) startSession(ctx context.Context, user *domain.User, deviceInfo string) (*TokenPair, error) {
	accessToken, err := u.tokenService.GenerateAccessToken(user)
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token: %w", err)
	}

	refreshToken, err := u.tokenService.GenerateRefreshToken()
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	tokenHash := u.tokenService.HashToken(refreshToken)
	session := &domain.RefreshSession{
		ID:         uuid.New(),
		UserID:     user.ID,
		TokenHash:  tokenHash,
		DeviceInfo: deviceInfo,
		ExpiresAt:  time.Now().UTC().Add(7 * 24 * time.Hour), // 7 days
		CreatedAt:  time.Now().UTC(),
	}

	if err := u.sessionRepo.CreateSession(ctx, session); err != nil {
		return nil, fmt.Errorf("failed to persist refresh session: %w", err)
	}

	tokens := &TokenPair{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    u.tokenService.AccessDurationSeconds(),
		TokenType:    "Bearer",
	}

	return tokens, nil
}

// RefreshToken validates an existing refresh token, rotates it, and issues new tokens.
func (u *AuthUsecase) RefreshToken(ctx context.Context, refreshToken, deviceInfo string) (*TokenPair, error) {
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" {
		return nil, domain.ErrUnauthorized
	}

	// Token rotation: atomically take the old session out of the store, so the
	// same refresh token can never be exchanged twice.
	tokenHash := u.tokenService.HashToken(refreshToken)
	session, err := u.sessionRepo.ConsumeSession(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, domain.ErrSessionNotFound) {
			return nil, domain.ErrUnauthorized
		}
		return nil, err
	}

	if session.IsExpired() {
		return nil, domain.ErrSessionExpired
	}

	user, err := u.userRepo.GetByID(ctx, session.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			return nil, domain.ErrUnauthorized
		}
		return nil, err
	}

	// Generate new token pair
	newAccessToken, err := u.tokenService.GenerateAccessToken(user)
	if err != nil {
		return nil, fmt.Errorf("failed to generate new access token: %w", err)
	}

	newRefreshToken, err := u.tokenService.GenerateRefreshToken()
	if err != nil {
		return nil, fmt.Errorf("failed to generate new refresh token: %w", err)
	}

	newSession := &domain.RefreshSession{
		ID:         uuid.New(),
		UserID:     user.ID,
		TokenHash:  u.tokenService.HashToken(newRefreshToken),
		DeviceInfo: deviceInfo,
		ExpiresAt:  time.Now().UTC().Add(7 * 24 * time.Hour),
		CreatedAt:  time.Now().UTC(),
	}

	if err := u.sessionRepo.CreateSession(ctx, newSession); err != nil {
		return nil, fmt.Errorf("failed to persist new refresh session: %w", err)
	}

	tokens := &TokenPair{
		AccessToken:  newAccessToken,
		RefreshToken: newRefreshToken,
		ExpiresIn:    u.tokenService.AccessDurationSeconds(),
		TokenType:    "Bearer",
	}

	return tokens, nil
}

// Logout invalidates the provided refresh token session.
func (u *AuthUsecase) Logout(ctx context.Context, refreshToken string) error {
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" {
		return nil
	}

	tokenHash := u.tokenService.HashToken(refreshToken)
	return u.sessionRepo.DeleteSession(ctx, tokenHash)
}
