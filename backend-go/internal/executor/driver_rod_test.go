package executor

import (
	"context"
	"strings"
	"testing"
)

func TestRodDriverGateWithoutCDP(t *testing.T) {
	d := NewRodDriver("")
	if _, err := d.OpenAndRead(context.Background(), "https://example.com"); err == nil || !strings.Contains(err.Error(), "BEACON_CDP_URL") {
		t.Fatalf("无 CDP 应明确闸门报错, got %v", err)
	}
	if _, err := d.Screenshot(context.Background()); err == nil || !strings.Contains(err.Error(), "BEACON_CDP_URL") {
		t.Fatalf("无 CDP 截图应明确闸门报错（提 BEACON_CDP_URL）, got %v", err)
	}
}
