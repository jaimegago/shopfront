// Command shopper sends steady shopper traffic to the storefront: product
// views, catalog pages and orders, in a fixed mix from a fixed seed, so two
// runs with the same settings send the same requests. It is used for smoke and
// capacity checks and for keeping dashboards populated in staging.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"
)

type settings struct {
	target      string
	host        string
	rate        float64
	orderRatio  float64
	listRatio   float64
	catalogSize int
	seed        uint64
	concurrency int
}

func load() settings {
	return settings{
		target:      envOr("SHOPPER_TARGET", "http://localhost:3000"),
		host:        os.Getenv("SHOPPER_HOST"),
		rate:        envFloat("SHOPPER_RATE", 5),
		orderRatio:  envFloat("SHOPPER_ORDER_RATIO", 0.25),
		listRatio:   envFloat("SHOPPER_LIST_RATIO", 0.05),
		catalogSize: int(envFloat("SHOPPER_CATALOG_SIZE", 20000)),
		seed:        uint64(envFloat("SHOPPER_SEED", 1)),
		concurrency: int(envFloat("SHOPPER_CONCURRENCY", 64)),
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "shopper"))

	s := load()
	slog.Info("starting", "target", s.target, "rate", s.rate, "order_ratio", s.orderRatio, "seed", s.seed)

	r := rand.New(rand.NewPCG(s.seed, s.seed+1))
	client := &http.Client{Timeout: 15 * time.Second}
	st := newStats()
	sem := make(chan struct{}, s.concurrency)
	var wg sync.WaitGroup

	tick := time.NewTicker(time.Duration(float64(time.Second) / s.rate))
	defer tick.Stop()
	report := time.NewTicker(10 * time.Second)
	defer report.Stop()

	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-report.C:
			st.report()
		case <-tick.C:
			req := next(r, s)
			select {
			case sem <- struct{}{}:
			default:
				st.record("skipped", 0)
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				st.record(do(ctx, client, s, req))
			}()
		}
	}
}

type request struct {
	kind   string
	method string
	path   string
	body   []byte
}

// next picks the next request. The random source is only used from the main
// loop, so the sequence depends on the seed alone.
func next(r *rand.Rand, s settings) request {
	sku := func() string { return fmt.Sprintf("SKU-%06d", 1+r.IntN(s.catalogSize)) }
	switch x := r.Float64(); {
	case x < s.orderRatio:
		n := 1 + r.IntN(3)
		items := make([]map[string]any, n)
		for i := range items {
			items[i] = map[string]any{"sku": sku(), "quantity": 1 + r.IntN(2)}
		}
		body, _ := json.Marshal(map[string]any{
			"customer_email": fmt.Sprintf("customer%04d@example.com", r.IntN(5000)),
			"items":          items,
		})
		return request{kind: "order", method: http.MethodPost, path: "/api/orders", body: body}
	case x < s.orderRatio+s.listRatio:
		return request{kind: "list", method: http.MethodGet, path: "/api/products?limit=24&after=" + sku()}
	default:
		return request{kind: "view", method: http.MethodGet, path: "/api/products/" + sku()}
	}
}

func do(ctx context.Context, c *http.Client, s settings, rq request) (string, time.Duration) {
	req, err := http.NewRequestWithContext(ctx, rq.method, s.target+rq.path, bytes.NewReader(rq.body))
	if err != nil {
		return "error", 0
	}
	if rq.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.host != "" {
		req.Host = s.host
	}
	start := time.Now()
	res, err := c.Do(req)
	d := time.Since(start)
	if err != nil {
		return rq.kind + " error", d
	}
	res.Body.Close()
	return rq.kind + " " + strconv.Itoa(res.StatusCode), d
}

type stats struct {
	mu        sync.Mutex
	counts    map[string]int
	latencies []time.Duration
}

func newStats() *stats { return &stats{counts: map[string]int{}} }

func (s *stats) record(outcome string, d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counts[outcome]++
	if d > 0 {
		s.latencies = append(s.latencies, d)
	}
}

func (s *stats) report() {
	s.mu.Lock()
	counts, lat := s.counts, s.latencies
	s.counts, s.latencies = map[string]int{}, nil
	s.mu.Unlock()
	slices.Sort(lat)
	pct := func(p float64) int64 {
		if len(lat) == 0 {
			return 0
		}
		return lat[int(p*float64(len(lat)-1))].Milliseconds()
	}
	slog.Info("traffic", "outcomes", counts, "p50_ms", pct(0.50), "p99_ms", pct(0.99))
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envFloat(key string, def float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(key), 64); err == nil {
		return v
	}
	return def
}
