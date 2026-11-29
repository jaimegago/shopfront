package catalogimport

import (
	"reflect"
	"testing"
)

func TestGenerateIsRepeatable(t *testing.T) {
	o := Options{Products: 200, DescriptionBytes: 512, Seed: 7}
	if !reflect.DeepEqual(Generate(o), Generate(o)) {
		t.Fatal("same options produced different catalogs")
	}
}

func TestGenerateShape(t *testing.T) {
	rows := Generate(Options{Products: 80, DescriptionBytes: 256, Seed: 1})
	if rows[0].SKU != "SKU-000001" || rows[79].SKU != "SKU-000080" {
		t.Fatalf("SKUs = %s .. %s", rows[0].SKU, rows[79].SKU)
	}
	inactive := 0
	for _, r := range rows {
		if len(r.Description) < 256 {
			t.Fatalf("%s description is %d bytes", r.SKU, len(r.Description))
		}
		if !r.Active {
			inactive++
		}
	}
	if inactive != 2 {
		t.Fatalf("inactive = %d, want 2", inactive)
	}
}
