// Package coverage calculates known/issued coverage (§6.9). Hidden-owner and
// burned items count as known; duplicates and out-of-supply numbers do not.
// An unavailable issued denominator stays null end to end: per-collection
// counts are null, and totals are null unless every collection is complete.
package coverage

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

type Collection struct {
	ID                  string
	Issued              *uint32
	KnownNums           []uint32
	LastFullReconcileAt *time.Time
}

type Counts struct {
	Issued        *uint64  `json:"issued"`
	Known         *uint64  `json:"known"`
	CoverageRatio *float64 `json:"coverage_ratio"`
	GapCount      *uint64  `json:"gap_count"`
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
	var totalIssued, totalKnown uint64
	complete := len(collections) > 0
	for _, collection := range collections {
		if collection.ID == "" || seen[collection.ID] {
			return Report{}, fmt.Errorf("missing or duplicate collection id %q", collection.ID)
		}
		seen[collection.ID] = true
		if collection.LastFullReconcileAt != nil && collection.LastFullReconcileAt.After(asOf) {
			return Report{}, errors.New("reconciliation is later than coverage watermark")
		}
		counts := count(collection.Issued, collection.KnownNums)
		report.Collections = append(report.Collections, CollectionReport{ID: collection.ID, Counts: counts, LastFullReconcileAt: collection.LastFullReconcileAt})
		if collection.Issued == nil {
			complete = false
			continue
		}
		totalIssued += uint64(*collection.Issued)
		totalKnown += *counts.Known
	}
	sort.Slice(report.Collections, func(i, j int) bool { return report.Collections[i].ID < report.Collections[j].ID })
	report.Totals.Collections = len(collections)
	if complete {
		gap := totalIssued - totalKnown
		report.Totals.Counts = Counts{Issued: &totalIssued, Known: &totalKnown, GapCount: &gap}
		if totalIssued > 0 {
			ratio := float64(totalKnown) / float64(totalIssued)
			report.Totals.Counts.CoverageRatio = &ratio
		}
	}
	return report, nil
}

func count(issued *uint32, knownNums []uint32) Counts {
	if issued == nil {
		return Counts{}
	}
	seen := make(map[uint32]struct{}, len(knownNums))
	for _, num := range knownNums {
		if num >= 1 && num <= *issued {
			seen[num] = struct{}{}
		}
	}
	known := uint64(len(seen))
	issued64 := uint64(*issued)
	gap := issued64 - known
	c := Counts{Issued: &issued64, Known: &known, GapCount: &gap}
	if issued64 > 0 {
		ratio := float64(known) / float64(issued64)
		c.CoverageRatio = &ratio
	}
	return c
}
