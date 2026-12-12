package main

import "testing"

func TestPublisherGate(t *testing.T) {
	if on, _ := PublisherGate("", "http://127.0.0.1:9222"); on {
		t.Fatal("默认应关")
	}
	if on, reason := PublisherGate("1", ""); on || reason == "" {
		t.Fatal("开启无 CDP 应拒绝并说明")
	}
	if on, _ := PublisherGate("1", "http://127.0.0.1:9222"); !on {
		t.Fatal("开启+CDP 应开")
	}
}
