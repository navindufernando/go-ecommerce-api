-- name: GetProduct :one
SELECT * FROM products WHERE id = $1;

-- name: ListProducts :many
SELECT * FROM products
WHERE is_active AND id > sqlc.arg(after_id)
ORDER BY id
LIMIT sqlc.arg(max_rows);

-- name: CreateProduct :one
INSERT INTO products (sku, name, description, price_cents, currency, stock)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: UpdateProduct :one
UPDATE products SET
    name        = COALESCE(sqlc.narg(name), name),
    description = COALESCE(sqlc.narg(description), description),
    price_cents = COALESCE(sqlc.narg(price_cents), price_cents),
    stock       = COALESCE(sqlc.narg(stock), stock),
    is_active   = COALESCE(sqlc.narg(is_active), is_active),
    updated_at  = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: ArchiveProduct :execrows
UPDATE products SET is_active = FALSE, updated_at = now()
WHERE id = $1 AND is_active;

-- name: TakeStock :one
-- Checks and decrements stock in one statement, so two orders can't both get the last item.
UPDATE products SET stock = stock - sqlc.arg(quantity)::integer, updated_at = now()
WHERE id = sqlc.arg(id) AND is_active AND stock >= sqlc.arg(quantity)::integer
RETURNING price_cents, currency;

-- name: ReturnStock :exec
UPDATE products SET stock = stock + sqlc.arg(quantity)::integer, updated_at = now()
WHERE id = sqlc.arg(id);
