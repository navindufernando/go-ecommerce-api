package main

import (
	"context"
	"flag"
	"log"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	repo "github.com/navindufernando/go-ecommerce-api/internal/adapters/postgresql/sqlc"
	"github.com/navindufernando/go-ecommerce-api/internal/auth"
	"github.com/navindufernando/go-ecommerce-api/internal/env"
	"github.com/navindufernando/go-ecommerce-api/internal/users"
)

func main() {
	ctx := context.Background()

	cfg := config{
		addr: env.GetString("ADDR", ":8080"),
		db: dbConfig{
			dsn:      env.GetString("DATABASE_URL", ""),
			maxConns: int32(env.GetInt("DB_MAX_CONNS", 10)),
		},
		jwt: jwtConfig{
			secret:     env.GetString("JWT_SECRET", ""),
			issuer:     env.GetString("JWT_ISSUER", "go-ecommerce-api"),
			audience:   env.GetString("JWT_AUDIENCE", "go-ecommerce-api"),
			accessTTL:  env.GetDuration("ACCESS_TOKEN_TTL", 15*time.Minute),
			refreshTTL: env.GetDuration("REFRESH_TOKEN_TTL", 7*24*time.Hour),
		},
		tls: tlsConfig{
			certFile: env.GetString("TLS_CERT_FILE", ""),
			keyFile:  env.GetString("TLS_KEY_FILE", ""),
		},
		corsOrigins:    env.GetList("CORS_ALLOWED_ORIGINS"),
		rateLimit:      env.GetFloat("RATE_LIMIT_PER_SECOND", 20),
		rateBurst:      env.GetInt("RATE_LIMIT_BURST", 40),
		authRateLimit:  env.GetFloat("AUTH_RATE_LIMIT_PER_SECOND", 0.5),
		authRateBurst:  env.GetInt("AUTH_RATE_LIMIT_BURST", 5),
		requestTimeout: env.GetDuration("REQUEST_TIMEOUT", 10*time.Second),
	}

	// Secrets only come from the environment. Refuse to start without them
	// rather than run with a missing or weak secret.
	if cfg.db.dsn == "" {
		log.Fatal("DATABASE_URL is not set")
	}
	if len(cfg.jwt.secret) < 32 {
		log.Fatal("JWT_SECRET must be at least 32 characters")
	}

	poolConfig, err := pgxpool.ParseConfig(cfg.db.dsn)
	if err != nil {
		// don't print err: it can contain the database password
		log.Fatal("DATABASE_URL is not a valid connection string")
	}
	poolConfig.MaxConns = cfg.db.maxConns

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("can't reach the database: %v", err)
	}
	log.Println("connected to database")

	if len(os.Args) > 1 && os.Args[1] == "create-admin" {
		createAdmin(ctx, cfg, pool, os.Args[2:])
		return
	}

	api := application{
		config: cfg,
		db:     pool,
	}

	if err := api.run(api.mount()); err != nil {
		log.Fatal(err)
	}
}

// createAdmin makes an admin account. Admins can't sign up through the API.
//
//	ADMIN_PASSWORD=... go run ./cmd create-admin -email admin@example.com
//
// The password comes from an environment variable so it doesn't end up in
// your shell history.
func createAdmin(ctx context.Context, cfg config, pool *pgxpool.Pool, args []string) {
	flags := flag.NewFlagSet("create-admin", flag.ExitOnError)
	email := flags.String("email", "", "admin email")
	flags.Parse(args)

	password := os.Getenv("ADMIN_PASSWORD")
	if *email == "" || password == "" {
		log.Fatal("usage: ADMIN_PASSWORD=... go run ./cmd create-admin -email admin@example.com")
	}

	tokens := auth.NewTokenMaker(cfg.jwt.secret, cfg.jwt.issuer, cfg.jwt.audience, cfg.jwt.accessTTL)
	service := users.NewService(repo.New(pool), pool, tokens, cfg.jwt.refreshTTL)

	user, err := service.CreateAdmin(ctx, *email, password)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("admin %s created with id %d", user.Email, user.ID)
}
