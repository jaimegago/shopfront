// Package catalogimport loads the product catalog into an empty database.
//
// The catalog is generated from a fixed seed, so every import produces the same
// SKUs, names, descriptions and prices.
package catalogimport

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Options controls the size of the generated catalog.
type Options struct {
	Products         int
	DescriptionBytes int
	Seed             uint64
}

// Import loads the catalog when the products table is empty and reports how
// many products it loaded. It loads nothing into a table that has rows.
func Import(ctx context.Context, conn *pgx.Conn, o Options) (int, error) {
	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM products`).Scan(&n); err != nil {
		return 0, err
	}
	if n > 0 {
		return 0, nil
	}
	rows := Generate(o)
	copied, err := conn.CopyFrom(ctx, pgx.Identifier{"products"},
		[]string{"sku", "name", "description", "price_cents", "active"},
		pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) {
			r := rows[i]
			return []any{r.SKU, r.Name, r.Description, r.PriceCents, r.Active}, nil
		}))
	return int(copied), err
}

// Row is one generated product.
type Row struct {
	SKU         string
	Name        string
	Description string
	PriceCents  int64
	Active      bool
}

var (
	adjectives = []string{"Compact", "Heavy-duty", "Cordless", "Folding", "Stainless", "Insulated", "Adjustable", "Magnetic", "Waterproof", "Lightweight", "Modular", "Ergonomic"}
	nouns      = []string{"Drill", "Lantern", "Kettle", "Backpack", "Toolbox", "Thermos", "Desk Lamp", "Tent", "Cutting Board", "Jacket", "Speaker", "Bike Pump", "Planter", "Notebook", "Headphones", "Skillet"}
	words      = strings.Fields(`durable everyday design tested materials finish comfortable grip
		easy to clean fits most standard sizes includes carrying case warranty covers parts
		and labour for two years designed for indoor and outdoor use quick setup no tools
		required recycled packaging replacement parts available rated for daily use
		balanced weight long battery life charges over usb soft touch coating`)
)

// Generate returns the catalog for o. Every fortieth product is discontinued.
func Generate(o Options) []Row {
	r := rand.New(rand.NewPCG(o.Seed, o.Seed^0x9e3779b97f4a7c15))
	rows := make([]Row, o.Products)
	for i := range rows {
		var b strings.Builder
		for b.Len() < o.DescriptionBytes {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(words[r.IntN(len(words))])
		}
		rows[i] = Row{
			SKU:         fmt.Sprintf("SKU-%06d", i+1),
			Name:        adjectives[r.IntN(len(adjectives))] + " " + nouns[r.IntN(len(nouns))],
			Description: b.String(),
			PriceCents:  int64(499 + r.IntN(30000)),
			Active:      (i+1)%40 != 0,
		}
	}
	return rows
}
