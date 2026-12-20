package orders

import (
	"errors"
	"fmt"
	"time"

	repo "github.com/navindufernando/go-ecommerce-api/internal/adapters/postgresql/sqlc"
)

var (
	ErrOrderNotFound     = errors.New("order not found")
	ErrProductNotFound   = errors.New("product not found or not for sale")
	ErrOutOfStock        = errors.New("not enough stock")
	ErrMixedCurrency     = errors.New("all products in an order must use the same currency")
	ErrInvalidStatus     = errors.New("the order can't move to that status")
	ErrIdempotencyReused = errors.New("this Idempotency-Key was already used for a different order")
	ErrInvalidInput      = errors.New("invalid input")
)

const (
	StatusPending   = "pending"
	StatusPaid      = "paid"
	StatusShipped   = "shipped"
	StatusCancelled = "cancelled"
)

// allowedNext lists where an order may go from each status.
// Shipped and cancelled orders are final.
var allowedNext = map[string][]string{
	StatusPending: {StatusPaid, StatusCancelled},
	StatusPaid:    {StatusShipped, StatusCancelled},
}

func canMove(from, to string) bool {
	for _, status := range allowedNext[from] {
		if status == to {
			return true
		}
	}
	return false
}

type OrderItem struct {
	ProductID int64 `json:"product_id"`
	Quantity  int32 `json:"quantity"`
}

type CreateOrderParams struct {
	Items []OrderItem `json:"items"`
}

type updateStatusParams struct {
	Status string `json:"status"`
}

type orderResponse struct {
	ID         int64          `json:"id"`
	UserID     int64          `json:"user_id"`
	Status     string         `json:"status"`
	TotalCents int64          `json:"total_cents"`
	Currency   string         `json:"currency"`
	Items      []itemResponse `json:"items,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
}

type itemResponse struct {
	ProductID      int64 `json:"product_id"`
	Quantity       int32 `json:"quantity"`
	UnitPriceCents int64 `json:"unit_price_cents"`
}

type orderPage struct {
	Orders []orderResponse `json:"orders"`
	// NextBefore is the value to send as ?before= for the next page (0 on the last page).
	NextBefore int64 `json:"next_before"`
}

func toOrderResponse(o repo.Order, items []repo.OrderItem) orderResponse {
	resp := orderResponse{
		ID:         o.ID,
		UserID:     o.UserID,
		Status:     o.Status,
		TotalCents: o.TotalCents,
		Currency:   o.Currency,
		CreatedAt:  o.CreatedAt,
		UpdatedAt:  o.UpdatedAt,
	}
	for _, item := range items {
		resp.Items = append(resp.Items, itemResponse{
			ProductID:      item.ProductID,
			Quantity:       item.Quantity,
			UnitPriceCents: item.UnitPriceCents,
		})
	}
	return resp
}

func (p CreateOrderParams) validate() error {
	if len(p.Items) == 0 {
		return &inputError{"order must have at least one item"}
	}
	if len(p.Items) > 50 {
		return &inputError{"order can have at most 50 items"}
	}
	for i, item := range p.Items {
		if item.ProductID <= 0 {
			return &inputError{fmt.Sprintf("items[%d].product_id is required", i)}
		}
		if item.Quantity <= 0 || item.Quantity > 1000 {
			return &inputError{fmt.Sprintf("items[%d].quantity must be between 1 and 1000", i)}
		}
	}
	return nil
}

type inputError struct{ message string }

func (e *inputError) Error() string        { return e.message }
func (e *inputError) Is(target error) bool { return target == ErrInvalidInput }
