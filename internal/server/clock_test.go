package server_test

import (
	"sync"
	"time"
)

// testClock is a Host's time, which moves only when a test moves it.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

// Now is the clock's time, a server.Options.Now.
func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// add moves the clock on by d.
func (c *testClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}
