package humanize

import (
	"math"
	"strings"
	"time"
	"unicode"
)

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

// digraphs are the most common English letter pairs.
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
		// The interval runs key down to key down; the previous key's hold already used part of it.
		before = t.interval(t.prev, r) - t.held
		if before < Milliseconds(t.s.MinUpMs) {
			before = Milliseconds(t.s.MinUpMs) + time.Duration(t.src.exp()*float64(10*time.Millisecond))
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

// interval draws key down to key down from prev to r: the session's mean, scaled by the keys and the
// drift, as an ex-Gaussian.
func (t *Typist) interval(prev, r rune) time.Duration {
	m := t.mean * t.keyFactor(prev, r) * t.drift()
	ms := m*t.s.Mu + m*t.s.Sigma*t.src.norm() + m*t.s.Tau*t.src.exp()
	return clamp(Milliseconds(ms), Milliseconds(t.s.Interval[0]), Milliseconds(t.s.Interval[1]))
}

// keyFactor is how much slower (above 1) or faster the step from prev to r is than plain letters.
func (t *Typist) keyFactor(prev, r rune) float64 {
	f := 1.0
	punct := func(c rune) bool { return unicode.IsPunct(c) || unicode.IsSymbol(c) }

	// The pair: the same key again, or a common one.
	switch {
	case prev == r:
		f *= t.s.Repeat
	case unicode.IsLetter(prev) && unicode.IsLetter(r) && digraphs[string([]rune{unicode.ToLower(prev), unicode.ToLower(r)})]:
		f *= t.s.Digraph
	}

	// What came before: a word or line start, or the end of a sentence or clause.
	if prev == ' ' && unicode.IsLetter(r) || prev == '\n' {
		f *= t.s.WordStart
	}
	switch {
	case (r == ' ' || r == '\n') && sentenceEnd(prev):
		f *= t.s.AfterSentence
	case punct(prev):
		f *= t.s.AfterPunct
	}

	// The key itself.
	switch {
	case r == '\n':
		f *= t.s.Newline
	case r > unicode.MaxASCII:
		f *= t.s.NonASCII
	case shifted(r):
		f *= t.s.Shifted
	case unicode.IsDigit(r):
		f *= t.s.Digit
	case punct(r):
		f *= t.s.Symbol
	}
	return f
}

// drift is the slow change in pace: warm-up at a field's start, tiring over the session, and a wander
// that moves a little with every key.
func (t *Typist) drift() float64 {
	warm := t.s.WarmUp * math.Exp(-float64(t.field)/t.s.WarmKeys)
	tired := t.s.Tire * (1 - math.Exp(-float64(t.total)/t.s.TireKeys))
	t.wander = t.s.WanderAR*t.wander + t.s.WanderSD*t.src.norm()
	return (1 + warm + tired) * math.Exp(t.wander)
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
	return logNormal(t.src, Milliseconds(t.s.ThinkMs), t.s.ThinkSigma)
}

func (t *Typist) hold(r rune) time.Duration {
	m := Milliseconds(t.s.HoldMs)
	if shifted(r) {
		m = time.Duration(float64(m) * t.s.HoldShift)
	}
	return clamp(logNormal(t.src, m, t.s.HoldSigma), Milliseconds(t.s.Hold[0]), Milliseconds(t.s.Hold[1]))
}

// shifted reports whether r needs Shift on a US keyboard.
func shifted(r rune) bool {
	return unicode.IsUpper(r) && r <= unicode.MaxASCII || strings.ContainsRune(`!@#$%^&*()_+{}|:"<>?~`, r)
}

func sentenceEnd(r rune) bool { return r == '.' || r == '!' || r == '?' }
