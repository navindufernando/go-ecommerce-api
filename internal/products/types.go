package products

import (
	"errors"
	"regexp"
	"strings"

	repo "github.com/navindufernando/go-ecommerce-api/internal/adapters/postgresql/sqlc"
)

var (
	ErrProductNotFound = errors.New("product not found")
	ErrSKUTaken        = errors.New("a product with this sku already exists")
	ErrInvalidInput    = errors.New("invalid input")
	ErrNothingToUpdate = errors.New("nothing to update")
)

const (
	defaultLimit = 20
	maxLimit     = 100
)

type createProductParams struct {
	SKU         string `json:"sku"`
	Name        string `json:"name"`
	Description string `json:"description"`
	PriceCents  int64  `json:"price_cents"`
	Currency    string `json:"currency"`
	Stock       int32  `json:"stock"`
}

// Pointers let us tell "not sent" (nil) apart from "set to zero".
type updateProductParams struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	PriceCents  *int64  `json:"price_cents"`
	Stock       *int32  `json:"stock"`
	IsActive    *bool   `json:"is_active"`
}

type productPage struct {
	Products []repo.Product `json:"products"`
	// NextAfter is the value to send as ?after= to get the next page.
	// It is 0 on the last page.
	NextAfter int64 `json:"next_after"`
}

var skuPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{1,63}$`)
var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

func (p *createProductParams) validate() error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Currency == "" {
		p.Currency = "USD"
	}

	switch {
	case !skuPattern.MatchString(p.SKU):
		return invalid("sku must be 2-64 characters of A-Z, 0-9 and dashes")
	case p.Name == "" || len(p.Name) > 200:
		return invalid("name is required and must be at most 200 characters")
	case len(p.Description) > 2000:
		return invalid("description must be at most 2000 characters")
	case p.PriceCents < 0 || p.PriceCents > 100_000_000:
		return invalid("price_cents must be between 0 and 100000000")
	case !currencyPattern.MatchString(p.Currency):
		return invalid("currency must be a 3 letter code like USD")
	case p.Stock < 0 || p.Stock > 1_000_000:
		return invalid("stock must be between 0 and 1000000")
	}
	return nil
}

func (p *updateProductParams) validate() error {
	if p.Name == nil && p.Description == nil && p.PriceCents == nil && p.Stock == nil && p.IsActive == nil {
		return ErrNothingToUpdate
	}

	switch {
	case p.Name != nil && (strings.TrimSpace(*p.Name) == "" || len(*p.Name) > 200):
		return invalid("name must be 1-200 characters")
	case p.Description != nil && len(*p.Description) > 2000:
		return invalid("description must be at most 2000 characters")
	case p.PriceCents != nil && (*p.PriceCents < 0 || *p.PriceCents > 100_000_000):
		return invalid("price_cents must be between 0 and 100000000")
	case p.Stock != nil && (*p.Stock < 0 || *p.Stock > 1_000_000):
		return invalid("stock must be between 0 and 1000000")
	}
	return nil
}

// invalid wraps ErrInvalidInput so handlers can check it with errors.Is
// and still show the specific message.
func invalid(message string) error {
	return &inputError{message}
}

type inputError struct{ message string }

func (e *inputError) Error() string        { return e.message }
func (e *inputError) Is(target error) bool { return target == ErrInvalidInput }
