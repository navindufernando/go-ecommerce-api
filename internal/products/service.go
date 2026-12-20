package products

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	repo "github.com/navindufernando/go-ecommerce-api/internal/adapters/postgresql/sqlc"
)

type Service interface {
	ListProducts(ctx context.Context, after int64, limit int) (productPage, error)
	GetProduct(ctx context.Context, id int64) (repo.Product, error)
	CreateProduct(ctx context.Context, params createProductParams) (repo.Product, error)
	UpdateProduct(ctx context.Context, id int64, params updateProductParams) (repo.Product, error)
	ArchiveProduct(ctx context.Context, id int64) error
}

type svc struct {
	repo *repo.Queries
}

func NewService(repo *repo.Queries) Service {
	return &svc{repo: repo}
}

func (s *svc) GetProduct(ctx context.Context, id int64) (repo.Product, error) {
	product, err := s.repo.GetProduct(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return repo.Product{}, ErrProductNotFound
	}
	if err != nil {
		return repo.Product{}, err
	}

	// archived products are hidden from the shop
	if !product.IsActive {
		return repo.Product{}, ErrProductNotFound
	}
	return product, nil
}

// ListProducts uses "keyset" pagination: give me the next `limit` products
// after the id I saw last. Unlike OFFSET, this stays fast on page 1000.
func (s *svc) ListProducts(ctx context.Context, after int64, limit int) (productPage, error) {
	if limit <= 0 || limit > maxLimit {
		limit = defaultLimit
	}

	// ask for one extra row to find out if there's a next page
	products, err := s.repo.ListProducts(ctx, repo.ListProductsParams{
		AfterID: after,
		MaxRows: int32(limit + 1),
	})
	if err != nil {
		return productPage{}, err
	}

	page := productPage{Products: products}
	if len(products) > limit {
		page.Products = products[:limit]
		page.NextAfter = page.Products[limit-1].ID
	}
	if page.Products == nil {
		page.Products = []repo.Product{}
	}
	return page, nil
}
func (s *svc) CreateProduct(ctx context.Context, params createProductParams) (repo.Product, error) {
	if err := params.validate(); err != nil {
		return repo.Product{}, err
	}

	product, err := s.repo.CreateProduct(ctx, repo.CreateProductParams{
		Sku:         params.SKU,
		Name:        params.Name,
		Description: params.Description,
		PriceCents:  params.PriceCents,
		Currency:    params.Currency,
		Stock:       params.Stock,
	})
	if isUniqueViolation(err) {
		return repo.Product{}, ErrSKUTaken
	}
	if err != nil {
		return repo.Product{}, err
	}

	return product, nil
}

func (s *svc) UpdateProduct(ctx context.Context, id int64, params updateProductParams) (repo.Product, error) {
	if err := params.validate(); err != nil {
		return repo.Product{}, err
	}

	product, err := s.repo.UpdateProduct(ctx, repo.UpdateProductParams{
		ID:          id,
		Name:        params.Name,
		Description: params.Description,
		PriceCents:  params.PriceCents,
		Stock:       params.Stock,
		IsActive:    params.IsActive,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return repo.Product{}, ErrProductNotFound
	}
	if err != nil {
		return repo.Product{}, err
	}

	return product, nil
}

// ArchiveProduct is a soft delete: old orders still point at the product,
// so we hide it instead of deleting the row.
func (s *svc) ArchiveProduct(ctx context.Context, id int64) error {
	rows, err := s.repo.ArchiveProduct(ctx, id)
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrProductNotFound
	}

	return nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
