package main

import "testing"

func TestWorkerEnabledDefaultOff(t *testing.T) {
	if WorkerEnabled("") || WorkerEnabled("0") || WorkerEnabled("true") {
		t.Fatal("只有显式 1 才开启（防双跑）")
	}
	if !WorkerEnabled("1") {
		t.Fatal("=1 应开启")
	}
}
