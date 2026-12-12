package main

import "testing"

func TestDecideGates(t *testing.T) {
	if _, code := Decide("saas"); code != 0 {
		t.Fatalf("saas 应 0, got %d", code)
	}
	t.Setenv("BEACON_CONNECTOR_ENABLED", "")
	if _, code := Decide("appliance"); code != 0 {
		t.Fatalf("未开启应 0（不假装在线）, got %d", code)
	}
	t.Setenv("BEACON_CONNECTOR_ENABLED", "1")
	t.Setenv("DATABASE_URL", "")
	if _, code := Decide("appliance"); code != 2 {
		t.Fatalf("缺库应 2, got %d", code)
	}
}
