// Package catalog serves product records from an in-memory cache that a
// background sync keeps up to date with the database.
package catalog

import (
	"container/list"
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Product is one catalog record.
type Product struct {
	SKU         string `json:"sku"`
	Name        string `json:"name"`
	Description string `json:"description"`
	PriceCents  int64  `json:"price_cents"`
	Active      bool   `json:"active"`
}

// ErrNotFound is returned for a SKU the catalog does not hold.
var ErrNotFound = errors.New("product not found")

// Cache is a least-recently-used product cache. A limit of zero means the
// cache is not bounded.
type Cache struct {
	mu    sync.Mutex
	limit int
	ll    *list.List
	items map[string]*list.Element
	bytes int64
}

// NewCache returns a cache holding at most limit products, or every product
// when limit is zero.
func NewCache(limit int) *Cache {
	return &Cache{limit: limit, ll: list.New(), items: map[string]*list.Element{}}
}

// Get returns the cached product for sku.
func (c *Cache) Get(sku string) (Product, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.items[sku]; ok {
		c.ll.MoveToFront(e)
		return e.Value.(Product), true
	}
	return Product{}, false
}

// Put stores p, evicting the least recently used products past the limit.
func (c *Cache) Put(p Product) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.items[p.SKU]; ok {
		c.bytes += size(p) - size(e.Value.(Product))
		e.Value = p
		c.ll.MoveToFront(e)
		return
	}
	c.items[p.SKU] = c.ll.PushFront(p)
	c.bytes += size(p)
	for c.limit > 0 && c.ll.Len() > c.limit {
		old := c.ll.Back()
		c.ll.Remove(old)
		op := old.Value.(Product)
		delete(c.items, op.SKU)
		c.bytes -= size(op)
	}
}

// Stats returns the number of cached products and their approximate size.
func (c *Cache) Stats() (entries int, bytes int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len(), c.bytes
}

func size(p Product) int64 {
	return int64(len(p.SKU) + len(p.Name) + len(p.Description) + 16)
}

// Catalog reads products through the cache, falling back to the database.
type Catalog struct {
	pool  *pgxpool.Pool
	cache *Cache
}

// New returns a catalog over pool and cache.
func New(pool *pgxpool.Pool, cache *Cache) *Catalog {
	return &Catalog{pool: pool, cache: cache}
}

// Get returns the product for sku.
func (c *Catalog) Get(ctx context.Context, sku string) (Product, error) {
	if p, ok := c.cache.Get(sku); ok {
		return p, nil
	}
	var p Product
	err := c.pool.QueryRow(ctx,
		`SELECT sku, name, description, price_cents, active FROM products WHERE sku = $1`, sku,
	).Scan(&p.SKU, &p.Name, &p.Description, &p.PriceCents, &p.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	if err != nil {
		return Product{}, err
	}
	c.cache.Put(p)
	return p, nil
}

// List returns one page of active products ordered by SKU.
func (c *Catalog) List(ctx context.Context, after string, limit int) ([]Product, error) {
	rows, err := c.pool.Query(ctx,
		`SELECT sku, name, price_cents FROM products WHERE active AND sku > $1 ORDER BY sku LIMIT $2`, after, limit)
	if err != nil {
		return nil, err
	}
	ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Product, error) {
		p := Product{Active: true}
		return p, r.Scan(&p.SKU, &p.Name, &p.PriceCents)
	})
	if ps == nil {
		ps = []Product{}
	}
	return ps, err
}

// Sync walks the product table a page at a time, refreshing the cache, and
// starts over from the beginning after the last page. It returns when ctx is
// done.
func (c *Catalog) Sync(ctx context.Context, interval time.Duration, pageSize int) {
	t := time.NewTicker(interval)
	defer t.Stop()
	report := time.NewTicker(5 * time.Second)
	defer report.Stop()

	after := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-report.C:
			n, b := c.cache.Stats()
			slog.Info("catalog cache", "entries", n, "bytes", b)
		case <-t.C:
			next, err := c.syncPage(ctx, after, pageSize)
			if err != nil {
				if ctx.Err() == nil {
					slog.Warn("catalog sync", "err", err)
				}
				continue
			}
			after = next
		}
	}
}

func (c *Catalog) syncPage(ctx context.Context, after string, pageSize int) (string, error) {
	rows, err := c.pool.Query(ctx,
		`SELECT sku, name, description, price_cents, active FROM products WHERE sku > $1 ORDER BY sku LIMIT $2`,
		after, pageSize)
	if err != nil {
		return after, err
	}
	ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Product, error) {
		var p Product
		return p, r.Scan(&p.SKU, &p.Name, &p.Description, &p.PriceCents, &p.Active)
	})
	if err != nil {
		return after, err
	}
	for _, p := range ps {
		c.cache.Put(p)
	}
	if len(ps) < pageSize {
		return "", nil
	}
	return ps[len(ps)-1].SKU, nil
}
