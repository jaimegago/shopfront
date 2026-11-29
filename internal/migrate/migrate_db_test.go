package migrate

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Every migration must apply to an empty database, and a second run must find
// nothing to do. Runs when SHOPFRONT_TEST_DATABASE_URL is set.
func TestMigrationsApplyToEmptyDatabase(t *testing.T) {
	url := os.Getenv("SHOPFRONT_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("SHOPFRONT_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	schema := fmt.Sprintf("test_%d", rand.Uint32())

	cc, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.ConnectConfig(ctx, cc)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer conn.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	if _, err := conn.Exec(ctx, "SET search_path = "+schema); err != nil {
		t.Fatal(err)
	}

	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	ran, err := Up(ctx, conn)
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	if len(ran) != len(all) {
		t.Fatalf("applied %d of %d migrations", len(ran), len(all))
	}
	ran, err = Up(ctx, conn)
	if err != nil || len(ran) != 0 {
		t.Fatalf("second run applied %v, err %v", ran, err)
	}
}
