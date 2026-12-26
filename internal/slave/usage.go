package slave

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

const (
	usageStep = time.Minute
	usageKept = 7 * 24 * time.Hour
	usagePts  = 240 // samples in one answer
)

// usage is the history of one server.
type usage struct {
	samples []proto.Sample
	cpu     time.Duration // counter at the last look
	at      time.Time     // zero while the server does not run
}

func (a *Agent) usageFile(id int64) string {
	return filepath.Join(a.cfg.State, "usage", strconv.FormatInt(id, 10)+".json")
}

// WatchUsage writes down once a minute what the running servers need.
func (a *Agent) WatchUsage() {
	tick := time.NewTicker(usageStep)
	for n := 0; ; n++ {
		a.sampleUsage(time.Now(), n%10 == 9)
		<-tick.C
	}
}

// history returns the usage of a server. The caller holds a.mu.
func (a *Agent) history(id int64) *usage {
	u := a.usage[id]
	if u == nil {
		u = &usage{}
		b, _ := os.ReadFile(a.usageFile(id))
		_ = json.Unmarshal(b, &u.samples)
		a.usage[id] = u
	}
	return u
}

func (a *Agent) sampleUsage(now time.Time, save bool) {
	entries, _ := os.ReadDir(filepath.Join(a.cfg.State, "installed"))
	for _, e := range entries {
		id, err := strconv.ParseInt(e.Name(), 10, 64)
		if err != nil {
			continue
		}
		running := a.runner.State(id) == proto.StateRunning
		var cpu time.Duration
		var mem int
		if running {
			cpu, mem = a.runner.Usage(id)
		}
		a.mu.Lock()
		u := a.history(id)
		if running {
			u.add(now, cpu, mem)
		} else {
			u.at = time.Time{}
		}
		var b []byte
		if save && running {
			b, _ = json.Marshal(u.samples)
		}
		a.mu.Unlock()
		if b != nil {
			_ = os.WriteFile(a.usageFile(id), b, 0o600)
		}
	}
}

func (u *usage) add(now time.Time, cpu time.Duration, mem int) {
	before, since := u.cpu, now.Sub(u.at)
	known := !u.at.IsZero() && since > 0
	u.cpu, u.at = cpu, now
	if !known {
		return // the CPU needs two looks
	}
	if cpu < before {
		before = 0 // restarted in between
	}
	u.samples = append(u.samples, proto.Sample{Time: now.Unix(), CPU: int((100*(cpu-before) + since/2) / since), Mem: mem})
	old := now.Add(-usageKept).Unix()
	if u.samples[0].Time < old {
		u.samples = slices.DeleteFunc(u.samples, func(s proto.Sample) bool { return s.Time < old })
	}
}

// summary averages the samples since a time, so that a week is not too much
// for one chart. The highest values are those of single minutes.
func summary(samples []proto.Sample, from, to time.Time) proto.Usage {
	step := max(int64(usageStep/time.Second), int64(to.Sub(from)/time.Second)/usagePts)
	out := proto.Usage{Cores: runtime.NumCPU(), Samples: []proto.Sample{}, Step: int(step)}
	var sum proto.Sample
	n, slot := 0, int64(-1)
	flush := func() {
		if n > 0 {
			t := slot*step + step/2
			if step == int64(usageStep/time.Second) {
				t = sum.Time
			}
			out.Samples = append(out.Samples, proto.Sample{Time: t, CPU: (sum.CPU + n/2) / n, Mem: (sum.Mem + n/2) / n})
		}
		sum, n = proto.Sample{}, 0
	}
	for _, s := range samples {
		if s.Time < from.Unix() {
			continue
		}
		if x := s.Time / step; x != slot {
			flush()
			slot = x
		}
		sum.Time = s.Time
		sum.CPU += s.CPU
		sum.Mem += s.Mem
		n++
		out.MaxCPU, out.MaxMem = max(out.MaxCPU, s.CPU), max(out.MaxMem, s.Mem)
	}
	flush()
	return out
}

func (a *Agent) getUsage(w http.ResponseWriter, r *http.Request, id int64) {
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	hours = min(max(hours, 1), int(usageKept/time.Hour))
	a.mu.Lock()
	samples := slices.Clone(a.history(id).samples)
	a.mu.Unlock()
	now := time.Now()
	reply(w, summary(samples, now.Add(-time.Duration(hours)*time.Hour), now))
}
