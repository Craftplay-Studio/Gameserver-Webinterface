package slave

import (
	"testing"
	"time"
)

func TestCPUTicks(t *testing.T) {
	total, idle := parseTicks("cpu  100 5 50 800 40 0 5 0 30 0")
	if total != 1000 || idle != 840 {
		t.Fatal(total, idle)
	}
	if total, _ = parseTicks("rubbish"); total != 0 {
		t.Fatal(total)
	}
	if total, used := memory(); total == 0 || used <= 0 || used > total {
		t.Fatal(total, used)
	}
}

func TestServerCPU(t *testing.T) {
	a := &Agent{cpus: map[int64]serverCPU{}}
	now := time.Now()
	look := func(after, used time.Duration, want int) {
		t.Helper()
		p := a.cpuPercent(1, used, now.Add(after))
		if p == nil && want >= 0 || p != nil && *p != want {
			t.Fatal(after, p, want)
		}
	}
	look(0, 10*time.Second, -1)
	look(5*time.Second, 20*time.Second, 200) // two cores
	look(6*time.Second, 21*time.Second, 200) // too soon, the same again
	look(10*time.Second, 1*time.Second, -1)  // restarted
	look(20*time.Second, 2*time.Second, 10)
	look(20*time.Minute, 3*time.Second, -1) // nobody looked for long
}
