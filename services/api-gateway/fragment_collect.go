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

// collectStep makes at most one read: the auction and sold lists every five
// minutes, the sale list every fifteen, otherwise the page most in need.
func (f *FragmentSearch) collectStep(ctx context.Context, tick int, now time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, fragmentCollectEvery)
	defer cancel()
	list := ""
	switch {
	case tick%30 == 0:
		list = "auction"
	case tick%30 == 10:
		list = "sold"
	case tick%90 == 20:
		list = "sale"
	}
	if list != "" {
		_, err := f.read(ctx, "", list, 0, now)
		return err
	}
	name, err := f.Store.NextDue(ctx, now)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.page(ctx, name, now)
	// A stored copy means the live read failed, like an error.
	if errors.Is(err, errLookupBusy) {
		return nil
	}
	if tried := f.Store.Tried(ctx, name, now); tried != nil {
		return tried
	}
	return err
}
