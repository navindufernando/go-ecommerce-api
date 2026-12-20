package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	repo "github.com/navindufernando/go-ecommerce-api/internal/adapters/postgresql/sqlc"
	"github.com/navindufernando/go-ecommerce-api/internal/auth"
	"github.com/navindufernando/go-ecommerce-api/internal/json"
	"github.com/navindufernando/go-ecommerce-api/internal/middleware"
	"github.com/navindufernando/go-ecommerce-api/internal/orders"
	"github.com/navindufernando/go-ecommerce-api/internal/products"
	"github.com/navindufernando/go-ecommerce-api/internal/users"
)

type application struct {
	config config
	db     *pgxpool.Pool
}

type config struct {
	addr           string
	db             dbConfig
	jwt            jwtConfig
	tls            tlsConfig
	corsOrigins    []string
	rateLimit      float64
	rateBurst      int
	authRateLimit  float64
	authRateBurst  int
	requestTimeout time.Duration
}

type dbConfig struct {
	dsn      string
	maxConns int32
}

type jwtConfig struct {
	secret     string
	issuer     string
	audience   string
	accessTTL  time.Duration
	refreshTTL time.Duration
}

type tlsConfig struct {
	certFile string
	keyFile  string
}

func (c tlsConfig) enabled() bool {
	return c.certFile != "" && c.keyFile != ""
}

func (app *application) mount() http.Handler {
	queries := repo.New(app.db)
	tokens := auth.NewTokenMaker(app.config.jwt.secret, app.config.jwt.issuer, app.config.jwt.audience, app.config.jwt.accessTTL)

	productHandler := products.NewHandler(products.NewService(queries))
	orderHandler := orders.NewHandler(orders.NewService(queries, app.db))
	userHandler := users.NewHandler(users.NewService(queries, app.db, tokens, app.config.jwt.refreshTTL))

	loggedIn := func(h http.HandlerFunc) http.Handler { return auth.RequireAuth(tokens, h) }
	adminOnly := func(h http.HandlerFunc) http.Handler { return auth.RequireAdmin(tokens, h) }

	// login and register get a much stricter limit, to slow down password guessing
	authLimiter := middleware.NewRateLimiter(app.config.authRateLimit, app.config.authRateBurst)
	limited := func(h http.HandlerFunc) http.Handler { return authLimiter.Middleware(h) }

	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if err := app.db.Ping(r.Context()); err != nil {
			json.WriteError(w, http.StatusServiceUnavailable, "database unavailable")
			return
		}
		json.Write(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.Handle("POST /v1/auth/register", limited(userHandler.Register))
	mux.Handle("POST /v1/auth/login", limited(userHandler.Login))
	mux.Handle("POST /v1/auth/refresh", limited(userHandler.Refresh))
	mux.HandleFunc("POST /v1/auth/logout", userHandler.Logout)
	mux.Handle("GET /v1/me", loggedIn(userHandler.Me))

	mux.HandleFunc("GET /v1/products", productHandler.ListProducts)
	mux.HandleFunc("GET /v1/products/{id}", productHandler.GetProduct)
	mux.Handle("POST /v1/products", adminOnly(productHandler.CreateProduct))
	mux.Handle("PATCH /v1/products/{id}", adminOnly(productHandler.UpdateProduct))
	mux.Handle("DELETE /v1/products/{id}", adminOnly(productHandler.ArchiveProduct))

	mux.Handle("POST /v1/orders", loggedIn(orderHandler.PlaceOrder))
	mux.Handle("GET /v1/orders", loggedIn(orderHandler.ListOrders))
	mux.Handle("GET /v1/orders/{id}", loggedIn(orderHandler.GetOrder))
	mux.Handle("POST /v1/orders/{id}/cancel", loggedIn(orderHandler.CancelOrder))
	mux.Handle("PATCH /v1/orders/{id}", adminOnly(orderHandler.UpdateStatus))

	// Middleware runs top to bottom for every request.
	limiter := middleware.NewRateLimiter(app.config.rateLimit, app.config.rateBurst)

	var handler http.Handler = mux
	handler = middleware.Timeout(app.config.requestTimeout)(handler)
	handler = limiter.Middleware(handler)
	handler = middleware.CORS(app.config.corsOrigins)(handler)
	handler = middleware.SecureHeaders(handler)
	if app.config.tls.enabled() {
		handler = middleware.HSTS(handler)
	}
	handler = middleware.Recoverer(handler)
	handler = middleware.Logger(handler)
	handler = middleware.RequestID(handler)

	return handler
}

func (app *application) run(handler http.Handler) error {
	srv := &http.Server{
		Addr:              app.config.addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second, // stops clients that send headers very slowly
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      app.config.requestTimeout + 5*time.Second,
		IdleTimeout:       time.Minute,
	}

	serverErr := make(chan error, 1)
	go func() {
		var err error
		if app.config.tls.enabled() {
			log.Printf("server listening on https://localhost%s", app.config.addr)
			err = srv.ListenAndServeTLS(app.config.tls.certFile, app.config.tls.keyFile)
		} else {
			log.Printf("server listening on http://localhost%s", app.config.addr)
			err = srv.ListenAndServe()
		}
		if !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	// Wait for Ctrl+C or a stop signal from Docker.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-serverErr:
		return err
	case <-stop:
	}

	// Graceful shutdown: stop taking new requests, but let the ones in
	// progress (like someone placing an order) finish first.
	log.Println("shutting down...")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}
