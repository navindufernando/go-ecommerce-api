-- name: CreateOrder :one
INSERT INTO orders (user_id, total_cents, currency, idempotency_key)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: CreateOrderItem :exec
INSERT INTO order_items (order_id, product_id, quantity, unit_price_cents)
VALUES ($1, $2, $3, $4);

-- name: GetOrder :one
SELECT * FROM orders WHERE id = $1;

-- name: GetOrderForUpdate :one
SELECT * FROM orders WHERE id = $1 FOR UPDATE;

-- name: GetOrderByIdempotencyKey :one
SELECT * FROM orders WHERE user_id = $1 AND idempotency_key = $2;

-- name: ListUserOrders :many
SELECT * FROM orders
WHERE user_id = sqlc.arg(user_id)
  AND (sqlc.arg(before_id)::bigint = 0 OR id < sqlc.arg(before_id)::bigint)
ORDER BY id DESC
LIMIT sqlc.arg(max_rows);

-- name: ListOrderItems :many
SELECT * FROM order_items WHERE order_id = $1 ORDER BY id;

-- name: SetOrderStatus :one
UPDATE orders SET status = $2, updated_at = now()
WHERE id = $1
RETURNING *;
