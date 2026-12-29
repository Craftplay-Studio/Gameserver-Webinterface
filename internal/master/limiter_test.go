package master

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestLimiterCountsAtOnce(t *testing.T) {
	var l limiter
	var ok atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if l.try("a", 5) {
				ok.Add(1)
			}
		})
	}
	wg.Wait()
	if ok.Load() != 5 {
		t.Error(ok.Load())
	}
	l.reset("a")
	if !l.try("a", 1) || l.try("a", 1) {
		t.Error("reset or limit")
	}
	l.undo("a")
	if !l.try("a", 1) {
		t.Error("undo")
	}
	if source("2001:db8::1") != source("2001:db8::ffff:1") || source("1.2.3.4") == source("1.2.3.5") {
		t.Error("source")
	}
}
