package config

import "testing"

func TestXTimeline(t *testing.T) {
	t.Setenv("BEACON_TWITTERAPI_KEY", "legacy")
	t.Setenv("BEACON_BLIPBIRD_KEY", "  ")
	if base, key := Load().XTimeline(); base != "https://api.twitterapi.io" || key != "legacy" {
		t.Fatal("unexpected legacy credential routing")
	}
	t.Setenv("BEACON_BLIPBIRD_KEY", "new")
	if base, key := Load().XTimeline(); base != "https://api.blipbird.com" || key != "new" {
		t.Fatal("unexpected Blipbird credential routing")
	}
}
