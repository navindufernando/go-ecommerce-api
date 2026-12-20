# Go E-commerce API

A REST API for a small online shop, written in Go with PostgreSQL.

I built this while following Tiago's (sikozonpc) tutorial,
[ecom-go-api-project](https://github.com/sikozonpc/ecom-go-api-project).
The products/orders structure and the Go + Postgres + sqlc + Goose stack come
from there. On top of that I added users and login, admin permissions, stock
that can't be oversold, order cancelling, rate limiting and tests.

## What it does

- Customers sign up, log in and get a JWT access token (15 min) plus a refresh token
- Anyone can browse products; only admins can add, edit or remove them
- Logged in customers place orders; stock is reserved inside a transaction so two
  people can never buy the last item
- Customers only see and cancel their own orders; cancelling puts the stock back
- An `Idempotency-Key` header stops a retried request from creating a second order
- Admins move orders through `pending → paid → shipped`

## Stack

- Go standard library for HTTP (`net/http`, Go 1.22+ routing)
- PostgreSQL with [pgx](https://github.com/jackc/pgx)
- [sqlc](https://sqlc.dev) to generate Go code from SQL
- [Goose](https://github.com/pressly/goose) for migrations
- bcrypt for passwords (`golang.org/x/crypto`)
- Everything else is written by hand: JWT signing, rate limiter, CORS,
  middleware, validation

## Project structure

```
cmd/
  main.go                 config, database connection, create-admin command
  api.go                  routes, middleware, server and graceful shutdown
internal/
  adapters/postgresql/
    migrations/           goose migrations
    queries/              SQL that sqlc turns into Go
    sqlc/                 generated code (don't edit)
  auth/                   bcrypt passwords, JWTs, RequireAuth / RequireAdmin
  users/                  register, login, refresh, logout, me
  products/               product catalogue
  orders/                 placing, viewing and cancelling orders
  middleware/             request id, logging, panic recovery, CORS, rate limit
  json/                   read and write JSON
  env/                    read environment variables
docs/learning.md          notes on the concepts used in each part
requests.http             example requests
```

Feature packages keep HTTP handlers, business logic and request/response types
together.

## Running it

You need Go and Docker.

```bash
cp .env.example .env          # replace the local database password and JWT_SECRET
make up                       # starts postgres, runs migrations, starts the API
make admin email=you@example.com
curl localhost:8080/health
```

Keep `.env` private; it is ignored by Git. If your database password contains
URL-reserved characters, percent-encode it in `DATABASE_URL`.

Or run the API directly on your machine:

```bash
make db
make migrate-up
make run
```

Then try the calls in `requests.http` (works with the VS Code REST Client
extension or the JetBrains HTTP client).

## Endpoints

| Method | Path | Who |
|---|---|---|
| GET | `/health` | anyone |
| POST | `/v1/auth/register` | anyone |
| POST | `/v1/auth/login` | anyone |
| POST | `/v1/auth/refresh` | anyone with a refresh token |
| POST | `/v1/auth/logout` | anyone with a refresh token |
| GET | `/v1/me` | logged in |
| GET | `/v1/products?limit=20&after=0` | anyone |
| GET | `/v1/products/{id}` | anyone |
| POST | `/v1/products` | admin |
| PATCH | `/v1/products/{id}` | admin |
| DELETE | `/v1/products/{id}` | admin |
| POST | `/v1/orders` | logged in |
| GET | `/v1/orders?limit=20&before=0` | logged in (own orders) |
| GET | `/v1/orders/{id}` | owner or admin |
| POST | `/v1/orders/{id}/cancel` | owner or admin |
| PATCH | `/v1/orders/{id}` | admin (change status) |

Errors look like `{"error": "not enough stock: product 3 has 1 left"}`.

## Security

- Passwords hashed with bcrypt; never returned or logged
- JWTs signed with HMAC-SHA256; the header is checked so `alg: none` tokens are rejected
- Refresh tokens are stored as SHA-256 hashes and rotated on every use;
  reusing an old one logs the user out everywhere
- Role checks (`RequireAdmin`) on admin routes, ownership checks on orders
- Request bodies are limited to 1 MB and unknown JSON fields are rejected,
  so a client can't sneak in `"role": "admin"`
- All SQL goes through sqlc, which only produces parameterised queries
- Rate limiting per IP, much stricter on login/register
- CORS only for origins listed in `CORS_ALLOWED_ORIGINS`
- Secrets only from environment variables; the app won't start without `JWT_SECRET`
- HTTPS: set `TLS_CERT_FILE` and `TLS_KEY_FILE` (`make cert` creates a
  self-signed pair for local testing). In production you'd usually let the
  hosting platform or a reverse proxy handle TLS.

## Ideas for later

- Caching product reads (Redis)
- Metrics and tracing (Prometheus, OpenTelemetry)
- OpenAPI documentation
- Cart, payments, order confirmation emails
