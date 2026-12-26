package usecase

import (
	"context"

	"github.com/UmedjonQurbonov/CRM/internal/modules/auth/domain"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// UserRepository specifies data access operations for user entities.
type UserRepository interface {
	Create(ctx context.Context, user *domain.User) error
	GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	GetByPhone(ctx context.Context, phone string) (*domain.User, error)
	ListSellers(ctx context.Context) ([]*domain.User, error)
	UpdateCommissionRate(ctx context.Context, id uuid.UUID, rate decimal.Decimal) error
	// UpdatePassword stores the new hash and ends all sessions of the user.
	UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error
	Count(ctx context.Context) (int64, error)
}

// SessionRepository specifies data access operations for refresh token sessions.
type SessionRepository interface {
	CreateSession(ctx context.Context, session *domain.RefreshSession) error
	GetSessionByTokenHash(ctx context.Context, tokenHash string) (*domain.RefreshSession, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	// ConsumeSession atomically deletes and returns the session, so a refresh
	// token can be exchanged only once even under concurrent requests.
	ConsumeSession(ctx context.Context, tokenHash string) (*domain.RefreshSession, error)
	DeleteUserSessions(ctx context.Context, userID uuid.UUID) error
}
