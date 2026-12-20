package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

var ErrInvalidToken = errors.New("invalid or expired token")

// Claims is the payload of our access tokens.
type Claims struct {
	Subject   string `json:"sub"`  // user id
	Role      string `json:"role"` // "customer" or "admin"
	Issuer    string `json:"iss"`
	Audience  string `json:"aud"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// TokenMaker creates and checks JWTs signed with HMAC-SHA256 (HS256).
//
// A JWT is three base64url parts joined by dots: header.payload.signature.
// The signature is HMAC(secret, header + "." + payload). Anyone can read the
// payload, but nobody without the secret can change it.
type TokenMaker struct {
	secret   []byte
	issuer   string
	audience string
	ttl      time.Duration
	now      func() time.Time
}

func NewTokenMaker(secret, issuer, audience string, ttl time.Duration) *TokenMaker {
	return &TokenMaker{
		secret:   []byte(secret),
		issuer:   issuer,
		audience: audience,
		ttl:      ttl,
		now:      time.Now,
	}
}

// The header never changes, so we encode it once.
var jwtHeader = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

func (m *TokenMaker) Create(userID int64, role string) (string, time.Time, error) {
	now := m.now()
	expiresAt := now.Add(m.ttl)

	claims := Claims{
		Subject:   strconv.FormatInt(userID, 10),
		Role:      role,
		Issuer:    m.issuer,
		Audience:  m.audience,
		IssuedAt:  now.Unix(),
		ExpiresAt: expiresAt.Unix(),
	}

	payload, err := json.Marshal(claims)
	if err != nil {
		return "", time.Time{}, err
	}

	unsigned := jwtHeader + "." + base64.RawURLEncoding.EncodeToString(payload)
	return unsigned + "." + m.sign(unsigned), expiresAt, nil
}

// Verify checks the signature first and only then trusts the claims.
func (m *TokenMaker) Verify(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, ErrInvalidToken
	}

	// We only accept our exact header. This blocks the well known
	// "alg": "none" trick, where an attacker sends an unsigned token.
	if parts[0] != jwtHeader {
		return Claims{}, ErrInvalidToken
	}

	expected := m.sign(parts[0] + "." + parts[1])
	if !hmac.Equal([]byte(parts[2]), []byte(expected)) {
		return Claims{}, ErrInvalidToken
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}

	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return Claims{}, ErrInvalidToken
	}

	if claims.Issuer != m.issuer || claims.Audience != m.audience {
		return Claims{}, ErrInvalidToken
	}
	if m.now().Unix() >= claims.ExpiresAt {
		return Claims{}, ErrInvalidToken
	}
	return claims, nil
}

func (m *TokenMaker) sign(data string) string {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(data))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// NewRefreshToken returns a random token for the client and the hash we store.
func NewRefreshToken() (token, hash string) {
	b := make([]byte, 32)
	rand.Read(b)
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashRefreshToken(token)
}

// HashRefreshToken uses plain SHA-256. That's fine here (unlike for
// passwords) because the token is 32 random bytes and can't be guessed.
func HashRefreshToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
