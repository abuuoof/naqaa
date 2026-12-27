package core

import (
	"path/filepath"
	"sort"
	"sync"
	"time"

	"naqaa/internal/resolver"
)

const logSize = 3000

// Hour holds the counters of one hour.
type Hour struct {
	Total   int `json:"t"`
	Blocked int `json:"b"`
}

type day struct {
	Hours   [24]Hour       `json:"h"`
	Blocked map[string]int `json:"d"` // blocked domain -> count
	Sources map[string]int `json:"s"` // list -> count
}

type stats struct {
	mu    sync.Mutex
	path  string
	days  map[string]*day // yyyy-mm-dd, local time
	log   []resolver.Event
	seq   uint64
	keep  bool
	dirty bool
}

func newStats(dir string, keep bool) *stats {
	s := &stats{path: filepath.Join(dir, "stats.json"), days: map[string]*day{}, keep: keep}
	if readJSON(s.path, &s.days) != nil || s.days == nil {
		s.days = map[string]*day{}
	}
	return s
}

func (s *stats) add(e resolver.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	e.Seq = s.seq
	k := e.Time.Format(time.DateOnly)
	d := s.days[k]
	if d == nil {
		d = &day{}
		s.days[k] = d
	}
	if d.Blocked == nil {
		d.Blocked, d.Sources = map[string]int{}, map[string]int{}
	}
	h := &d.Hours[e.Time.Hour()]
	h.Total++
	if e.Status == "blocked" {
		h.Blocked++
		d.Sources[e.Source]++
		if _, seen := d.Blocked[e.Host]; s.keep && (seen || len(d.Blocked) < 5000) {
			d.Blocked[e.Host]++
		}
	}
	s.dirty = true
	if s.keep {
		s.log = append(s.log, e)
		if len(s.log) > logSize+500 {
			s.log = append([]resolver.Event(nil), s.log[len(s.log)-logSize:]...)
		}
	}
}

func (s *stats) save() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty {
		return
	}
	old := time.Now().AddDate(0, 0, -30).Format(time.DateOnly)
	for k := range s.days {
		if k < old {
			delete(s.days, k)
		}
	}
	if writeJSON(s.path, s.days) == nil {
		s.dirty = false
	}
}

func (s *stats) setKeep(keep bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keep = keep
	if !keep {
		s.forget()
	}
}

func (s *stats) forget() {
	s.log = nil
	for _, d := range s.days {
		d.Blocked = map[string]int{}
	}
	s.dirty = true
}

func (s *stats) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forget()
}

// since returns the newest events after seq, at most n, oldest first.
func (s *stats) since(seq uint64, n int) ([]resolver.Event, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if seq > s.seq { // the service restarted
		seq = 0
	}
	i := sort.Search(len(s.log), func(i int) bool { return s.log[i].Seq > seq })
	out := s.log[i:]
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return append([]resolver.Event{}, out...), s.seq
}

func (s *stats) today() Hour {
	s.mu.Lock()
	defer s.mu.Unlock()
	var t Hour
	if d := s.days[time.Now().Format(time.DateOnly)]; d != nil {
		for _, h := range d.Hours {
			t.Total += h.Total
			t.Blocked += h.Blocked
		}
	}
	return t
}

type point struct {
	Label   string `json:"label"`
	Total   int    `json:"total"`
	Blocked int    `json:"blocked"`
}

type count struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type report struct {
	Points  []point `json:"points"`
	Total   int     `json:"total"`
	Blocked int     `json:"blocked"`
	Top     []count `json:"top"`
	Sources []count `json:"sources"`
}

// report covers the last 24 hours (days = 1) or the last n days.
func (s *stats) report(days int, now time.Time) report {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := report{Points: []point{}}
	top, src := map[string]int{}, map[string]int{}
	merge := func(d *day) {
		for k, v := range d.Blocked {
			top[k] += v
		}
		for k, v := range d.Sources {
			src[k] += v
		}
	}
	add := func(label string, h Hour) {
		r.Points = append(r.Points, point{label, h.Total, h.Blocked})
		r.Total += h.Total
		r.Blocked += h.Blocked
	}
	if days <= 1 {
		for i := 23; i >= 0; i-- {
			t := now.Add(-time.Duration(i) * time.Hour)
			var h Hour
			if d := s.days[t.Format(time.DateOnly)]; d != nil {
				h = d.Hours[t.Hour()]
			}
			add(t.Format("15:00"), h)
		}
		for _, t := range []time.Time{now, now.Add(-23 * time.Hour)} {
			if d := s.days[t.Format(time.DateOnly)]; d != nil {
				merge(d)
			}
		}
	} else {
		for i := days - 1; i >= 0; i-- {
			t := now.AddDate(0, 0, -i)
			var sum Hour
			if d := s.days[t.Format(time.DateOnly)]; d != nil {
				for _, h := range d.Hours {
					sum.Total += h.Total
					sum.Blocked += h.Blocked
				}
				merge(d)
			}
			add(t.Format("01/02"), sum)
		}
	}
	r.Top, r.Sources = rank(top, 12), rank(src, 12)
	return r
}

func rank(m map[string]int, n int) []count {
	out := make([]count, 0, len(m))
	for k, v := range m {
		out = append(out, count{k, v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out[:min(n, len(out))]
}
