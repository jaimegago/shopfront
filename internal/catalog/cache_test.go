package catalog

import (
	"fmt"
	"testing"
)

func product(i int) Product {
	return Product{SKU: fmt.Sprintf("SKU-%06d", i), Name: "Item", Description: "abc", PriceCents: 100}
}

func TestCacheEvictsLeastRecentlyUsed(t *testing.T) {
	c := NewCache(2)
	c.Put(product(1))
	c.Put(product(2))
	c.Get(product(1).SKU)
	c.Put(product(3))

	if _, ok := c.Get(product(2).SKU); ok {
		t.Fatal("SKU 2 should have been evicted")
	}
	for _, i := range []int{1, 3} {
		if _, ok := c.Get(product(i).SKU); !ok {
			t.Fatalf("SKU %d should be cached", i)
		}
	}
	if n, _ := c.Stats(); n != 2 {
		t.Fatalf("entries = %d", n)
	}
}

func TestCacheWithoutLimitKeepsEverything(t *testing.T) {
	c := NewCache(0)
	for i := range 5000 {
		c.Put(product(i))
	}
	if n, _ := c.Stats(); n != 5000 {
		t.Fatalf("entries = %d", n)
	}
}

func TestCacheReplaceKeepsSizeAccurate(t *testing.T) {
	c := NewCache(10)
	p := product(1)
	c.Put(p)
	_, before := c.Stats()
	p.Description = "a much longer description than before"
	c.Put(p)
	_, after := c.Stats()
	if after-before != int64(len(p.Description)-3) {
		t.Fatalf("size moved by %d", after-before)
	}
}
