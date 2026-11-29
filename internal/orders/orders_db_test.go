package orders

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jaimegago/shopfront/internal/catalogimport"
	"github.com/jaimegago/shopfront/internal/migrate"
)

// testPool returns a pool on a fresh schema of the database named by
// SHOPFRONT_TEST_DATABASE_URL, migrated and loaded with a small catalog. The
// test is skipped when the variable is unset.
func testPool(t *testing.T, maxConns int32) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("SHOPFRONT_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("SHOPFRONT_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	schema := fmt.Sprintf("test_%d", rand.Uint32())

	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// An open transaction left behind by a failing test would block the
		// drop indefinitely.
		_, _ = admin.Exec(context.Background(), "SET lock_timeout = '2s'")
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		admin.Close(context.Background())
	})

	cc, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cc.RuntimeParams["search_path"] = schema
	conn, err := pgx.ConnectConfig(ctx, cc)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := migrate.Up(ctx, conn); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogimport.Import(ctx, conn, catalogimport.Options{Products: 80, DescriptionBytes: 64, Seed: 1}); err != nil {
		t.Fatal(err)
	}

	pc, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	pc.ConnConfig.RuntimeParams["search_path"] = schema
	pc.MaxConns = maxConns
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Close waits for every acquired connection; don't hang the run on
		// one that was never released.
		done := make(chan struct{})
		go func() { pool.Close(); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})
	return pool
}

// Rejected orders must give their connection back. SKU-000040 is
// discontinued in the generated catalog.
func TestRejectedOrdersReleaseTheirConnection(t *testing.T) {
	pool := testPool(t, 2)
	s := NewService(pool)

	for _, sku := range []string{"SKU-000040", "SKU-999999", "SKU-000040", "SKU-999999", "SKU-000040"} {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, err := s.Place(ctx, Request{
			CustomerEmail: "a@example.com",
			Items:         []Line{{SKU: "SKU-000001", Quantity: 1}, {SKU: sku, Quantity: 1}},
		})
		cancel()
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("%s: err = %v, want a validation error", sku, err)
		}
	}
	if n := pool.Stat().AcquiredConns(); n != 0 {
		t.Fatalf("%d connections still held after rejected orders", n)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := s.Place(ctx, Request{CustomerEmail: "a@example.com", Items: []Line{{SKU: "SKU-000001", Quantity: 1}}}); err != nil {
		t.Fatalf("order after rejections: %v", err)
	}
}
