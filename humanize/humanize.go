// Package humanize draws the timing of a person typing and pausing: how long each key is held, the gap
// to the next key, and the pauses between actions. It only computes durations; the caller waits them
// out. The characters typed are never changed (no typos, no corrections).
package humanize

import (
	"math"
	"math/rand/v2"
	"strings"
	"time"
	"unicode"
)

// Source is the randomness a draw needs. Seeded gives a reproducible one; Global uses math/rand/v2's
// shared generator, safe from any goroutine.
type Source struct {
	float, norm, exp func() float64
}

// Seeded is a Source that repeats its sequence for the same seed.
func Seeded(seed1, seed2 uint64) Source {
	r := rand.New(rand.NewPCG(seed1, seed2))
	return Source{r.Float64, r.NormFloat64, r.ExpFloat64}
}

// Global draws from math/rand/v2's shared generator (safe for concurrent use). It is a function, not a
// variable, so nothing can swap the process's randomness.
func Global() Source { return Source{rand.Float64, rand.NormFloat64, rand.ExpFloat64} }

// Range is a span of milliseconds, low and high.
type Range [2]float64

// Style is how a person types. Every field is a setting; Default is what a session uses unless told
// otherwise. Durations are in milliseconds.
type Style struct {
	// Speed per session in words per minute (a word is five keystrokes, space included), drawn
	// uniformly once per Typist.
	WPM [2]float64 `json:"wpm"`
	// The inter-key interval (key down to next key down) is ex-Gaussian, the shape keystroke-dynamics
	// studies find: a normal part plus an exponential tail. As fractions of the session's mean
	// interval: normal mean Mu, normal spread Sigma, tail mean Tau (Mu+Tau = 1).
	Mu    float64 `json:"mu"`
	Sigma float64 `json:"sigma"`
	Tau   float64 `json:"tau"`
	// Factors on the interval before a key.
	Digraph       float64 `json:"digraph"`        // a common letter pair rolls off the fingers
	Repeat        float64 `json:"repeat"`         // the same key again
	WordStart     float64 `json:"word_start"`     // first letter after a space
	AfterPunct    float64 `json:"after_punct"`    // the key after a comma, colon, closing bracket...
	AfterSentence float64 `json:"after_sentence"` // the key after . ! ?
	Shifted       float64 `json:"shifted"`        // a capital or shifted symbol: reach for Shift
	Digit         float64 `json:"digit"`          // the number row
	NonASCII      float64 `json:"non_ascii"`      // a character with no plain key
	Newline       float64 `json:"newline"`
	Symbol        float64 `json:"symbol"` // an unshifted symbol key
	// Thinking pauses, added on top of the interval at boundaries: the chance of one, and its
	// log-normal median and spread.
	ThinkWord     float64 `json:"think_word"`     // at a word boundary
	ThinkClause   float64 `json:"think_clause"`   // after , ; : and a space
	ThinkSentence float64 `json:"think_sentence"` // after . ! ? and a space
	ThinkMs       float64 `json:"think_ms"`
	ThinkSigma    float64 `json:"think_sigma"`
	// Drift: slower for the first keys of a field (WarmUp, fading over WarmKeys), slowly slower over a
	// long session (Tire, reached over TireKeys), and a slow wander in rhythm (AR(1) in log space).
	WarmUp   float64 `json:"warm_up"`
	WarmKeys float64 `json:"warm_keys"`
	Tire     float64 `json:"tire"`
	TireKeys float64 `json:"tire_keys"`
	WanderAR float64 `json:"wander_ar"`
	WanderSD float64 `json:"wander_sd"`
	// Key hold (down to up) is log-normal around HoldMs with log spread HoldSigma, HoldShift times
	// longer for shifted keys.
	HoldMs    float64 `json:"hold_ms"`
	HoldSigma float64 `json:"hold_sigma"`
	HoldShift float64 `json:"hold_shift"`
	// Bounds the draws reach rarely: the interval, the hold, and the shortest key up to next key down.
	Interval Range   `json:"interval_ms"`
	Hold     Range   `json:"hold_bounds_ms"`
	MinUpMs  float64 `json:"min_up_ms"`
}

// Default is a person typing at an ordinary pace.
var Default = Style{
	WPM: [2]float64{40, 80}, Mu: 0.68, Sigma: 0.16, Tau: 0.32,
	Digraph: 0.82, Repeat: 0.80, WordStart: 1.22, AfterPunct: 1.45, AfterSentence: 1.75, Shifted: 1.30,
	Digit: 1.20, NonASCII: 1.60, Newline: 1.60, Symbol: 1.15,
	ThinkWord: 0.035, ThinkClause: 0.15, ThinkSentence: 0.30, ThinkMs: 650, ThinkSigma: 0.55,
	WarmUp: 0.18, WarmKeys: 18, Tire: 0.10, TireKeys: 800, WanderAR: 0.92, WanderSD: 0.045,
	HoldMs: 85, HoldSigma: 0.22, HoldShift: 1.12,
	Interval: Range{25, 4000}, Hold: Range{30, 260}, MinUpMs: 8,
}

// Ms is n milliseconds.
func Ms(n float64) time.Duration { return time.Duration(n * float64(time.Millisecond)) }

var digraphs = func() map[string]bool {
	m := map[string]bool{}
	for _, d := range strings.Fields("th he in er an re on at en nd ti es or te of ed is it al ar st to nt ng se ha as ou io le ve co me de hi ri ro ic ne ea ra ce li ch ll be ma si om ur") {
		m[d] = true
	}
	return m
}()

// Typist is one typing session: a speed drawn once, and the state that drifts. Not safe for use from
// more than one goroutine at a time.
type Typist struct {
	src     Source
	s       Style
	WPM     float64
	mean    float64 // mean interval in ms at the session speed
	field   int     // keys typed in the current field
	total   int     // keys typed in the session
	wander  float64 // log-space rhythm offset
	prev    rune
	hasPrev bool
	held    time.Duration // hold of the previous key
	lastNon rune          // the last character that was not a space
}

// New starts a session typing in style s, at a speed drawn from s.WPM.
func New(src Source, s Style) *Typist {
	wpm := s.WPM[0] + src.float()*(s.WPM[1]-s.WPM[0])
	return &Typist{src: src, s: s, WPM: wpm, mean: 60000 / (wpm * 5)}
}

// Style is the style the session types in.
func (t *Typist) Style() Style { return t.s }

// Field marks the start of a new field: warm-up starts again and the first key has no previous one.
func (t *Typist) Field() {
	t.field = 0
	t.hasPrev = false
}

// Key is the timing of one keystroke: Before is the wait before pressing it (zero for a field's first
// key), Hold the time it stays down.
type Key struct {
	Before, Hold time.Duration
}

// Next returns the timing for typing r after whatever this session typed last.
func (t *Typist) Next(r rune) Key {
	hold := t.hold(r)
	var before time.Duration
	if t.hasPrev {
		iki := t.interval(t.prev, r)
		// iki runs key down to key down; the previous key's hold already used part of it.
		before = iki - t.held
		if before < Ms(t.s.MinUpMs) {
			before = Ms(t.s.MinUpMs) + time.Duration(t.src.exp()*float64(10*time.Millisecond))
		}
		before += t.think(t.prev, r)
	}
	t.prev, t.hasPrev = r, true
	t.field++
	t.total++
	t.held = hold
	if r != ' ' {
		t.lastNon = r
	}
	return Key{Before: before, Hold: hold}
}

func (t *Typist) interval(prev, r rune) time.Duration {
	f := 1.0
	lp, lr := unicode.ToLower(prev), unicode.ToLower(r)
	switch {
	case prev == r:
		f *= t.s.Repeat
	case unicode.IsLetter(prev) && unicode.IsLetter(r) && digraphs[string([]rune{lp, lr})]:
		f *= t.s.Digraph
	}
	switch {
	case prev == ' ' && unicode.IsLetter(r):
		f *= t.s.WordStart
	case prev == '\n':
		f *= t.s.WordStart
	}
	if r == ' ' || r == '\n' {
		switch {
		case sentenceEnd(prev):
			f *= t.s.AfterSentence
		case unicode.IsPunct(prev) || unicode.IsSymbol(prev):
			f *= t.s.AfterPunct
		}
	} else if unicode.IsPunct(prev) || unicode.IsSymbol(prev) {
		f *= t.s.AfterPunct
	}
	switch {
	case r == '\n':
		f *= t.s.Newline
	case r > unicode.MaxASCII:
		f *= t.s.NonASCII
	case shifted(r):
		f *= t.s.Shifted
	case unicode.IsDigit(r):
		f *= t.s.Digit
	case unicode.IsPunct(r) || unicode.IsSymbol(r):
		f *= t.s.Symbol
	}
	n := float64(t.field)
	f *= 1 + t.s.WarmUp*math.Exp(-n/t.s.WarmKeys) + t.s.Tire*(1-math.Exp(-float64(t.total)/t.s.TireKeys))
	t.wander = t.s.WanderAR*t.wander + t.s.WanderSD*t.src.norm()
	f *= math.Exp(t.wander)

	m := t.mean * f
	ms := m*t.s.Mu + m*t.s.Sigma*t.src.norm() + m*t.s.Tau*t.src.exp()
	return clamp(time.Duration(ms*float64(time.Millisecond)), Ms(t.s.Interval[0]), Ms(t.s.Interval[1]))
}

// think adds an occasional longer pause at word, clause and sentence boundaries: before the first
// key of the next word.
func (t *Typist) think(prev, r rune) time.Duration {
	if prev != ' ' || r == ' ' {
		return 0
	}
	p := t.s.ThinkWord
	switch {
	case sentenceEnd(t.lastNon):
		p = t.s.ThinkSentence
	case t.lastNon == ',' || t.lastNon == ';' || t.lastNon == ':':
		p = t.s.ThinkClause
	}
	if t.src.float() >= p {
		return 0
	}
	return logNormal(t.src, Ms(t.s.ThinkMs), t.s.ThinkSigma)
}

func (t *Typist) hold(r rune) time.Duration {
	m := Ms(t.s.HoldMs)
	if shifted(r) {
		m = time.Duration(float64(m) * t.s.HoldShift)
	}
	return clamp(logNormal(t.src, m, t.s.HoldSigma), Ms(t.s.Hold[0]), Ms(t.s.Hold[1]))
}

// shifted reports whether r needs Shift on a US keyboard.
func shifted(r rune) bool {
	return unicode.IsUpper(r) && r <= unicode.MaxASCII || strings.ContainsRune(`!@#$%^&*()_+{}|:"<>?~`, r)
}

func sentenceEnd(r rune) bool { return r == '.' || r == '!' || r == '?' }

// logNormal draws a log-normal duration with the given median and log-space spread.
func logNormal(src Source, median time.Duration, sigma float64) time.Duration {
	return time.Duration(float64(median) * math.Exp(sigma*src.norm()))
}

// Span draws a pause meant to fall mostly between lo and hi: log-normal with its median at their
// geometric mean and about 90% of draws inside, right-skewed, never below lo/2 or above hi*2.
func Span(src Source, r Range) time.Duration {
	lo, hi := Ms(r[0]), Ms(r[1])
	if hi <= lo {
		return lo
	}
	median := math.Sqrt(float64(lo) * float64(hi))
	sigma := math.Log(float64(hi)/float64(lo)) / (2 * 1.645)
	return clamp(logNormal(src, time.Duration(median), sigma), lo/2, hi*2)
}

func clamp(d, lo, hi time.Duration) time.Duration {
	return max(lo, min(hi, d))
}
