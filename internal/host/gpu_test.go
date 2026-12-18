package host

import (
	"context"
	"testing"
)

func TestNvidiaSMIIsParsed(t *testing.T) {
	out := "GPU-b059, NVIDIA GeForce RTX 5070 Ti, 2161, 16303, 2, 40, 38.67\n" +
		"GPU-old, Quadro K600, 120, 1024, [N/A], 51, [N/A]\n" +
		"broken line\n"
	list := parseNvidia(out)
	if len(list) != 2 {
		t.Fatalf("%+v", list)
	}
	g := list[0]
	if g.Name != "NVIDIA GeForce RTX 5070 Ti" || g.MemoryUsed != 2161<<20 || g.MemoryTotal != 16303<<20 || *g.Load != 2 || *g.Temperature != 40 || *g.Power != 38.67 {
		t.Fatalf("%+v", g)
	}
	if list[1].Load != nil || list[1].Power != nil || *list[1].Temperature != 51 {
		t.Fatalf("N/A: %+v", list[1])
	}
}

// On a machine with a card and nvidia-smi this reads it; elsewhere it must simply find none.
func TestReadGPUsHere(t *testing.T) {
	var r gpuReader
	for _, g := range r.read(context.Background()) {
		if g.MemoryTotal == 0 || g.MemoryUsed > g.MemoryTotal || g.Name == "" {
			t.Fatalf("%+v", g)
		}
		t.Logf("%s: %d / %d MiB", g.Name, g.MemoryUsed>>20, g.MemoryTotal>>20)
	}
}
