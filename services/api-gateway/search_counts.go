package gateway

import (
	"database/sql/driver"
	"fmt"
	"strings"
	"sync"
)

// Exact totals are the slowest part of a filtered search. Projected items and
// listings only change in the projector transaction that also moves the
// checkpoint, so a total read at one checkpoint stays exact until it moves.
type countCache struct {
	mu         sync.Mutex
	checkpoint string
	totals     map[string]int
}

const countCacheLimit = 500

func (c *countCache) get(checkpoint, key string) (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.checkpoint != checkpoint {
		return 0, false
	}
	total, ok := c.totals[key]
	return total, ok
}

func (c *countCache) put(checkpoint, key string, total int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.checkpoint != checkpoint || c.totals == nil || len(c.totals) >= countCacheLimit {
		c.checkpoint, c.totals = checkpoint, map[string]int{}
	}
	c.totals[key] = total
}

// countKey identifies a count by its SQL and parameter values.
func countKey(query string, params []any) (string, error) {
	var key strings.Builder
	key.WriteString(query)
	for _, param := range params {
		if valuer, ok := param.(driver.Valuer); ok {
			value, err := valuer.Value()
			if err != nil {
				return "", err
			}
			param = value
		}
		fmt.Fprintf(&key, "\x00%T:%q", param, fmt.Sprint(param))
	}
	return key.String(), nil
}

// countFrom joins only what the where clause reads. The attribute and
// collection references are NOT NULL foreign keys, so leaving an unused join
// out cannot change a count.
func countFrom(where string) string {
	from := "FROM items i"
	for _, join := range []struct{ alias, column string }{{"ma", "model_id"}, {"pa", "pattern_id"}, {"ba", "backdrop_id"}} {
		if strings.Contains(where, join.alias+".") {
			from += " JOIN attributes " + join.alias + " ON " + join.alias + ".attr_id=i." + join.column
		}
	}
	return from
}

// Below this many matches, walking the price index could read most of it
// before filling a page.
var priceWalkMinTotal = 100_000

// listingOnly reports whether a filter never narrows by item facts
// (collection, traits, number), which can cluster anywhere in price order.
func listingOnly(node *BoolNode) bool {
	if node == nil {
		return true
	}
	switch node.Op {
	case "and":
		for _, child := range node.Nodes {
			if !listingOnly(child) {
				return false
			}
		}
		return true
	case "leaf":
		switch node.Leaf.Field {
		case "listed":
			return (node.Leaf.Values[0] == "true") == (node.Leaf.Op != "ne")
		case "listing.currency", "market":
			return node.Leaf.Op == "eq" || node.Leaf.Op == "in"
		}
	}
	return false
}
