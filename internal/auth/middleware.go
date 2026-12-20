package auth

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/navindufernando/go-ecommerce-api/internal/json"
)

const (
	RoleCustomer = "customer"
	RoleAdmin    = "admin"
)

// User is who is making the request, taken from the access token.
type User struct {
	ID   int64
	Role string
}

func (u User) IsAdmin() bool { return u.Role == RoleAdmin }

type contextKey struct{}

func WithUser(ctx context.Context, user User) context.Context {
	return context.WithValue(ctx, contextKey{}, user)
}

// UserFromContext returns the logged in user. Only call it behind RequireAuth.
func UserFromContext(ctx context.Context) User {
	user, _ := ctx.Value(contextKey{}).(User)
	return user
}

// RequireAuth only lets requests through that carry a valid
// "Authorization: Bearer <token>" header. Otherwise: 401 Unauthorized.
func RequireAuth(tokens *TokenMaker, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		token, found := strings.CutPrefix(header, "Bearer ")
		if !found || token == "" {
			w.Header().Set("WWW-Authenticate", "Bearer")
			json.WriteError(w, http.StatusUnauthorized, "missing access token")
			return
		}

		claims, err := tokens.Verify(token)
		if err != nil {
			w.Header().Set("WWW-Authenticate", "Bearer")
			json.WriteError(w, http.StatusUnauthorized, err.Error())
			return
		}

		id, err := strconv.ParseInt(claims.Subject, 10, 64)
		if err != nil {
			json.WriteError(w, http.StatusUnauthorized, ErrInvalidToken.Error())
			return
		}

		ctx := WithUser(r.Context(), User{ID: id, Role: claims.Role})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireAdmin is RequireAuth plus a role check. A logged in user without
// the admin role gets 403 Forbidden.
func RequireAdmin(tokens *TokenMaker, next http.Handler) http.Handler {
	return RequireAuth(tokens, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !UserFromContext(r.Context()).IsAdmin() {
			json.WriteError(w, http.StatusForbidden, "admin access required")
			return
		}
		next.ServeHTTP(w, r)
	}))
}
