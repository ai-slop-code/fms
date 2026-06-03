package sync

import (
	"sort"
	"testing"
	"time"
)

func TestClockMonotonicUnderSameWallClock(t *testing.T) {
	fixed := time.UnixMilli(1_000)
	c := NewClock("node-a")
	c.now = func() time.Time { return fixed }

	var prev HLC
	for i := 0; i < 100; i++ {
		h := c.Now()
		if i > 0 && h.Compare(prev) <= 0 {
			t.Fatalf("hlc not strictly increasing at %d: %s !> %s", i, h, prev)
		}
		prev = h
	}
}

func TestClockRetainsWallWhenClockGoesBackwards(t *testing.T) {
	now := time.UnixMilli(5_000)
	c := NewClock("node-a")
	c.now = func() time.Time { return now }

	first := c.Now()
	now = time.UnixMilli(1_000) // clock jumps backwards
	second := c.Now()

	if second.Compare(first) <= 0 {
		t.Fatalf("hlc must stay monotonic across backwards clock: %s !> %s", second, first)
	}
	if second.WallMillis != first.WallMillis {
		t.Fatalf("wall millis should be retained: got %d want %d", second.WallMillis, first.WallMillis)
	}
}

func TestParseHLCRoundTrip(t *testing.T) {
	in := HLC{WallMillis: 1717000000000, Counter: 7, NodeID: "device-xyz"}
	out, err := ParseHLC(in.String())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if out != in {
		t.Fatalf("round trip: got %+v want %+v", out, in)
	}
}

func TestParseHLCRejectsMalformed(t *testing.T) {
	for _, s := range []string{"", "abc", "1-2", "x-2-node", "1-y-node", "1-2-"} {
		if _, err := ParseHLC(s); err == nil {
			t.Fatalf("expected error parsing %q", s)
		}
	}
}

func TestCompareIsTotalOrder(t *testing.T) {
	hlcs := []HLC{
		{WallMillis: 2, Counter: 0, NodeID: "a"},
		{WallMillis: 1, Counter: 5, NodeID: "z"},
		{WallMillis: 1, Counter: 5, NodeID: "a"},
		{WallMillis: 1, Counter: 0, NodeID: "b"},
	}
	sort.Slice(hlcs, func(i, j int) bool { return hlcs[i].Compare(hlcs[j]) < 0 })

	for i := 1; i < len(hlcs); i++ {
		if hlcs[i-1].Compare(hlcs[i]) >= 0 {
			t.Fatalf("not sorted at %d: %s !< %s", i, hlcs[i-1], hlcs[i])
		}
	}
}
