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

// Typing speed per session in words per minute (a word is five keystrokes, space included), drawn
// uniformly once per Typist.
const (
	MinWPM = 40
	MaxWPM = 80
)

// Inter-key interval (key down to next key down) is ex-Gaussian, the shape keystroke-dynamics studies
// find: a normal part plus an exponential tail. As fractions of the session's mean interval:
// normal mean muFrac, normal spread sigmaFrac, tail mean tauFrac (muFrac+tauFrac = 1).
const (
	muFrac    = 0.68
	sigmaFrac = 0.16
	tauFrac   = 0.32
)

// Context factors on the interval before a key.
const (
	digraphFactor  = 0.82 // a common letter pair rolls off the fingers
	repeatFactor   = 0.80 // the same key again
	wordStart      = 1.22 // first letter after a space
	afterPunct     = 1.45 // the key after a comma, colon, closing bracket...
	afterSentence  = 1.75 // the key after . ! ?
	shiftedFactor  = 1.30 // a capital or shifted symbol: reach for Shift
	digitFactor    = 1.20 // the number row
	nonASCIIFactor = 1.60 // a character with no plain key
	newlineFactor  = 1.60
	symbolFactor   = 1.15 // an unshifted symbol key
)

// Thinking pauses, added on top of the interval at boundaries, log-normal around thinkMedian.
const (
	thinkWord     = 0.035 // chance at a word boundary
	thinkClause   = 0.15  // after , ; : and a space
	thinkSentence = 0.30  // after . ! ? and a space
	thinkMedian   = 650 * time.Millisecond
	thinkSigma    = 0.55
)

// Drift: slower for the first keys of a field (warmUp, fading over warmKeys), slowly slower over a long
// session (tire, reached over tireKeys), and a slow wander in rhythm (AR(1) in log space).
const (
	warmUp   = 0.18
	warmKeys = 18.0
	tire     = 0.10
	tireKeys = 800.0
	wanderAR = 0.92
	wanderSD = 0.045
)

// Key hold (down to up) is log-normal: median holdMedian, log spread holdSigma (about 60 to 120 ms
// for 90% of keys), a little longer for shifted keys.
const (
	holdMedian = 85 * time.Millisecond
	holdSigma  = 0.22
	holdShift  = 1.12
)

// Sane bounds only; the draws reach them rarely.
const (
	minInterval = 25 * time.Millisecond
	maxInterval = 4 * time.Second
	minHold     = 30 * time.Millisecond
	maxHold     = 260 * time.Millisecond
	minUp       = 8 * time.Millisecond // shortest key up to next key down
)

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

// New starts a session with a speed drawn from [MinWPM, MaxWPM].
func New(src Source) *Typist {
	wpm := MinWPM + src.float()*(MaxWPM-MinWPM)
	return &Typist{src: src, WPM: wpm, mean: 60000 / (wpm * 5)}
}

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
		if before < minUp {
			before = minUp + time.Duration(t.src.exp()*float64(10*time.Millisecond))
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
		f *= repeatFactor
	case unicode.IsLetter(prev) && unicode.IsLetter(r) && digraphs[string([]rune{lp, lr})]:
		f *= digraphFactor
	}
	switch {
	case prev == ' ' && unicode.IsLetter(r):
		f *= wordStart
	case prev == '\n':
		f *= wordStart
	}
	if r == ' ' || r == '\n' {
		switch {
		case sentenceEnd(prev):
			f *= afterSentence
		case unicode.IsPunct(prev) || unicode.IsSymbol(prev):
			f *= afterPunct
		}
	} else if unicode.IsPunct(prev) || unicode.IsSymbol(prev) {
		f *= afterPunct
	}
	switch {
	case r == '\n':
		f *= newlineFactor
	case r > unicode.MaxASCII:
		f *= nonASCIIFactor
	case shifted(r):
		f *= shiftedFactor
	case unicode.IsDigit(r):
		f *= digitFactor
	case unicode.IsPunct(r) || unicode.IsSymbol(r):
		f *= symbolFactor
	}
	n := float64(t.field)
	f *= 1 + warmUp*math.Exp(-n/warmKeys) + tire*(1-math.Exp(-float64(t.total)/tireKeys))
	t.wander = wanderAR*t.wander + wanderSD*t.src.norm()
	f *= math.Exp(t.wander)

	m := t.mean * f
	ms := m*muFrac + m*sigmaFrac*t.src.norm() + m*tauFrac*t.src.exp()
	return clamp(time.Duration(ms*float64(time.Millisecond)), minInterval, maxInterval)
}

// think adds an occasional longer pause at word, clause and sentence boundaries: before the first
// key of the next word.
func (t *Typist) think(prev, r rune) time.Duration {
	if prev != ' ' || r == ' ' {
		return 0
	}
	p := thinkWord
	switch {
	case sentenceEnd(t.lastNon):
		p = thinkSentence
	case t.lastNon == ',' || t.lastNon == ';' || t.lastNon == ':':
		p = thinkClause
	}
	if t.src.float() >= p {
		return 0
	}
	return logNormal(t.src, thinkMedian, thinkSigma)
}

func (t *Typist) hold(r rune) time.Duration {
	m := holdMedian
	if shifted(r) {
		m = time.Duration(float64(m) * holdShift)
	}
	return clamp(logNormal(t.src, m, holdSigma), minHold, maxHold)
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
func Span(src Source, lo, hi time.Duration) time.Duration {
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
