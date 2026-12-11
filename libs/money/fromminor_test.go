package money

import "testing"

func TestFromMinor(t *testing.T) {
	gram, err := FromMinor("GRAM", "1250000000000")
	if err != nil || gram.Decimal() != "1250.000000000" || gram.MinorUnits() != "1250000000000" {
		t.Fatalf("gram=%v err=%v", gram.Decimal(), err)
	}
	stars, err := FromMinor("STARS", "140000")
	if err != nil || stars.Decimal() != "140000" {
		t.Fatalf("stars=%v err=%v", stars.Decimal(), err)
	}
	zero, err := FromMinor("USD", "0")
	if err != nil || zero.Decimal() != "0.000000" {
		t.Fatalf("zero=%v err=%v", zero.Decimal(), err)
	}
	for _, bad := range []string{"", "00", "01", "-1", "1.5", " 1"} {
		if _, err := FromMinor("GRAM", bad); err == nil {
			t.Errorf("minor %q accepted", bad)
		}
	}
	if _, err := FromMinor("XXX", "1"); err == nil {
		t.Fatal("unknown currency accepted")
	}
}
