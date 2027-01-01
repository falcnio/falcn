package gateway

import (
	"context"
	"errors"
	"time"
)

// The collector fills the store without visitors. At one read every ten seconds
// it takes 6 of the 20 reads a minute and leaves the rest for them.
const fragmentCollectEvery = 10 * time.Second

// Collect runs until ctx ends. It needs a Store.
func (f *FragmentSearch) Collect(ctx context.Context) {
	ticker := time.NewTicker(fragmentCollectEvery)
	defer ticker.Stop()
	for tick := 0; ; tick++ {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := f.collectStep(ctx, tick, now); err != nil && ctx.Err() == nil {
				f.warn("Fragment collection step failed", err)
			}
		}
	}
}

// marketLists is what the collector reads when: one step in every `every`, at
// the given offset. Auctions and sales move fastest.
var marketLists = []struct {
	kind, filter  string
	every, offset int
}{
	{"username", "auction", 30, 0}, {"number", "auction", 30, 5},
	{"username", "sold", 30, 10}, {"number", "sold", 30, 15},
	{"username", "sale", 90, 20}, {"number", "sale", 90, 50},
}

// collectStep makes at most one read: a market list when one is due, otherwise
// the page most in need.
func (f *FragmentSearch) collectStep(ctx context.Context, tick int, now time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, fragmentCollectEvery)
	defer cancel()
	for _, list := range marketLists {
		if tick%list.every == list.offset {
			_, err := f.read(ctx, list.kind, "", list.filter, 0, now)
			return err
		}
	}
	kind, value, err := f.Store.NextDue(ctx, now)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.page(ctx, kind, value, now)
	// A stored copy means the live read failed, like an error.
	if errors.Is(err, errLookupBusy) {
		return nil
	}
	if tried := f.Store.Tried(ctx, kind, value, now); tried != nil {
		return tried
	}
	return err
}
