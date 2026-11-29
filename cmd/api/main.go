// Command api serves the orders API. It also carries the database
// maintenance commands the deployment runs before the API starts:
//
//	api                  serve the API (the default)
//	api migrate          apply pending schema migrations
//	api import-catalog   load the product catalog into an empty database
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jaimegago/shopfront/internal/api"
	"github.com/jaimegago/shopfront/internal/catalog"
	"github.com/jaimegago/shopfront/internal/catalogimport"
	"github.com/jaimegago/shopfront/internal/config"
	"github.com/jaimegago/shopfront/internal/mail"
	"github.com/jaimegago/shopfront/internal/migrate"
	"github.com/jaimegago/shopfront/internal/orders"
	"github.com/jaimegago/shopfront/internal/store"
	"github.com/jaimegago/shopfront/internal/telemetry"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve(ctx)
	case "migrate":
		err = runMigrate(ctx)
	case "import-catalog":
		err = importCatalog(ctx)
	default:
		err = fmt.Errorf("unknown command %q", cmd)
	}
	if err != nil {
		slog.Error(cmd+" failed", "err", err)
		os.Exit(1)
	}
}

func serve(ctx context.Context) error {
	cfg, err := config.LoadAPI()
	shutdown, terr := telemetry.Setup(ctx, cfg.ServiceName, cfg.LogLevel)
	if terr != nil {
		return fmt.Errorf("telemetry: %w", terr)
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = shutdown(c)
	}()
	if err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	slog.Info("starting",
		"port", cfg.Port,
		"db_host", cfg.DB.Host,
		"db_pool_max", cfg.DB.PoolMax,
		"db_acquire_timeout", cfg.DB.AcquireTimeout.String(),
		"smtp_enabled", cfg.SMTP.Enabled(),
		"cache_max_entries", cfg.CacheMaxEntries,
	)

	openCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	pool, err := store.Open(openCtx, cfg.DB)
	cancel()
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := store.RegisterPoolMetrics(pool, "orders"); err != nil {
		return err
	}

	cat := catalog.New(pool, catalog.NewCache(cfg.CacheMaxEntries))
	go cat.Sync(ctx, cfg.CatalogSyncInterval, cfg.CatalogSyncPageSize)

	srv := &api.Server{Orders: orders.NewService(pool), Catalog: cat}
	if cfg.SMTP.Enabled() {
		srv.Mail = mail.NewSender(cfg.SMTP.Host, cfg.SMTP.Port, cfg.SMTP.From)
		go srv.Mail.Run(ctx)
	}

	h := withTimeouts(srv.Handler(), cfg.DB.AcquireTimeout, cfg.DB.QueryTimeout)
	hs := &http.Server{Addr: ":" + strconv.Itoa(cfg.Port), Handler: h, ReadHeaderTimeout: 5 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	srv.SetReady()
	slog.Info("listening", "addr", hs.Addr)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := hs.Shutdown(c); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// withTimeouts bounds each request by the time it may wait for a connection
// plus the time its queries may run.
func withTimeouts(next http.Handler, acquire, query time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), acquire+query)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func connect(ctx context.Context) (*pgx.Conn, error) {
	d, err := config.LoadDatabase()
	if err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		conn, err := pgx.Connect(ctx, d.DSN())
		if err == nil {
			return conn, nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return nil, fmt.Errorf("connect to database: %w", err)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func runMigrate(ctx context.Context) error {
	setupLogging()
	conn, err := connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	ran, err := migrate.Up(ctx, conn)
	if err != nil {
		return err
	}
	slog.Info("migrations complete", "applied", len(ran))
	return nil
}

func importCatalog(ctx context.Context) error {
	setupLogging()
	o := catalogimport.Options{
		Products:         envInt("CATALOG_PRODUCTS", 20000),
		DescriptionBytes: envInt("CATALOG_DESCRIPTION_BYTES", 6144),
		Seed:             uint64(envInt("CATALOG_SEED", 1)),
	}
	conn, err := connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	start := time.Now()
	n, err := catalogimport.Import(ctx, conn, o)
	if err != nil {
		return err
	}
	if n == 0 {
		slog.Info("catalog already present, nothing imported")
		return nil
	}
	slog.Info("catalog imported", "products", n, "duration_ms", time.Since(start).Milliseconds())
	return nil
}

func setupLogging() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("version", telemetry.Version))
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return def
}
