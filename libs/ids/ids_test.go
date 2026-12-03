package ids

import "testing"

func TestGiftSlugPreservesObservedCase(t *testing.T) {
	slug, err := ParseGiftSlug("ExampleGift-1234")
	if err != nil || slug.Prefix != "ExampleGift" || slug.Num != 1234 {
		t.Fatalf("%+v, %v", slug, err)
	}
	value, err := GiftSlugFor(slug.Prefix, 77)
	if err != nil || value != "ExampleGift-77" {
		t.Fatalf("%q, %v", value, err)
	}
	for _, value := range []string{"Example Gift-1", "ExampleGift-0", "ExampleGift-01", "ExampleGift--1", "ExampleGift-2147483648", "ExampleGift-1/extra"} {
		if _, err := ParseGiftSlug(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
}

func TestNameIdentity(t *testing.T) {
	if value, err := Username("@ExAmPlE_1"); err != nil || value != "example_1" {
		t.Fatalf("%q, %v", value, err)
	}
	if value, err := Number("+88812345678"); err != nil || value != "88812345678" {
		t.Fatalf("%q, %v", value, err)
	}
	for _, value := range []string{"++88812345678", "888 1234 5678", "99812345678", "888"} {
		if _, err := Number(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
}
