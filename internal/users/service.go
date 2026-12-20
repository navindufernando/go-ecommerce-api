package users

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	repo "github.com/navindufernando/go-ecommerce-api/internal/adapters/postgresql/sqlc"
	"github.com/navindufernando/go-ecommerce-api/internal/auth"
)

type Service interface {
	Register(ctx context.Context, params Credentials) (repo.User, error)
	CreateAdmin(ctx context.Context, email, password string) (repo.User, error)
	Login(ctx context.Context, params Credentials) (tokenResponse, error)
	Refresh(ctx context.Context, refreshToken string) (tokenResponse, error)
	Logout(ctx context.Context, refreshToken string, all bool) error
	GetUser(ctx context.Context, id int64) (repo.User, error)
}

type svc struct {
	repo       *repo.Queries
	db         *pgxpool.Pool
	tokens     *auth.TokenMaker
	refreshTTL time.Duration
}

func NewService(repo *repo.Queries, db *pgxpool.Pool, tokens *auth.TokenMaker, refreshTTL time.Duration) Service {
	return &svc{repo: repo, db: db, tokens: tokens, refreshTTL: refreshTTL}
}

func (s *svc) Register(ctx context.Context, params Credentials) (repo.User, error) {
	return s.createUser(ctx, params, auth.RoleCustomer)
}

// CreateAdmin is only used by the "create-admin" command. The public
// register endpoint can never create an admin.
func (s *svc) CreateAdmin(ctx context.Context, email, password string) (repo.User, error) {
	return s.createUser(ctx, Credentials{Email: email, Password: password}, auth.RoleAdmin)
}

func (s *svc) createUser(ctx context.Context, params Credentials, role string) (repo.User, error) {
	if err := params.validate(); err != nil {
		return repo.User{}, err
	}

	hash, err := auth.HashPassword(params.Password)
	if err != nil {
		return repo.User{}, err
	}

	user, err := s.repo.CreateUser(ctx, repo.CreateUserParams{
		Email:        params.Email,
		PasswordHash: hash,
		Role:         role,
	})
	if isUniqueViolation(err) {
		return repo.User{}, ErrEmailTaken
	}
	return user, err
}

func (s *svc) Login(ctx context.Context, params Credentials) (tokenResponse, error) {
	user, err := s.repo.GetUserByEmail(ctx, normalizeEmail(params.Email))
	if errors.Is(err, pgx.ErrNoRows) {
		// Same error as a wrong password, so nobody can use the login form
		// to find out which emails have accounts.
		return tokenResponse{}, ErrInvalidCredentials
	}
	if err != nil {
		return tokenResponse{}, err
	}

	ok, err := auth.CheckPassword(params.Password, user.PasswordHash)
	if err != nil {
		return tokenResponse{}, err
	}
	if !ok {
		return tokenResponse{}, ErrInvalidCredentials
	}

	tokens, err := s.issueTokens(ctx, s.repo, user)
	if err != nil {
		return tokenResponse{}, err
	}

	tokens.User = toUserResponse(user)
	return tokens, nil
}

// Refresh swaps a refresh token for a new pair of tokens. The old refresh
// token is revoked, so each one works only once ("rotation").
//
// If someone sends a refresh token that was already used, one of the two
// copies must have been stolen. We can't tell which, so we log the user
// out everywhere.
func (s *svc) Refresh(ctx context.Context, refreshToken string) (tokenResponse, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return tokenResponse{}, err
	}
	defer tx.Rollback(ctx)
	qtx := s.repo.WithTx(tx)

	stored, err := qtx.GetRefreshToken(ctx, auth.HashRefreshToken(refreshToken))
	if errors.Is(err, pgx.ErrNoRows) {
		return tokenResponse{}, ErrInvalidToken
	}
	if err != nil {
		return tokenResponse{}, err
	}

	if stored.RevokedAt != nil {
		if err := qtx.RevokeUserRefreshTokens(ctx, stored.UserID); err != nil {
			return tokenResponse{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return tokenResponse{}, err
		}
		return tokenResponse{}, ErrInvalidToken
	}

	if time.Now().After(stored.ExpiresAt) {
		return tokenResponse{}, ErrInvalidToken
	}

	if err := qtx.RevokeRefreshToken(ctx, stored.ID); err != nil {
		return tokenResponse{}, err
	}

	user, err := qtx.GetUserByID(ctx, stored.UserID)
	if err != nil {
		return tokenResponse{}, err
	}

	tokens, err := s.issueTokens(ctx, qtx, user)
	if err != nil {
		return tokenResponse{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return tokenResponse{}, err
	}
	return tokens, nil
}

func (s *svc) Logout(ctx context.Context, refreshToken string, all bool) error {
	stored, err := s.repo.GetRefreshToken(ctx, auth.HashRefreshToken(refreshToken))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // unknown token: nothing to do
	}
	if err != nil {
		return err
	}

	if all {
		return s.repo.RevokeUserRefreshTokens(ctx, stored.UserID)
	}
	return s.repo.RevokeRefreshToken(ctx, stored.ID)
}

func (s *svc) GetUser(ctx context.Context, id int64) (repo.User, error) {
	return s.repo.GetUserByID(ctx, id)
}

func (s *svc) issueTokens(ctx context.Context, q *repo.Queries, user repo.User) (tokenResponse, error) {
	accessToken, expiresAt, err := s.tokens.Create(user.ID, user.Role)
	if err != nil {
		return tokenResponse{}, err
	}

	refreshToken, refreshHash := auth.NewRefreshToken()
	refreshExpiresAt := time.Now().Add(s.refreshTTL)

	err = q.CreateRefreshToken(ctx, repo.CreateRefreshTokenParams{
		UserID:    user.ID,
		TokenHash: refreshHash,
		ExpiresAt: refreshExpiresAt,
	})
	if err != nil {
		return tokenResponse{}, err
	}

	return tokenResponse{
		AccessToken:      accessToken,
		TokenType:        "Bearer",
		ExpiresAt:        expiresAt,
		RefreshToken:     refreshToken,
		RefreshExpiresAt: refreshExpiresAt,
	}, nil
}

func toUserResponse(u repo.User) *userResponse {
	return &userResponse{ID: u.ID, Email: u.Email, Role: u.Role, CreatedAt: u.CreatedAt}
}

func normalizeEmail(email string) string {
	c := Credentials{Email: email}
	c.validate()
	return c.Email
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
