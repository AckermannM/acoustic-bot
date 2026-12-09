package server

import (
	"sync"
	"time"
)

// cooldown holds when each User last started something, such as a Sound,
// so that they wait between two. It lives in memory: a restart forgets
// it, which is fine for slowing spam.
type cooldown struct {
	mu   sync.Mutex
	last map[int64]time.Time
}

func newCooldown() *cooldown {
	return &cooldown{last: map[int64]time.Time{}}
}

// start records that user starts at now, if their last start is at least
// d ago, and returns a func that takes the start back should it fail.
// Otherwise it records nothing and returns how long is left to wait.
// The wait counts from the last start, so a changed d applies at once.
func (c *cooldown) start(user int64, now time.Time, d time.Duration) (time.Duration, func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	prev, had := c.last[user]
	if had {
		if wait := prev.Add(d).Sub(now); wait > 0 {
			return wait, nil
		}
	}
	c.last[user] = now
	return 0, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if !c.last[user].Equal(now) {
			return // a later start is the one to keep
		}
		if had {
			c.last[user] = prev
		} else {
			delete(c.last, user)
		}
	}
}
