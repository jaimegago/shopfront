// Package store owns the Postgres connection pool.
package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/jaimegago/shopfront/internal/config"
)

var tracer = otel.Tracer("github.com/jaimegago/shopfront/internal/store")

// Open connects to Postgres, retrying until ctx is done so the API can start
// before the database is accepting connections.
func Open(ctx context.Context, c config.Database) (*pgxpool.Pool, error) {
	pc, err := pgxpool.ParseConfig(c.DSN())
	if err != nil {
		return nil, fmt.Errorf("parse database config: %w", err)
	}
	pc.MaxConns = int32(c.PoolMax)
	pc.ConnConfig.Tracer = queryTracer{}

	var lastErr error
	for {
		pool, err := pgxpool.NewWithConfig(ctx, pc)
		if err == nil {
			if err = pool.Ping(ctx); err == nil {
				return pool, nil
			}
			pool.Close()
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("connect to database: %w", lastErr)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// RegisterPoolMetrics reports the pool's connection counts using the OTel
// database client semantic conventions.
func RegisterPoolMetrics(pool *pgxpool.Pool, poolName string) error {
	m := otel.Meter("github.com/jaimegago/shopfront/internal/store")
	count, err := m.Int64ObservableUpDownCounter("db.client.connection.count",
		metric.WithDescription("Number of connections in the pool, by state."), metric.WithUnit("{connection}"))
	if err != nil {
		return err
	}
	max, err := m.Int64ObservableUpDownCounter("db.client.connection.max",
		metric.WithDescription("Maximum number of open connections allowed."), metric.WithUnit("{connection}"))
	if err != nil {
		return err
	}
	wait, err := m.Float64ObservableCounter("db.client.connection.wait_time.total",
		metric.WithDescription("Total time spent waiting for a free connection."), metric.WithUnit("s"))
	if err != nil {
		return err
	}
	name := attribute.String("db.client.connection.pool.name", poolName)
	_, err = m.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s := pool.Stat()
		o.ObserveInt64(count, int64(s.AcquiredConns()), metric.WithAttributes(name, attribute.String("db.client.connection.state", "used")))
		o.ObserveInt64(count, int64(s.IdleConns()), metric.WithAttributes(name, attribute.String("db.client.connection.state", "idle")))
		o.ObserveInt64(max, int64(s.MaxConns()), metric.WithAttributes(name))
		o.ObserveFloat64(wait, s.EmptyAcquireWaitTime().Seconds(), metric.WithAttributes(name))
		return nil
	}, count, max, wait)
	return err
}

// queryTracer records a span per query.
type queryTracer struct{}

type spanKey struct{}

func (queryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	ctx, span := tracer.Start(ctx, operation(d.SQL), trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("db.system.name", "postgresql"),
			attribute.String("db.query.text", d.SQL),
		))
	return context.WithValue(ctx, spanKey{}, span)
}

func (queryTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	span, ok := ctx.Value(spanKey{}).(trace.Span)
	if !ok {
		return
	}
	if d.Err != nil {
		span.RecordError(d.Err)
		span.SetStatus(codes.Error, d.Err.Error())
	}
	span.End()
}

type acquireKey struct{}

func (queryTracer) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	ctx, span := tracer.Start(ctx, "acquire connection", trace.WithAttributes(
		attribute.String("db.system.name", "postgresql")))
	return context.WithValue(ctx, acquireKey{}, span)
}

func (queryTracer) TraceAcquireEnd(ctx context.Context, _ *pgxpool.Pool, d pgxpool.TraceAcquireEndData) {
	span, ok := ctx.Value(acquireKey{}).(trace.Span)
	if !ok {
		return
	}
	if d.Err != nil {
		span.RecordError(d.Err)
		span.SetStatus(codes.Error, d.Err.Error())
	}
	span.End()
}

// operation names a span after the statement's first keyword, such as
// "SELECT" or "INSERT".
func operation(sql string) string {
	if f := strings.Fields(sql); len(f) > 0 {
		return strings.ToUpper(f[0])
	}
	return "query"
}
