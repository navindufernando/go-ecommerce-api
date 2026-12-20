package orders

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	repo "github.com/navindufernando/go-ecommerce-api/internal/adapters/postgresql/sqlc"
	"github.com/navindufernando/go-ecommerce-api/internal/auth"
)

type Service interface {
	PlaceOrder(ctx context.Context, user auth.User, params CreateOrderParams, idempotencyKey string) (order orderResponse, replayed bool, err error)
	GetOrder(ctx context.Context, user auth.User, id int64) (orderResponse, error)
	ListOrders(ctx context.Context, user auth.User, before int64, limit int) (orderPage, error)
	CancelOrder(ctx context.Context, user auth.User, id int64) (orderResponse, error)
	UpdateStatus(ctx context.Context, id int64, status string) (orderResponse, error)
}

type svc struct {
	repo *repo.Queries
	db   *pgxpool.Pool
}

func NewService(repo *repo.Queries, db *pgxpool.Pool) Service {
	return &svc{repo: repo, db: db}
}

// PlaceOrder creates an order inside one transaction:
//  1. take the stock for every item (fails if there isn't enough)
//  2. insert the order and its items
//
// If any step fails, the transaction rolls back, so stock taken for the
// earlier items is given back automatically.
func (s *svc) PlaceOrder(ctx context.Context, user auth.User, params CreateOrderParams, idempotencyKey string) (orderResponse, bool, error) {
	if err := params.validate(); err != nil {
		return orderResponse{}, false, err
	}
	if len(idempotencyKey) > 128 {
		return orderResponse{}, false, &inputError{"Idempotency-Key must be at most 128 characters"}
	}

	items := mergeItems(params.Items)

	// A retried request with the same key gets the order that was created
	// the first time, instead of a second order.
	if idempotencyKey != "" {
		existing, found, err := s.findByIdempotencyKey(ctx, user.ID, idempotencyKey, items)
		if err != nil || found {
			return existing, found, err
		}
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return orderResponse{}, false, err
	}
	defer tx.Rollback(ctx)
	qtx := s.repo.WithTx(tx)

	var total int64
	var currency string
	prices := make(map[int64]int64)

	for _, item := range items {
		// TakeStock checks and lowers the stock in one UPDATE, so two
		// customers can never both buy the last item.
		row, err := qtx.TakeStock(ctx, repo.TakeStockParams{ID: item.ProductID, Quantity: item.Quantity})
		if errors.Is(err, pgx.ErrNoRows) {
			return orderResponse{}, false, s.whyNoStock(ctx, qtx, item.ProductID)
		}
		if err != nil {
			return orderResponse{}, false, err
		}

		if currency == "" {
			currency = row.Currency
		} else if currency != row.Currency {
			return orderResponse{}, false, ErrMixedCurrency
		}

		prices[item.ProductID] = row.PriceCents
		total += row.PriceCents * int64(item.Quantity)
	}

	var key *string
	if idempotencyKey != "" {
		key = &idempotencyKey
	}

	order, err := qtx.CreateOrder(ctx, repo.CreateOrderParams{
		UserID:         user.ID,
		TotalCents:     total,
		Currency:       currency,
		IdempotencyKey: key,
	})
	if isUniqueViolation(err) {
		// Two requests with the same key arrived at the same time and the
		// other one won. Ours rolls back; return theirs.
		tx.Rollback(ctx)
		existing, _, err := s.findByIdempotencyKey(ctx, user.ID, idempotencyKey, items)
		return existing, true, err
	}
	if err != nil {
		return orderResponse{}, false, err
	}

	var savedItems []repo.OrderItem
	for _, item := range items {
		// the price is copied, so changing a product's price later
		// doesn't change old orders
		saved := repo.OrderItem{OrderID: order.ID, ProductID: item.ProductID, Quantity: item.Quantity, UnitPriceCents: prices[item.ProductID]}
		err := qtx.CreateOrderItem(ctx, repo.CreateOrderItemParams{
			OrderID:        saved.OrderID,
			ProductID:      saved.ProductID,
			Quantity:       saved.Quantity,
			UnitPriceCents: saved.UnitPriceCents,
		})
		if err != nil {
			return orderResponse{}, false, err
		}
		savedItems = append(savedItems, saved)
	}

	// Never ignore the commit error: if it fails, the order was not saved.
	if err := tx.Commit(ctx); err != nil {
		return orderResponse{}, false, err
	}

	return toOrderResponse(order, savedItems), false, nil
}

// GetOrder returns an order to its owner or to an admin. Anyone else gets
// "not found" rather than "forbidden", so they can't even tell it exists.
func (s *svc) GetOrder(ctx context.Context, user auth.User, id int64) (orderResponse, error) {
	order, err := s.repo.GetOrder(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return orderResponse{}, ErrOrderNotFound
	}
	if err != nil {
		return orderResponse{}, err
	}
	if order.UserID != user.ID && !user.IsAdmin() {
		return orderResponse{}, ErrOrderNotFound
	}

	items, err := s.repo.ListOrderItems(ctx, order.ID)
	if err != nil {
		return orderResponse{}, err
	}
	return toOrderResponse(order, items), nil
}

// ListOrders returns the user's own orders, newest first. The list leaves
// out the items; use GetOrder for those.
func (s *svc) ListOrders(ctx context.Context, user auth.User, before int64, limit int) (orderPage, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}

	orders, err := s.repo.ListUserOrders(ctx, repo.ListUserOrdersParams{
		UserID:   user.ID,
		BeforeID: before,
		MaxRows:  int32(limit + 1),
	})
	if err != nil {
		return orderPage{}, err
	}

	page := orderPage{Orders: []orderResponse{}}
	for i, order := range orders {
		if i == limit {
			page.NextBefore = orders[limit-1].ID
			break
		}
		page.Orders = append(page.Orders, toOrderResponse(order, nil))
	}
	return page, nil
}

// CancelOrder cancels the order and puts the items back in stock.
func (s *svc) CancelOrder(ctx context.Context, user auth.User, id int64) (orderResponse, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return orderResponse{}, err
	}
	defer tx.Rollback(ctx)
	qtx := s.repo.WithTx(tx)

	// FOR UPDATE locks the order, so two cancels at once can't both
	// put the stock back.
	order, err := qtx.GetOrderForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return orderResponse{}, ErrOrderNotFound
	}
	if err != nil {
		return orderResponse{}, err
	}
	if order.UserID != user.ID && !user.IsAdmin() {
		return orderResponse{}, ErrOrderNotFound
	}
	if !canMove(order.Status, StatusCancelled) {
		return orderResponse{}, fmt.Errorf("%w: a %s order can't be cancelled", ErrInvalidStatus, order.Status)
	}

	items, err := qtx.ListOrderItems(ctx, order.ID)
	if err != nil {
		return orderResponse{}, err
	}

	// same lock order as PlaceOrder (by product id) to avoid deadlocks
	sort.Slice(items, func(i, j int) bool { return items[i].ProductID < items[j].ProductID })
	for _, item := range items {
		err := qtx.ReturnStock(ctx, repo.ReturnStockParams{ID: item.ProductID, Quantity: item.Quantity})
		if err != nil {
			return orderResponse{}, err
		}
	}

	order, err = qtx.SetOrderStatus(ctx, repo.SetOrderStatusParams{ID: order.ID, Status: StatusCancelled})
	if err != nil {
		return orderResponse{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return orderResponse{}, err
	}

	return toOrderResponse(order, items), nil
}

// UpdateStatus is for admins, e.g. marking an order paid or shipped.
func (s *svc) UpdateStatus(ctx context.Context, id int64, status string) (orderResponse, error) {
	if status == StatusCancelled {
		// cancelling has to put stock back, so it goes through CancelOrder
		return s.CancelOrder(ctx, auth.User{Role: auth.RoleAdmin}, id)
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return orderResponse{}, err
	}
	defer tx.Rollback(ctx)
	qtx := s.repo.WithTx(tx)

	order, err := qtx.GetOrderForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return orderResponse{}, ErrOrderNotFound
	}
	if err != nil {
		return orderResponse{}, err
	}
	if !canMove(order.Status, status) {
		return orderResponse{}, fmt.Errorf("%w: %s to %s", ErrInvalidStatus, order.Status, status)
	}

	order, err = qtx.SetOrderStatus(ctx, repo.SetOrderStatusParams{ID: id, Status: status})
	if err != nil {
		return orderResponse{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return orderResponse{}, err
	}
	return toOrderResponse(order, nil), nil
}

// whyNoStock runs after TakeStock changed no rows, to tell the client
// whether the product is missing or just sold out.
func (s *svc) whyNoStock(ctx context.Context, q *repo.Queries, productID int64) error {
	product, err := q.GetProduct(ctx, productID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !product.IsActive) {
		return fmt.Errorf("%w: product %d", ErrProductNotFound, productID)
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: product %d has %d left", ErrOutOfStock, productID, product.Stock)
}

func (s *svc) findByIdempotencyKey(ctx context.Context, userID int64, key string, items []OrderItem) (orderResponse, bool, error) {
	order, err := s.repo.GetOrderByIdempotencyKey(ctx, repo.GetOrderByIdempotencyKeyParams{UserID: userID, IdempotencyKey: &key})
	if errors.Is(err, pgx.ErrNoRows) {
		return orderResponse{}, false, nil
	}
	if err != nil {
		return orderResponse{}, false, err
	}

	saved, err := s.repo.ListOrderItems(ctx, order.ID)
	if err != nil {
		return orderResponse{}, false, err
	}
	if !sameItems(saved, items) {
		return orderResponse{}, false, ErrIdempotencyReused
	}
	return toOrderResponse(order, saved), true, nil
}

// mergeItems adds up repeated products and sorts by product id.
//
// The sorting matters: if one order locks product 1 then 2 and another
// locks 2 then 1, each can end up waiting for the other forever (a
// deadlock). When everyone locks in the same order, that can't happen.
func mergeItems(items []OrderItem) []OrderItem {
	quantities := make(map[int64]int32)
	for _, item := range items {
		quantities[item.ProductID] += item.Quantity
	}

	merged := make([]OrderItem, 0, len(quantities))
	for id, qty := range quantities {
		merged = append(merged, OrderItem{ProductID: id, Quantity: qty})
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].ProductID < merged[j].ProductID })
	return merged
}

func sameItems(saved []repo.OrderItem, items []OrderItem) bool {
	if len(saved) != len(items) {
		return false
	}
	want := make(map[int64]int32)
	for _, item := range items {
		want[item.ProductID] = item.Quantity
	}
	for _, item := range saved {
		if want[item.ProductID] != item.Quantity {
			return false
		}
	}
	return true
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
