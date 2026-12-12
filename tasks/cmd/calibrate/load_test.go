package main

import (
	"slices"
	"testing"
)

func TestTrialLoadRecordsPeakOverlap(t *testing.T) {
	load := &trialLoad{live: map[*int]struct{}{}}
	first := load.begin()
	second := load.begin()
	load.end(second)
	third := load.begin()
	fourth := load.begin()
	load.end(first)
	late := load.begin()
	got := []int{load.peak(first), load.peak(second), load.peak(third), load.peak(fourth), load.peak(late)}
	if want := []int{3, 2, 3, 3, 3}; !slices.Equal(got, want) {
		t.Fatalf("peaks = %v, want %v", got, want)
	}
}
