package main

import "testing"

func TestComputeSourceDisabledAndPartialConfiguration(t *testing.T) {
	source, err := (computeConfig{}).source()
	if source != nil || err != nil {
		t.Fatalf("compute enabled by default: %v %v", source, err)
	}
	for _, config := range []computeConfig{{origin: "https://localhost"}, {tokenFile: "/fixture"}, {caFile: "/fixture"}} {
		if _, err := config.source(); err == nil {
			t.Fatal("accepted partial compute configuration")
		}
	}
}
