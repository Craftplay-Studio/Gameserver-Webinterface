package master

import (
	"testing"
	"time"
)

func TestAnnouncements(t *testing.T) {
	var x warnedRestarts
	at := time.Date(2026, 1, 2, 4, 0, 0, 0, time.Local)
	var got []int
	for now := at.Add(-20 * time.Minute); now.Before(at.Add(time.Minute)); now = now.Add(20 * time.Second) {
		if m := x.due("a", at, now); m > 0 {
			got = append(got, m)
		}
	}
	if len(got) != 3 || got[0] != 15 || got[1] != 5 || got[2] != 1 {
		t.Fatal(got)
	}
	// The one that started it was told by the button already.
	x.set("b", at, 5)
	if m := x.due("b", at, at.Add(-5*time.Minute+time.Second)); m != 0 {
		t.Fatal(m)
	}
	if m := x.due("b", at, at.Add(-50*time.Second)); m != 1 {
		t.Fatal(m)
	}
}

func TestNextRunAcrossMidnight(t *testing.T) {
	now := time.Date(2026, 1, 4, 23, 50, 0, 0, time.Local) // a Sunday
	s := scheduleView{Minute: 5, Days: 1}
	if at, ok := s.next(now); !ok || at.Sub(now) != 15*time.Minute {
		t.Fatal(at, ok)
	}
	s.Days = 1 << 6
	if at, ok := s.next(now); ok {
		t.Fatal(at)
	}
	s = scheduleView{Minute: 23*60 + 55, Days: 1 << 6, LastDay: "2026-01-04"}
	if _, ok := s.next(now); ok {
		t.Fatal("ran today already")
	}
}
