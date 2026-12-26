package domain

import (
	"errors"
	"time"
)

var (
	ErrUserNotFound          = errors.New("user not found")
	ErrPhoneAlreadyExists    = errors.New("phone number already registered")
	ErrInvalidCredentials    = errors.New("invalid phone or password")
	ErrSessionExpired        = errors.New("session has expired")
	ErrSessionNotFound       = errors.New("session not found or revoked")
	ErrUnauthorized          = errors.New("unauthorized")
	ErrForbidden             = errors.New("access forbidden")
	ErrValidation            = errors.New("validation failed")
	ErrWrongPassword         = errors.New("current password is wrong")
	ErrWeakPassword          = errors.New("password must be 8 to 72 characters and not a well-known one")
	ErrSamePassword          = errors.New("new password must differ from the current one")
	ErrInvalidCommissionRate = errors.New("commission rate must be between 0 and 100")
)

// TooManyAttemptsError reports that password attempts are paused for RetryAfter.
type TooManyAttemptsError struct {
	RetryAfter time.Duration
}

func (e *TooManyAttemptsError) Error() string {
	return "too many password attempts"
}
