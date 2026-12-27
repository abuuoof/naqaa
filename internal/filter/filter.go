// Package filter parses DNS blocklists (Adblock, hosts and plain-domain
// syntax) and decides whether a hostname is blocked.
package filter

import (
	"bufio"
	"io"
	"net/netip"
	"strings"
)

// hash is FNV-1a over the lower-case hostname.
func hash(s string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(s); i++ {
		h = (h ^ uint64(s[i])) * 1099511628211
	}
	return h
}

// List is one parsed blocklist.
type List struct {
	ID         string
	blockSub   []uint64 // the domain and everything under it
	blockExact []uint64 // only the domain itself
	allowSub   []uint64
	allowExact []uint64
	blockGlob  []glob
	allowGlob  []glob
	Rules      int
	Skipped    int
}

// Parse reads a list. Unsupported lines are counted in Skipped, never guessed at.
func Parse(id string, r io.Reader) (*List, error) {
	l := &List{ID: id}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		l.addLine(sc.Text())
	}
	return l, sc.Err()
}

func (l *List) addLine(line string) {
	line = strings.ToLower(strings.TrimSpace(line))
	if line == "" || line[0] == '!' || line[0] == '#' || line[0] == '[' {
		return
	}
	if l.parse(line) {
		l.Rules++
	} else {
		l.Skipped++
	}
}

func (l *List) parse(line string) bool {
	// hosts syntax: "0.0.0.0 example.com other.example.com # note"
	if f := strings.Fields(line); len(f) > 1 {
		if _, err := netip.ParseAddr(f[0]); err != nil {
			return false
		}
		ok := false
		for _, h := range f[1:] {
			if h[0] == '#' {
				break
			}
			if ValidDomain(h) && strings.Contains(h, ".") && h != "0.0.0.0" {
				l.blockExact = append(l.blockExact, hash(h))
				ok = true
			}
		}
		return ok
	}

	allow := strings.HasPrefix(line, "@@")
	line = strings.TrimPrefix(line, "@@")
	if i := strings.IndexByte(line, '$'); i >= 0 {
		if line[i+1:] != "important" {
			return false
		}
		line = line[:i]
	}
	if line == "" || line[0] == '/' {
		return false // regular expressions are not supported
	}

	body, sub := strings.CutPrefix(line, "||")
	if sub {
		if d, ok := strings.CutSuffix(strings.TrimSuffix(body, "|"), "^"); ok && ValidDomain(d) {
			l.add(allow, true, d)
			return true
		}
	} else {
		if d, ok := strings.CutPrefix(line, "*."); ok && ValidDomain(d) {
			l.add(allow, true, d)
			return true
		}
		if ValidDomain(line) && strings.Contains(line, ".") && line[0] != '-' && line[0] != '.' {
			l.add(allow, false, line)
			return true
		}
	}
	g, ok := compileGlob(line)
	if !ok {
		return false
	}
	if allow {
		l.allowGlob = append(l.allowGlob, g)
	} else {
		l.blockGlob = append(l.blockGlob, g)
	}
	return true
}

func (l *List) add(allow, sub bool, d string) {
	h := hash(d)
	switch {
	case allow && sub:
		l.allowSub = append(l.allowSub, h)
	case allow:
		l.allowExact = append(l.allowExact, h)
	case sub:
		l.blockSub = append(l.blockSub, h)
	default:
		l.blockExact = append(l.blockExact, h)
	}
}

// ValidDomain reports whether s is a syntactically valid lower-case hostname.
func ValidDomain(s string) bool {
	if s == "" || len(s) > 253 || s[0] == '.' || s[len(s)-1] == '.' {
		return false
	}
	prev := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') || c == '.' && prev == '.' {
			return false
		}
		prev = c
	}
	return true
}

// glob is an Adblock pattern applied to a bare hostname.
type glob struct {
	parts      []string // literal parts between '*'
	label      bool     // "||": must begin at a label boundary
	start, end bool     // anchored to the start / end of the hostname
	src        string
}

func compileGlob(p string) (glob, bool) {
	g := glob{src: p}
	switch {
	case strings.HasPrefix(p, "||"):
		g.label, p = true, p[2:]
	case strings.HasPrefix(p, "|"):
		g.start, p = true, p[1:]
	}
	if t := strings.TrimRight(p, "^|"); t != p {
		g.end, p = true, t
	}
	n := 0
	g.parts = strings.Split(p, "*")
	for _, s := range g.parts {
		n += len(s)
		for i := 0; i < len(s); i++ {
			c := s[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
				return g, false
			}
		}
	}
	return g, n >= 4 // refuse patterns so short they would match half the web
}

func (g *glob) match(host string) bool {
	for _, p := range g.parts {
		if !strings.Contains(host, p) {
			return false
		}
	}
	if g.start {
		return g.from(host)
	}
	if g.label {
		for h := host; ; {
			if g.from(h) {
				return true
			}
			i := strings.IndexByte(h, '.')
			if i < 0 {
				return false
			}
			h = h[i+1:]
		}
	}
	for i := range host {
		if g.from(host[i:]) {
			return true
		}
	}
	return false
}

// from matches the pattern with its first part at the very start of h.
func (g *glob) from(h string) bool {
	if !strings.HasPrefix(h, g.parts[0]) {
		return false
	}
	h = h[len(g.parts[0]):]
	last := len(g.parts) - 1
	if last == 0 {
		return !g.end || h == ""
	}
	for _, p := range g.parts[1:last] {
		i := strings.Index(h, p)
		if i < 0 {
			return false
		}
		h = h[i+len(p):]
	}
	if g.end {
		return strings.HasSuffix(h, g.parts[last])
	}
	return strings.Contains(h, g.parts[last])
}

// Verdict is the outcome for one hostname.
type Verdict struct {
	Blocked bool
	Allowed bool   // an explicit rule lets it through
	Source  string // list ID, or "user"
	Rule    string // the domain or pattern that matched
}

type globRef struct {
	glob
	list uint8
}

// Engine is an immutable, merged view of all enabled lists.
type Engine struct {
	ids        []string
	blockSub   map[uint64]uint8
	blockExact map[uint64]uint8
	allowSub   map[uint64]uint8
	allowExact map[uint64]uint8
	blockGlob  []globRef
	allowGlob  []globRef
	user       map[string]bool // domain -> blocked?
}

// Build merges lists; user maps a domain to true (block) or false (allow).
func Build(lists []*List, user map[string]bool) *Engine {
	n := 0
	for _, l := range lists {
		n += len(l.blockSub)
	}
	e := &Engine{
		blockSub: make(map[uint64]uint8, n), blockExact: map[uint64]uint8{},
		allowSub: map[uint64]uint8{}, allowExact: map[uint64]uint8{}, user: user,
	}
	fill := func(m map[uint64]uint8, hs []uint64, i uint8) {
		for _, h := range hs {
			if _, dup := m[h]; !dup {
				m[h] = i
			}
		}
	}
	for i, l := range lists {
		id := uint8(i)
		e.ids = append(e.ids, l.ID)
		fill(e.blockSub, l.blockSub, id)
		fill(e.blockExact, l.blockExact, id)
		fill(e.allowSub, l.allowSub, id)
		fill(e.allowExact, l.allowExact, id)
		for _, g := range l.blockGlob {
			e.blockGlob = append(e.blockGlob, globRef{g, id})
		}
		for _, g := range l.allowGlob {
			e.allowGlob = append(e.allowGlob, globRef{g, id})
		}
	}
	return e
}

// Size is the number of distinct blocking rules.
func (e *Engine) Size() int { return len(e.blockSub) + len(e.blockExact) + len(e.blockGlob) }

// Check decides on a hostname. The user's own rules win, and among them the
// most specific one; then list exceptions; then list blocks.
func (e *Engine) Check(host string) Verdict {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	for h := host; h != ""; h = parent(h) {
		if block, ok := e.user[h]; ok {
			return Verdict{Blocked: block, Allowed: !block, Source: "user", Rule: h}
		}
	}
	if id, rule, ok := find(host, e.allowExact, e.allowSub, e.allowGlob); ok {
		return Verdict{Allowed: true, Source: e.ids[id], Rule: rule}
	}
	if id, rule, ok := find(host, e.blockExact, e.blockSub, e.blockGlob); ok {
		return Verdict{Blocked: true, Source: e.ids[id], Rule: rule}
	}
	return Verdict{}
}

func find(host string, exact, sub map[uint64]uint8, globs []globRef) (uint8, string, bool) {
	if id, ok := exact[hash(host)]; ok {
		return id, host, true
	}
	for h := host; h != ""; h = parent(h) {
		if id, ok := sub[hash(h)]; ok {
			return id, h, true
		}
	}
	for i := range globs {
		if globs[i].match(host) {
			return globs[i].list, globs[i].src, true
		}
	}
	return 0, "", false
}

func parent(h string) string {
	i := strings.IndexByte(h, '.')
	if i < 0 {
		return ""
	}
	return h[i+1:]
}
