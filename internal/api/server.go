// Package api serves the orders HTTP API.
package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync/atomic"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/jaimegago/shopfront/internal/catalog"
	"github.com/jaimegago/shopfront/internal/mail"
	"github.com/jaimegago/shopfront/internal/orders"
)

// Server routes API requests.
type Server struct {
	Orders  *orders.Service
	Catalog *catalog.Catalog
	Mail    *mail.Sender // nil when confirmation mail is off

	ready atomic.Bool
}

// SetReady marks the server ready to receive traffic.
func (s *Server) SetReady() { s.ready.Store(true) }

// Handler returns the instrumented HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", s.readyz)
	mux.HandleFunc("GET /api/products", s.listProducts)
	mux.HandleFunc("GET /api/products/{sku}", s.getProduct)
	mux.HandleFunc("POST /api/orders", s.placeOrder)
	mux.HandleFunc("GET /api/orders/{id}", s.getOrder)
	return otelhttp.NewHandler(logRequests(mux), "http.server",
		otelhttp.WithFilter(func(r *http.Request) bool { return r.URL.Path != "/healthz" && r.URL.Path != "/readyz" }))
}

func (s *Server) readyz(w http.ResponseWriter, _ *http.Request) {
	if !s.ready.Load() {
		http.Error(w, "starting", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) listProducts(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 100 {
		limit = 24
	}
	ps, err := s.Catalog.List(r.Context(), r.URL.Query().Get("after"), limit)
	if err != nil {
		serverError(w, r, "list products", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"products": ps})
}

func (s *Server) getProduct(w http.ResponseWriter, r *http.Request) {
	p, err := s.Catalog.Get(r.Context(), r.PathValue("sku"))
	if errors.Is(err, catalog.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		serverError(w, r, "get product", err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) placeOrder(w http.ResponseWriter, r *http.Request) {
	var req orders.Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	o, err := s.Orders.Place(r.Context(), req)
	var ve *orders.ValidationError
	if errors.As(err, &ve) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": ve.Reason})
		return
	}
	if err != nil {
		serverError(w, r, "place order", err)
		return
	}
	if s.Mail != nil {
		s.Mail.Enqueue(mail.Confirmation{OrderID: o.ID, To: o.CustomerEmail, TotalCents: o.TotalCents})
	}
	writeJSON(w, http.StatusCreated, o)
}

func (s *Server) getOrder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": orders.ErrNotFound.Error()})
		return
	}
	o, err := s.Orders.Get(r.Context(), id)
	if errors.Is(err, orders.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		serverError(w, r, "get order", err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func serverError(w http.ResponseWriter, r *http.Request, op string, err error) {
	slog.ErrorContext(r.Context(), op+" failed", "err", err)
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "temporarily unavailable, try again"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
