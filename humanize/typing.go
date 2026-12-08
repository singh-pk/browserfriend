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
	set := map[string]bool{}
	for _, pair := range strings.Fields("th he in er an re on at en nd ti es or te of ed is it al ar st to nt ng se ha as ou io le ve co me de hi ri ro ic ne ea ra ce li ch ll be ma si om ur") {
		set[pair] = true
	}

	return set
}()

// Typist is one typing session: a speed drawn once, and the state that drifts. Not safe for use from
// more than one goroutine at a time.
type Typist struct {
	source       Source
	style        Style
	WPM          float64
	mean         float64 // mean interval in ms at the session speed
	field        int     // keys typed in the current field
	total        int     // keys typed in the session
	wander       float64 // log-space rhythm offset
	previous     rune
	hasPrevious  bool
	held         time.Duration // hold of the previous key
	lastNonSpace rune          // the last character that was not a space
}

// New starts a session typing in style, at a speed drawn from style.WPM.
func New(source Source, style Style) *Typist {
	wpm := style.WPM[0] + source.float()*(style.WPM[1]-style.WPM[0])
	return &Typist{source: source, style: style, WPM: wpm, mean: 60000 / (wpm * 5)}
}

// Style is the style the session types in.
func (t *Typist) Style() Style { return t.style }

// Field marks the start of a new field: warm-up starts again and the first key has no previous one.
func (t *Typist) Field() {
	t.field = 0
	t.hasPrevious = false
}

// Key is the timing of one keystroke: Before is the wait before pressing it (zero for a field's first
// key), Hold the time it stays down.
type Key struct {
	Before, Hold time.Duration
}

// Next returns the timing for typing character after whatever this session typed last.
func (t *Typist) Next(character rune) Key {
	hold := t.hold(character)

	var before time.Duration
	if t.hasPrevious {
		// The interval runs key down to key down; the previous key's hold already used part of it.
		before = t.interval(t.previous, character) - t.held
		if before < Milliseconds(t.style.MinUpMs) {
			before = Milliseconds(t.style.MinUpMs) + time.Duration(t.source.exponential()*float64(10*time.Millisecond))
		}

		before += t.think(t.previous, character)
	}

	t.previous, t.hasPrevious = character, true
	t.field++
	t.total++

	t.held = hold
	if character != ' ' {
		t.lastNonSpace = character
	}

	return Key{Before: before, Hold: hold}
}

// interval draws key down to key down from previous to character: the session's mean, scaled by the
// keys and the drift, as an ex-Gaussian.
func (t *Typist) interval(previous, character rune) time.Duration {
	mean := t.mean * t.keyFactor(previous, character) * t.drift()
	milliseconds := mean*t.style.Mu + mean*t.style.Sigma*t.source.normal() + mean*t.style.Tau*t.source.exponential()

	return clamp(Milliseconds(milliseconds), Milliseconds(t.style.Interval[0]), Milliseconds(t.style.Interval[1]))
}

// keyFactor is how much slower (above 1) or faster the step from previous to character is than plain
// letters.
func (t *Typist) keyFactor(previous, character rune) float64 {
	factor := 1.0
	punctuation := func(key rune) bool { return unicode.IsPunct(key) || unicode.IsSymbol(key) }

	// The pair: the same key again, or a common one.
	switch {
	case previous == character:
		factor *= t.style.Repeat
	case unicode.IsLetter(previous) && unicode.IsLetter(character) && digraphs[string([]rune{unicode.ToLower(previous), unicode.ToLower(character)})]:
		factor *= t.style.Digraph
	}

	// What came before: a word or line start, or the end of a sentence or clause.
	if previous == ' ' && unicode.IsLetter(character) || previous == '\n' {
		factor *= t.style.WordStart
	}

	switch {
	case (character == ' ' || character == '\n') && sentenceEnd(previous):
		factor *= t.style.AfterSentence
	case punctuation(previous):
		factor *= t.style.AfterPunct
	}

	// The key itself.
	switch {
	case character == '\n':
		factor *= t.style.Newline
	case character > unicode.MaxASCII:
		factor *= t.style.NonASCII
	case shifted(character):
		factor *= t.style.Shifted
	case unicode.IsDigit(character):
		factor *= t.style.Digit
	case punctuation(character):
		factor *= t.style.Symbol
	}

	return factor
}

// drift is the slow change in pace: warm-up at a field's start, tiring over the session, and a wander
// that moves a little with every key.
func (t *Typist) drift() float64 {
	warm := t.style.WarmUp * math.Exp(-float64(t.field)/t.style.WarmKeys)
	tired := t.style.Tire * (1 - math.Exp(-float64(t.total)/t.style.TireKeys))
	t.wander = t.style.WanderAR*t.wander + t.style.WanderSD*t.source.normal()

	return (1 + warm + tired) * math.Exp(t.wander)
}

// think adds an occasional longer pause at word, clause and sentence boundaries: before the first
// key of the next word.
func (t *Typist) think(previous, character rune) time.Duration {
	if previous != ' ' || character == ' ' {
		return 0
	}

	chance := t.style.ThinkWord
	switch {
	case sentenceEnd(t.lastNonSpace):
		chance = t.style.ThinkSentence
	case t.lastNonSpace == ',' || t.lastNonSpace == ';' || t.lastNonSpace == ':':
		chance = t.style.ThinkClause
	}

	if t.source.float() >= chance {
		return 0
	}

	return logNormal(t.source, Milliseconds(t.style.ThinkMs), t.style.ThinkSigma)
}

func (t *Typist) hold(character rune) time.Duration {
	median := Milliseconds(t.style.HoldMs)
	if shifted(character) {
		median = time.Duration(float64(median) * t.style.HoldShift)
	}

	return clamp(logNormal(t.source, median, t.style.HoldSigma), Milliseconds(t.style.Hold[0]), Milliseconds(t.style.Hold[1]))
}

// shifted reports whether r needs Shift on a US keyboard.
func shifted(r rune) bool {
	return unicode.IsUpper(r) && r <= unicode.MaxASCII || strings.ContainsRune(`!@#$%^&*()_+{}|:"<>?~`, r)
}

func sentenceEnd(r rune) bool { return r == '.' || r == '!' || r == '?' }
