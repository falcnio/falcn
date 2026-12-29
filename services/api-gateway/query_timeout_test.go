package gateway

import (
	"context"
	"testing"
	"time"
)

// The heavy aggregate reads (search snapshot, collections/items lists)
// deliberately carry wider DB budgets than detail reads so projection
// load degrades latency instead of failing the catalog outright.
func TestQueryTimeoutBudgets(t *testing.T) {
	cases := []struct {
		name string
		fn   func(context.Context) (context.Context, context.CancelFunc)
		want time.Duration
	}{
		{"detail paths", dbQueryCtx, 5 * time.Second},
		{"search snapshot", dbSearchCtx, 20 * time.Second},
		{"collections/items lists", dbListCtx, 15 * time.Second},
	}
	for _, tc := range cases {
		ctx, cancel := tc.fn(context.Background())
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatalf("%s: no deadline", tc.name)
		}
		if got := time.Until(deadline); got < tc.want-2*time.Second || got > tc.want {
			t.Fatalf("%s: budget = %v, want ~%v", tc.name, got, tc.want)
		}
		cancel()
	}
}
