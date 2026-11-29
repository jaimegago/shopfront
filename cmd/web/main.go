// Command web serves the storefront and forwards /api requests to the orders
// API.
package main

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/jaimegago/shopfront/internal/telemetry"
)

//go:embed static
var static embed.FS

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	service := os.Getenv("OTEL_SERVICE_NAME")
	if service == "" {
		service = envOr("SERVICE_NAME", "shopfront-web")
	}
	shutdown, err := telemetry.Setup(ctx, service, envOr("LOG_LEVEL", "info"))
	if err != nil {
		slog.Error("telemetry", "err", err)
		os.Exit(1)
	}
	defer shutdown(context.Background())

	apiURL, err := url.Parse(envOr("API_URL", "http://localhost:8080"))
	if err != nil {
		slog.Error("invalid configuration: API_URL", "err", err)
		os.Exit(1)
	}
	proxy := httputil.NewSingleHostReverseProxy(apiURL)
	proxy.Transport = otelhttp.NewTransport(http.DefaultTransport)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		slog.ErrorContext(r.Context(), "api unavailable", "err", err)
		http.Error(w, "the shop is temporarily unavailable", http.StatusBadGateway)
	}

	files, _ := fs.Sub(static, "static")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.Handle("/api/", proxy)
	mux.Handle("/", http.FileServerFS(files))

	addr := ":" + envOr("PORT", "3000")
	hs := &http.Server{
		Addr: addr,
		Handler: otelhttp.NewHandler(mux, "http.server",
			otelhttp.WithFilter(func(r *http.Request) bool { return r.URL.Path != "/healthz" })),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = hs.Shutdown(c)
	}()
	slog.Info("listening", "addr", addr, "api_url", apiURL.String())
	if err := hs.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("serve", "err", err)
		os.Exit(1)
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
