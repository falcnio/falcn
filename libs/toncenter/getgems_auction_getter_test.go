package toncenter

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const (
	getgemsAuctionV3R3Hash = "bb6f62ade0feb2d79fab3b8aebf0930af98553df60093b2027f0a8bf169bfcec"
	getgemsAuctionV4R1Hash = "ce5a78534eaaa6ceed8dafd486d076eb60a9b0d6dbfb53676f662649c0689956"
)

func addrSlot() string { return `{"PRIVATE_SECRET":"address slot"}` }
func numSlot(v int64) string {
	return fmt.Sprintf(`["num","%d"]`, v)
}

// getgemsAuctionWire builds a synthetic getter stack in the pinned
// reply order. kind: "active", "cancelled", "ended", "inactive".
func getgemsAuctionWire(v4 bool, kind string) []byte {
	activated, end, canceled := int64(-1), int64(0), int64(0)
	lastBid := "0x59682f00" // 1500000000
	switch kind {
	case "cancelled":
		end = -1
		canceled = -1
		lastBid = "0x0"
	case "ended":
		end = -1
	case "inactive":
		activated = 0
	}
	slots := []string{
		numSlot(activated), numSlot(end), numSlot(1700003600),
		addrSlot(), addrSlot(), addrSlot(),
		`["num","` + lastBid + `"]`,
		addrSlot(),
		numSlot(5), addrSlot(), numSlot(25000), numSlot(100000),
		addrSlot(), numSlot(5000), numSlot(100000),
		numSlot(5000000000), numSlot(100000000), numSlot(1700000000),
		numSlot(1700000100), numSlot(canceled), numSlot(30), numSlot(77),
	}
	if v4 {
		slots = append(slots, addrSlot(), addrSlot(), numSlot(0), numSlot(0))
	}
	return []byte(`{"ok":true,"result":{"exit_code":0,"stack":[` + strings.Join(slots, ",") + `],"raw_state":"PRIVATE_SECRET"}}`)
}

func TestDecodeGetgemsAuctionGetterV3R3(t *testing.T) {
	active, err := DecodeGetgemsAuctionGetter(getgemsAuctionWire(false, "active"), getgemsAuctionV3R3Hash)
	if err != nil || active.Facts.Outcome != "active" || active.State.LastBid == nil || *active.State.LastBid != "1500000000" ||
		active.State.IsBrokenState != nil || active.State.PublicKeyNative != nil {
		t.Fatalf("v3r3 active: %+v err=%v", active, err)
	}
	data, _ := json.Marshal(active)
	for _, forbidden := range []string{"PRIVATE_SECRET", "raw_state", "\"stack\""} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("forbidden %q in projection: %s", forbidden, data)
		}
	}
	cancelled, err := DecodeGetgemsAuctionGetter(getgemsAuctionWire(false, "cancelled"), getgemsAuctionV3R3Hash)
	if err != nil || cancelled.Facts.Outcome != "cancelled" {
		t.Fatalf("v3r3 cancelled: %+v err=%v", cancelled, err)
	}
	ended, err := DecodeGetgemsAuctionGetter(getgemsAuctionWire(false, "ended"), getgemsAuctionV3R3Hash)
	if err != nil || ended.Facts.Outcome != "ended_with_bid" {
		t.Fatalf("v3r3 ended: %+v err=%v", ended, err)
	}
	inactive, err := DecodeGetgemsAuctionGetter(getgemsAuctionWire(false, "inactive"), getgemsAuctionV3R3Hash)
	if err != nil || inactive.Facts.Outcome != "not_activated" {
		t.Fatalf("v3r3 inactive: %+v err=%v", inactive, err)
	}
	// Wrong stack length and wrong-family hash fail closed.
	if _, err := DecodeGetgemsAuctionGetter(getgemsAuctionWire(true, "active"), getgemsAuctionV3R3Hash); err == nil {
		t.Fatal("26-slot stack accepted for V3R3")
	}
	if _, err := DecodeGetgemsAuctionGetter(getgemsAuctionWire(false, "active"), telemintCatalogHash); err == nil {
		t.Fatal("telemint hash accepted for Getgems auction")
	}
	// JSON round trip preserves the projection; tampered facts fail.
	raw, _ := json.Marshal(active)
	var restored GetgemsAuctionGetterSample
	if err := json.Unmarshal(raw, &restored); err != nil || restored.Facts.Outcome != "active" {
		t.Fatalf("round trip: %v", err)
	}
	tampered := strings.Replace(string(raw), `"outcome":"active"`, `"outcome":"cancelled"`, 1)
	var bad GetgemsAuctionGetterSample
	if err := json.Unmarshal([]byte(tampered), &bad); err == nil {
		t.Fatal("tampered outcome accepted")
	}
}

func TestDecodeGetgemsAuctionGetterV4R1(t *testing.T) {
	active, err := DecodeGetgemsAuctionGetter(getgemsAuctionWire(true, "active"), getgemsAuctionV4R1Hash)
	if err != nil || active.Facts.Outcome != "active" || active.State.IsBrokenState == nil || *active.State.IsBrokenState ||
		active.State.PublicKeyNative == nil || *active.State.PublicKeyNative != "0" {
		t.Fatalf("v4r1 active: %+v err=%v", active, err)
	}
	if _, err := DecodeGetgemsAuctionGetter(getgemsAuctionWire(false, "active"), getgemsAuctionV4R1Hash); err == nil {
		t.Fatal("22-slot stack accepted for V4R1")
	}
	// A V4R1 sample carrying no broken/public-key facts is invalid
	// even though the generic state shape accepts the pair as absent.
	broken := active
	broken.State.IsBrokenState = nil
	broken.State.PublicKeyNative = nil
	broken.Facts = getgemsAuctionFacts(broken.State)
	if err := broken.Validate(); err == nil {
		t.Fatal("V4R1 sample without V4-only fields accepted")
	}
	// Failed getter: every numeric fact stays null.
	failedWire := []byte(`{"ok":true,"result":{"exit_code":219,"stack":[],"raw_state":"PRIVATE_SECRET"}}`)
	failed, err := DecodeGetgemsAuctionGetter(failedWire, getgemsAuctionV4R1Hash)
	if err != nil || failed.Facts.Outcome != "unavailable" || failed.State.Activated != nil {
		t.Fatalf("failed getter: %+v err=%v", failed, err)
	}
}
