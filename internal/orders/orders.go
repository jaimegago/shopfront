// Package orders places and reads orders.
package orders

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Line is one item in an order request.
type Line struct {
	SKU      string `json:"sku"`
	Quantity int    `json:"quantity"`
}

// Request is a request to place an order.
type Request struct {
	CustomerEmail string `json:"customer_email"`
	Items         []Line `json:"items"`
}

// Order is a placed order.
type Order struct {
	ID            int64       `json:"id"`
	CustomerEmail string      `json:"customer_email"`
	Status        string      `json:"status"`
	TotalCents    int64       `json:"total_cents"`
	CreatedAt     time.Time   `json:"created_at"`
	Lines         []OrderLine `json:"lines"`
}

// OrderLine is one priced line of a placed order.
type OrderLine struct {
	SKU        string `json:"sku"`
	Quantity   int    `json:"quantity"`
	PriceCents int64  `json:"price_cents"`
}

// ValidationError reports a request the service will not accept.
type ValidationError struct{ Reason string }

func (e *ValidationError) Error() string { return e.Reason }

// ErrNotFound is returned for an order id that does not exist.
var ErrNotFound = errors.New("order not found")

// Service places orders against the database.
type Service struct {
	pool *pgxpool.Pool
}

// NewService returns a service over pool.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Place validates and prices req and records it as one order.
func (s *Service) Place(ctx context.Context, req Request) (Order, error) {
	if err := validate(req); err != nil {
		return Order{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, fmt.Errorf("begin transaction: %w", err)
	}
	// Every return before Commit must release the transaction, or its
	// connection never goes back to the pool. After Commit, Rollback returns
	// ErrTxClosed, which is expected and not logged.
	defer func() {
		if err := tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			slog.WarnContext(ctx, "roll back order", "err", err)
		}
	}()

	o := Order{CustomerEmail: req.CustomerEmail, Status: "placed"}
	for _, it := range req.Items {
		var price int64
		var active bool
		err := tx.QueryRow(ctx, `SELECT price_cents, active FROM products WHERE sku = $1`, it.SKU).Scan(&price, &active)
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, &ValidationError{Reason: "unknown product " + it.SKU}
		}
		if err != nil {
			return Order{}, fmt.Errorf("price %s: %w", it.SKU, err)
		}
		if !active {
			return Order{}, &ValidationError{Reason: "product " + it.SKU + " is no longer available"}
		}
		o.Lines = append(o.Lines, OrderLine{SKU: it.SKU, Quantity: it.Quantity, PriceCents: price})
		o.TotalCents += price * int64(it.Quantity)
	}

	if err := tx.QueryRow(ctx,
		`INSERT INTO orders (customer_email, total_cents) VALUES ($1, $2) RETURNING id, created_at`,
		o.CustomerEmail, o.TotalCents,
	).Scan(&o.ID, &o.CreatedAt); err != nil {
		return Order{}, fmt.Errorf("insert order: %w", err)
	}
	for i, l := range o.Lines {
		if _, err := tx.Exec(ctx,
			`INSERT INTO order_lines (order_id, line_no, sku, quantity, price_cents) VALUES ($1, $2, $3, $4, $5)`,
			o.ID, i+1, l.SKU, l.Quantity, l.PriceCents,
		); err != nil {
			return Order{}, fmt.Errorf("insert order line: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Order{}, fmt.Errorf("commit order: %w", err)
	}
	return o, nil
}

// Get returns the order with id.
func (s *Service) Get(ctx context.Context, id int64) (Order, error) {
	o := Order{ID: id}
	err := s.pool.QueryRow(ctx,
		`SELECT customer_email, status, total_cents, created_at FROM orders WHERE id = $1`, id,
	).Scan(&o.CustomerEmail, &o.Status, &o.TotalCents, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	rows, err := s.pool.Query(ctx,
		`SELECT sku, quantity, price_cents FROM order_lines WHERE order_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return Order{}, err
	}
	o.Lines, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (OrderLine, error) {
		var l OrderLine
		return l, r.Scan(&l.SKU, &l.Quantity, &l.PriceCents)
	})
	return o, err
}

func validate(req Request) error {
	if !strings.Contains(req.CustomerEmail, "@") {
		return &ValidationError{Reason: "customer_email must be an email address"}
	}
	if len(req.Items) == 0 {
		return &ValidationError{Reason: "an order needs at least one item"}
	}
	if len(req.Items) > 50 {
		return &ValidationError{Reason: "an order may have at most 50 items"}
	}
	for _, it := range req.Items {
		if it.SKU == "" || it.Quantity < 1 || it.Quantity > 99 {
			return &ValidationError{Reason: "each item needs a sku and a quantity from 1 to 99"}
		}
	}
	return nil
}
