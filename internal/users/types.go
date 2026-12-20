package users

import (
	"errors"
	"net/mail"
	"strings"
	"time"
)

var (
	ErrEmailTaken         = errors.New("an account with this email already exists")
	ErrInvalidCredentials = errors.New("email or password is incorrect")
	ErrInvalidToken       = errors.New("refresh token is invalid or expired")
	ErrInvalidInput       = errors.New("invalid input")
)

type Credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type refreshParams struct {
	RefreshToken string `json:"refresh_token"`
}

type logoutParams struct {
	RefreshToken string `json:"refresh_token"`
	All          bool   `json:"all"` // log out on every device
}

// userResponse is what we send back. It has no password hash on purpose.
type userResponse struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

type tokenResponse struct {
	AccessToken      string        `json:"access_token"`
	TokenType        string        `json:"token_type"`
	ExpiresAt        time.Time     `json:"expires_at"`
	RefreshToken     string        `json:"refresh_token"`
	RefreshExpiresAt time.Time     `json:"refresh_expires_at"`
	User             *userResponse `json:"user,omitempty"`
}

func (c *Credentials) validate() error {
	c.Email = strings.ToLower(strings.TrimSpace(c.Email))

	address, err := mail.ParseAddress(c.Email)
	if err != nil || address.Address != c.Email {
		return &inputError{"email is not valid"}
	}
	if len(c.Password) < 10 || len(c.Password) > 72 {
		return &inputError{"password must be between 10 and 72 characters"}
	}
	return nil
}

type inputError struct{ message string }

func (e *inputError) Error() string        { return e.message }
func (e *inputError) Is(target error) bool { return target == ErrInvalidInput }
