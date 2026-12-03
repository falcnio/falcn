// Package coverage calculates known/issued coverage (§6.9). Hidden-owner and
// burned items count as known; duplicates and out-of-supply numbers do not.
package coverage

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

type Collection struct {
	ID                  string
	Issued              uint32
	KnownNums           []uint32
	LastFullReconcileAt *time.Time
}

type Counts struct {
	Issued        uint64   `json:"issued"`
	Known         uint64   `json:"known"`
	CoverageRatio *float64 `json:"coverage_ratio"`
	GapCount      uint64   `json:"gap_count"`
}

type CollectionReport struct {
	ID string `json:"id"`
	Counts
	LastFullReconcileAt *time.Time `json:"last_full_reconcile_at"`
}

type Totals struct {
	Collections int `json:"collections"`
	Counts
}

type Report struct {
	AsOf        string             `json:"as_of"`
	Totals      Totals             `json:"totals"`
	Collections []CollectionReport `json:"collections"`
}

func Calculate(asOf time.Time, collections []Collection) (Report, error) {
	if asOf.IsZero() {
		return Report{}, errors.New("coverage requires an observation watermark")
	}
	report := Report{AsOf: asOf.UTC().Format("2006-01-02T15:04:05.000Z"), Collections: make([]CollectionReport, 0, len(collections))}
	seen := make(map[string]bool, len(collections))
	for _, collection := range collections {
		if collection.ID == "" || seen[collection.ID] {
			return Report{}, fmt.Errorf("missing or duplicate collection id %q", collection.ID)
		}
		seen[collection.ID] = true
		if collection.LastFullReconcileAt != nil && collection.LastFullReconcileAt.After(asOf) {
			return Report{}, errors.New("reconciliation is later than coverage watermark")
		}
		known := make(map[uint32]struct{}, len(collection.KnownNums))
		for _, num := range collection.KnownNums {
			if num >= 1 && num <= collection.Issued {
				known[num] = struct{}{}
			}
		}
		counts := count(uint64(collection.Issued), uint64(len(known)))
		report.Collections = append(report.Collections, CollectionReport{ID: collection.ID, Counts: counts, LastFullReconcileAt: collection.LastFullReconcileAt})
		report.Totals.Issued += counts.Issued
		report.Totals.Known += counts.Known
	}
	sort.Slice(report.Collections, func(i, j int) bool { return report.Collections[i].ID < report.Collections[j].ID })
	report.Totals.Collections = len(collections)
	report.Totals.Counts = count(report.Totals.Issued, report.Totals.Known)
	return report, nil
}

func count(issued, known uint64) Counts {
	c := Counts{Issued: issued, Known: known, GapCount: issued - known}
	if issued > 0 {
		ratio := float64(known) / float64(issued)
		c.CoverageRatio = &ratio
	}
	return c
}
