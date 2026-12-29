package slave

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// WatchLoad measures the processor of the whole machine.
func (a *Agent) WatchLoad() {
	total, idle := cpuTicks()
	for range time.Tick(3 * time.Second) {
		t, i := cpuTicks()
		if t > total && i >= idle {
			a.cpuLoad.Store(int32((100*(t-total-min(i-idle, t-total)) + (t-total)/2) / (t - total)))
		}
		total, idle = t, i
	}
}

// cpuTicks reads the first line of /proc/stat.
func cpuTicks() (total, idle uint64) {
	b, _ := os.ReadFile("/proc/stat")
	line, _, _ := strings.Cut(string(b), "\n")
	return parseTicks(line)
}

func parseTicks(line string) (total, idle uint64) {
	f := strings.Fields(line)
	if len(f) < 6 || f[0] != "cpu" {
		return 0, 0
	}
	for i, s := range f[1:min(len(f), 9)] { // guest time is part of user time
		n, _ := strconv.ParseUint(s, 10, 64)
		total += n
		if i == 3 || i == 4 { // idle and waiting for the disk
			idle += n
		}
	}
	return total, idle
}

// memory returns the installed and the used memory in MB. What Linux only keeps
// in case it is read again counts as free.
func memory() (total, used int) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	v := map[string]int{}
	for sc := bufio.NewScanner(f); sc.Scan(); {
		if fs := strings.Fields(sc.Text()); len(fs) > 1 {
			kb, _ := strconv.Atoi(fs[1])
			v[fs[0]] = kb / 1024
		}
	}
	total = v["MemTotal:"]
	return total, max(0, total-v["MemAvailable:"])
}

func (a *Agent) load(i *proto.Info) {
	i.CPUs, i.CPU = runtime.NumCPU(), int(a.cpuLoad.Load())
	i.MemTotalMB, i.MemUsedMB = memory()
	var st syscall.Statfs_t
	if syscall.Statfs(a.serverRoot(), &st) == nil {
		gb := func(blocks uint64) int { return int(blocks * uint64(st.Bsize) >> 30) }
		i.DiskFreeGB, i.DiskUsedGB = gb(st.Bavail), gb(st.Blocks-st.Bfree)
	}
}

// serverCPU is the counter of a server at the last look.
type serverCPU struct {
	at      time.Time
	used    time.Duration
	percent *int
}

// cpuPercent compares with the last look. The first one knows nothing yet.
func (a *Agent) cpuPercent(id int64, used time.Duration, now time.Time) *int {
	a.mu.Lock()
	defer a.mu.Unlock()
	last := a.cpus[id]
	since := now.Sub(last.at)
	if since < 2*time.Second && used >= last.used {
		return last.percent // several people look at the same time
	}
	next := serverCPU{at: now, used: used}
	if since < 90*time.Second && used >= last.used { // smaller after a restart
		p := int((100*(used-last.used) + since/2) / since)
		next.percent = &p
	}
	a.cpus[id] = next
	return next.percent
}
