package host

import (
	"strings"
	"sync"
	"time"
)

// Several tabs ask the same question of ansible at once (the Summary,
// Packages and Services tabs each look at the fact cache with the same two
// ansible-inventory calls). Calls with the same key that overlap in time share
// one run; a call after it finished runs again, as the answer may have
// changed (a live gather fills the cache).
type flightCall struct {
	wg  sync.WaitGroup
	at  time.Time
	out []byte
	err error
}

var (
	flightMu    sync.Mutex
	flightCalls = map[string]*flightCall{}
)

func flightDo(key string, keep time.Duration, do func() ([]byte, error)) ([]byte, error) {
	flightMu.Lock()
	if c, ok := flightCalls[key]; ok {
		if !c.at.IsZero() && time.Since(c.at) > keep {
			delete(flightCalls, key) // kept long enough
		} else {
			flightMu.Unlock()
			c.wg.Wait()
			return c.out, c.err
		}
	}
	c := &flightCall{}
	c.wg.Add(1)
	flightCalls[key] = c
	flightMu.Unlock()

	c.out, c.err = do()

	flightMu.Lock()
	if keep > 0 {
		c.at = time.Now()
	} else {
		delete(flightCalls, key)
	}
	flightMu.Unlock()
	c.wg.Done()
	return c.out, c.err
}

func flightKey(parts ...[]string) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(strings.Join(p, "\x00"))
		b.WriteString("\x01")
	}
	return b.String()
}
