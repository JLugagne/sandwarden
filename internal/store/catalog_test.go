package store

import (
	"context"
	"testing"
)

func TestCatalogSizesCountsPerStore(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	if err := st.ReplaceKitItems(ctx, "kits", []KitItem{
		{Store: "kits", Kind: "mixin", Name: "go-lint", RelPath: "go-lint"},
	}); err != nil {
		t.Fatalf("ReplaceKitItems: %v", err)
	}

	kits, err := st.CatalogSizes(ctx, "kit")
	if err != nil {
		t.Fatalf("CatalogSizes kit: %v", err)
	}
	if kits["kits"] != 1 || len(kits) != 1 {
		t.Fatalf("kit sizes = %+v", kits)
	}
	other, err := st.CatalogSizes(ctx, "skill")
	if err != nil {
		t.Fatalf("CatalogSizes skill: %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("non-kit sizes = %+v", other)
	}
}
