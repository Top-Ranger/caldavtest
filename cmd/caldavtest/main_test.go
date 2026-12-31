package main

import (
	"slices"
	"testing"
)

func TestSplitTestIDs(t *testing.T) {
	probes := []struct {
		value string
		want  []string
	}{
		{value: ""},
		{value: "a,b", want: []string{"a", "b"}},
		{value: " a, b ,c ", want: []string{"a", "b", "c"}},
	}
	for _, probe := range probes {
		if got := splitTestIDs(probe.value); !slices.Equal(got, probe.want) {
			t.Errorf("splitTestIDs(%q) = %v, want %v", probe.value, got, probe.want)
		}
	}
}
