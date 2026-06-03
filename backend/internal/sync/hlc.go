package sync

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HLC is a hybrid logical clock timestamp: wall-clock millis, a logical counter
// disambiguating events within the same millisecond, and a stable node id for
// deterministic tie-breaking before a server seq exists (Architecture §7.2).
type HLC struct {
	WallMillis int64
	Counter    int64
	NodeID     string
}

// String renders the canonical "wallMillis-counter-nodeID" form.
func (h HLC) String() string {
	return fmt.Sprintf("%d-%d-%s", h.WallMillis, h.Counter, h.NodeID)
}

// ParseHLC parses the canonical "wallMillis-counter-nodeID" form. The node id
// may itself contain '-'; only the first two fields are split off.
func ParseHLC(s string) (HLC, error) {
	parts := strings.SplitN(s, "-", 3)
	if len(parts) != 3 {
		return HLC{}, fmt.Errorf("invalid hlc %q", s)
	}
	wall, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return HLC{}, fmt.Errorf("invalid hlc wall in %q: %w", s, err)
	}
	counter, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return HLC{}, fmt.Errorf("invalid hlc counter in %q: %w", s, err)
	}
	if parts[2] == "" {
		return HLC{}, fmt.Errorf("invalid hlc node in %q", s)
	}
	return HLC{WallMillis: wall, Counter: counter, NodeID: parts[2]}, nil
}

// Compare orders two HLCs: by wall clock, then counter, then node id. It returns
// -1, 0 or +1, yielding a total order for batch ordering and tie-breaking.
func (h HLC) Compare(o HLC) int {
	switch {
	case h.WallMillis != o.WallMillis:
		if h.WallMillis < o.WallMillis {
			return -1
		}
		return 1
	case h.Counter != o.Counter:
		if h.Counter < o.Counter {
			return -1
		}
		return 1
	case h.NodeID != o.NodeID:
		if h.NodeID < o.NodeID {
			return -1
		}
		return 1
	default:
		return 0
	}
}

// Clock generates monotonic HLC timestamps for a single node. It is safe for
// concurrent use.
type Clock struct {
	nodeID string
	now    func() time.Time

	mu       sync.Mutex
	lastWall int64
	counter  int64
}

// NewClock returns a Clock stamping HLCs with nodeID, reading wall time from
// time.Now.
func NewClock(nodeID string) *Clock {
	return &Clock{nodeID: nodeID, now: time.Now}
}

// Now returns the next HLC, monotonic even when the wall clock does not advance
// (the counter increments) or moves backwards (the last observed wall time is
// retained).
func (c *Clock) Now() HLC {
	c.mu.Lock()
	defer c.mu.Unlock()
	wall := c.now().UnixMilli()
	if wall > c.lastWall {
		c.lastWall = wall
		c.counter = 0
	} else {
		c.counter++
	}
	return HLC{WallMillis: c.lastWall, Counter: c.counter, NodeID: c.nodeID}
}
