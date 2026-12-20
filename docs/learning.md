# Learning notes

What each part of the project teaches, in the order it was built. Read the
files listed, then check you can explain the points in your own words.

## 1. Project setup

Files: `cmd/main.go`, `cmd/api.go`, `internal/env/env.go`

- **Why `internal/`.** Go won't let other modules import anything under
  `internal/`. It's a way of saying "this is private to this project".
- **`main.go` reads config, `api.go` builds the app.** `mount()` creates the
  services and handlers and lists every route in one place.
- **Fail fast.** If `DATABASE_URL` or `JWT_SECRET` is missing, the app
  refuses to start. Better to find out at deploy time than on the first request.
- **Graceful shutdown.** On Ctrl+C or `docker stop`, `srv.Shutdown` stops
  accepting new connections but waits for requests already running. Without
  it, someone halfway through placing an order would just get cut off.
- **Server timeouts.** `ReadHeaderTimeout` stops a client from holding a
  connection open by sending headers one byte at a time.

## 2. Database and migrations

Files: `compose.yaml`, `internal/adapters/postgresql/migrations/`

- **Migrations** are numbered SQL files. `-- +goose Up` changes the schema,
  `-- +goose Down` undoes it. Goose records which ones ran in `goose_db_version`.
- **Never edit a migration that already ran** somewhere. Goose thinks it's
  done and won't run it again, so databases quietly end up different. Add a
  new migration instead.
- **Constraints protect your data** even if the Go code has a bug:
  `CHECK (stock >= 0)`, `UNIQUE (sku)`, foreign keys.
- **Money as integer cents** (`price_cents BIGINT`). Floats can't represent
  0.10 exactly, so they slowly get totals wrong.

## 3. sqlc and the connection pool

Files: `sqlc.yaml`, `internal/adapters/postgresql/queries/`, `.../sqlc/`

- **sqlc** reads your SQL and the schema and writes type-safe Go functions.
  A wrong column name fails at `make sqlc`, not in production.
- **pgxpool vs one connection.** One connection can run one query at a time.
  A web server handles many requests at once, so the pool lends each query
  its own connection.
- **`pgx.ErrNoRows` vs other errors.** "Not found" becomes a 404. Any other
  error is a real problem (database down, bug) and becomes a 500. Never
  treat every error as "not found".
- **Don't leak errors.** `json.WriteServerError` logs the real error and
  tells the client only "internal server error".

## 4. Products

Files: `internal/products/`

- **handler → service → repo.** The handler deals with HTTP (read JSON,
  pick a status code). The service holds the rules (validation). sqlc's
  `repo` talks to Postgres.
- **The handler depends on a `Service` interface**, so tests can swap in a
  fake service and test status codes without a database.
- **PATCH with pointers.** `{"stock": 0}` should set stock to 0, but `{}`
  should leave it alone. A `*int32` is nil when the field wasn't sent. In
  SQL, `COALESCE(sqlc.narg(stock), stock)` keeps the old value for NULL.
- **Soft delete.** Old orders point at products, so `DELETE` only sets
  `is_active = false`.
- **Keyset pagination.** `WHERE id > $after ORDER BY id LIMIT 21` jumps
  straight to the right spot using the index. `OFFSET 10000` would read and
  throw away 10,000 rows every time. We fetch one extra row to know if
  there's another page.

## 5. Authentication

Files: `internal/auth/password.go`, `internal/auth/token.go`, `internal/users/`

- **Hashing isn't encryption.** Encryption can be undone with a key. A hash
  can't be undone, and we never need the password back, only to check a guess.
- **bcrypt** adds a random salt (same password, different hash) and is slow
  on purpose, which makes guessing millions of passwords expensive.
- **How a JWT works.** `header.payload.signature`, each part base64url
  encoded. The signature is an HMAC of the first two parts with our secret.
  Anyone can *read* the payload; nobody can *change* it without the secret.
  Read `token.go`: it's about 100 lines.
- **The `alg: none` attack.** Some JWT libraries trusted the header's `alg`,
  so an attacker could send an unsigned token. We only accept our exact header.
- **Short access tokens, rotating refresh tokens.** A JWT can't be revoked,
  so it only lives 15 minutes. The refresh token is stored (hashed) in the
  database, so logout really works. Each refresh token works once; if an
  old one shows up again, someone copied it, so we log the user out everywhere.
- **Same error for "no such email" and "wrong password"**, so the login form
  can't be used to find out who has an account.

## 6. Authorization

Files: `internal/auth/middleware.go`, `cmd/api.go`, `internal/orders/service.go`

- **401 vs 403.** 401 Unauthorized: we don't know who you are (no or bad
  token). 403 Forbidden: we know who you are, and you're not allowed.
- **Role checks in middleware** (`RequireAdmin` on admin routes),
  **ownership checks in the service** (is this your order?), because only
  the service has loaded the order.
- **Return 404 for other people's orders**, not 403, so nobody can probe
  which order ids exist. This bug (checking "logged in" but not "owner") is
  #1 on the OWASP API Security Top 10.
- **No signing up as admin.** Register always creates a customer. Admins are
  made with `make admin` on the server.

## 7. Orders

Files: `internal/orders/service.go`, `queries/products.sql` (`TakeStock`)

- **Transactions.** `Begin`, do several things, `Commit`. If anything fails,
  `Rollback` undoes all of it, including stock already taken for earlier items.
- **Always check `Commit`'s error.** If the commit fails, the order wasn't saved.
- **The overselling race.** "Read stock, check it in Go, then update" lets
  two requests both read `stock = 1` and both buy. `TakeStock` does the check
  and the update in one SQL statement. Postgres locks the row, the second
  request waits, re-checks `stock >= quantity`, and updates nothing.
- **Deadlocks.** Order A locks product 1 then 2, order B locks 2 then 1; each
  waits for the other forever. Sorting items by product id means everyone
  locks in the same order.
- **Idempotency keys.** Phones retry requests on bad connections. With the
  same `Idempotency-Key`, the retry gets the first order back. The UNIQUE
  constraint on `(user_id, idempotency_key)` handles two retries arriving
  at the exact same moment.
- **Copy the price into the order**, so changing a product's price later
  doesn't rewrite old orders.
- **Order status rules.** `allowedNext` in `types.go` lists legal moves.
  Shipped orders can't be cancelled; cancelled ones can't come back.

## 8. Security middleware

Files: `internal/middleware/`, `internal/json/json.go`

- **Rate limiting (token bucket).** Each IP gets a bucket of tokens that
  refills at a steady rate; each request uses one. Login has a much smaller
  bucket to slow down password guessing.
- **Don't trust `X-Forwarded-For`** unless you're behind your own proxy:
  any client can set it to anything.
- **Body limit and strict JSON.** `MaxBytesReader` stops huge bodies.
  `DisallowUnknownFields` stops "mass assignment" (sending fields you
  shouldn't be able to set, like `role`).
- **CORS** is a browser rule. It decides which other websites' JavaScript
  may call your API. An empty list means none.
- **Panic recovery.** One bad request shouldn't take down the server.
- **HTTPS.** With TLS on, traffic can't be read or changed in between.
  HSTS tells browsers to always use HTTPS from then on.
