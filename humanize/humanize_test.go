package humanize

import (
	"math"
	"strings"
	"testing"
	"time"
	"unicode"
)

const prose = "Hello, I am Asha. I lead the payments platform team at a fintech in Bengaluru, where we moved " +
	"card settlement from nightly batches to a streaming pipeline. That cut reconciliation time from two days " +
	"to under an hour; it also removed most manual fixes. Before that I built search ranking for a marketplace " +
	"with forty million listings. I would like to talk about the role, because the problems you describe are " +
	"close to the ones I enjoy most. Thank you for reading!"

func seeded(seed uint64) *Typist { return New(Seeded(seed, seed^0x9e3779b97f4a7c15), Default) }

// gap is one keystroke as typed: the key, the key before it, and key down to key down.
type gap struct {
	prev, r rune
	iki     time.Duration
}

// run types text as one field and returns every key-down-to-key-down interval.
func run(ty *Typist, text string) []gap {
	ty.Field()
	var out []gap
	var prev rune
	var held time.Duration
	for i, r := range []rune(text) {
		k := ty.Next(r)
		if i > 0 {
			out = append(out, gap{prev, r, held + k.Before})
		}
		prev, held = r, k.Hold
	}
	return out
}

func stats(xs []float64) (mean, sd, skew float64) {
	for _, x := range xs {
		mean += x
	}
	mean /= float64(len(xs))
	var m2, m3 float64
	for _, x := range xs {
		d := x - mean
		m2 += d * d
		m3 += d * d * d
	}
	m2 /= float64(len(xs))
	m3 /= float64(len(xs))
	return mean, math.Sqrt(m2), m3 / math.Pow(m2, 1.5)
}

func ms(gs []gap, keep func(gap) bool) []float64 {
	var out []float64
	for _, g := range gs {
		if keep == nil || keep(g) {
			out = append(out, float64(g.iki)/float64(time.Millisecond))
		}
	}
	return out
}

func TestIntervalsRightSkewedAroundSpeed(t *testing.T) {
	t.Parallel()
	for seed := uint64(1); seed <= 5; seed++ {
		ty := seeded(seed)
		var gs []gap
		for range 6 {
			gs = append(gs, run(ty, prose)...)
		}
		base := 60000 / (ty.WPM * 5)
		mean, sd, skew := stats(ms(gs, nil))
		if mean < base || mean > base*1.4 {
			t.Errorf("seed %d, %.0f wpm: mean interval %.0f ms, want %.0f..%.0f", seed, ty.WPM, mean, base, base*1.4)
		}
		if skew < 0.8 {
			t.Errorf("seed %d: skewness %.2f, want right-skewed", seed, skew)
		}
		// Plain letter to letter inside words: the core rhythm, without pauses or shifts.
		inner := ms(gs, func(g gap) bool {
			return unicode.IsLower(g.prev) && unicode.IsLower(g.r)
		})
		m, s, k := stats(inner)
		if cv := s / m; cv < 0.3 || cv > 0.7 {
			t.Errorf("seed %d: letter-to-letter CV %.2f, want 0.3..0.7", seed, cv)
		}
		if k <= 0 {
			t.Errorf("seed %d: letter-to-letter skewness %.2f, want > 0", seed, k)
		}
		if cv := sd / mean; cv < 0.3 {
			t.Errorf("seed %d: overall CV %.2f, too even", seed, cv)
		}
	}
}

func TestHoldTimes(t *testing.T) {
	t.Parallel()
	ty := seeded(7)
	var hs []float64
	for _, r := range strings.Repeat("the quick brown fox ", 100) {
		hs = append(hs, float64(ty.Next(r).Hold)/float64(time.Millisecond))
	}
	mean, sd, skew := stats(hs)
	if mean < 70 || mean > 100 || sd < 10 || skew <= 0 {
		t.Errorf("hold mean %.0f sd %.0f skew %.2f, want ~85 ms, spread, right-skewed", mean, sd, skew)
	}
}

func TestConsecutiveNotConstant(t *testing.T) {
	t.Parallel()
	gs := ms(run(seeded(3), prose), nil)
	same, var1 := 0, 0.0
	for i := 1; i < len(gs); i++ {
		if gs[i] == gs[i-1] {
			same++
		}
		var1 += math.Abs(gs[i] - gs[i-1])
	}
	mean, _, _ := stats(gs)
	if same > 0 || var1/float64(len(gs)-1) < 0.25*mean {
		t.Errorf("%d repeated intervals, mean step %.0f ms against mean %.0f ms", same, var1/float64(len(gs)-1), mean)
	}
}

func TestSessionsDiffer(t *testing.T) {
	t.Parallel()
	a, b := seeded(11), seeded(12)
	if a.WPM == b.WPM {
		t.Fatal("two sessions drew the same speed")
	}
	ga, gb := run(a, prose), run(b, prose)
	diff := 0
	for i := range ga {
		if ga[i].iki != gb[i].iki {
			diff++
		}
	}
	if diff < len(ga)*9/10 {
		t.Errorf("only %d of %d intervals differ between sessions", diff, len(ga))
	}
	ma, _, _ := stats(ms(ga, nil))
	mb, _, _ := stats(ms(gb, nil))
	if math.Abs(ma-mb) < 1 {
		t.Errorf("session means %.1f and %.1f ms", ma, mb)
	}
}

func TestSameSeedSameSequence(t *testing.T) {
	t.Parallel()
	a, b := seeded(42), seeded(42)
	for _, r := range prose {
		if ka, kb := a.Next(r), b.Next(r); ka != kb {
			t.Fatalf("%q: %+v vs %+v", r, ka, kb)
		}
	}
}

func TestPunctuationAndCapitalsSlower(t *testing.T) {
	t.Parallel()
	ty := seeded(5)
	var gs []gap
	for range 20 {
		gs = append(gs, run(ty, prose)...)
	}
	letters := func(g gap) bool { return unicode.IsLower(g.prev) && unicode.IsLower(g.r) }
	plain, _, _ := stats(ms(gs, letters))
	afterPunct, _, _ := stats(ms(gs, func(g gap) bool { return unicode.IsPunct(g.prev) }))
	capital, _, _ := stats(ms(gs, func(g gap) bool { return unicode.IsUpper(g.r) }))
	wordStart, _, _ := stats(ms(gs, func(g gap) bool { return g.prev == ' ' && unicode.IsLower(g.r) }))
	if afterPunct < plain*1.3 {
		t.Errorf("after punctuation %.0f ms, letters %.0f ms", afterPunct, plain)
	}
	if capital < plain*1.3 {
		t.Errorf("capitals %.0f ms, letters %.0f ms", capital, plain)
	}
	if wordStart < plain*1.15 {
		t.Errorf("word start %.0f ms, letters %.0f ms", wordStart, plain)
	}
	pairs, _, _ := stats(ms(gs, func(g gap) bool { return letters(g) && digraphs[string([]rune{g.prev, g.r})] }))
	if pairs >= plain {
		t.Errorf("common pairs %.0f ms, all letters %.0f ms", pairs, plain)
	}
}

func TestWarmUpAndTiring(t *testing.T) {
	t.Parallel()
	// Mean over many sessions of the first keys of a field against keys well into it.
	var early, mid, late []float64
	for seed := uint64(100); seed < 400; seed++ {
		ty := seeded(seed)
		base := 60000 / (ty.WPM * 5)
		text := strings.Repeat("lorem ipsum dolor sit amet ", 60)
		gs := run(ty, text)
		norm := func(g gap) float64 { return float64(g.iki) / float64(time.Millisecond) / base }
		for i, g := range gs {
			switch {
			case i < 10:
				early = append(early, norm(g))
			case i >= 100 && i < 300:
				mid = append(mid, norm(g))
			case i >= len(gs)-200:
				late = append(late, norm(g))
			}
		}
	}
	e, _, _ := stats(early)
	m, _, _ := stats(mid)
	l, _, _ := stats(late)
	if e <= m || l <= m {
		t.Errorf("relative means: first keys %.3f, middle %.3f, end %.3f; want warm-up and tiring", e, m, l)
	}
}

func TestSpan(t *testing.T) {
	t.Parallel()
	src := Seeded(1, 2)
	lo, hi := 300*time.Millisecond, 1100*time.Millisecond
	var xs []float64
	in := 0
	for range 5000 {
		d := Span(src, Range{300, 1100})
		if d < lo/2 || d > hi*2 {
			t.Fatalf("Span %v outside %v..%v", d, lo/2, hi*2)
		}
		if d >= lo && d <= hi {
			in++
		}
		xs = append(xs, float64(d))
	}
	_, _, skew := stats(xs)
	if in < 4300 || in > 4700 || skew <= 0 {
		t.Errorf("%d of 5000 inside %v..%v, skew %.2f; want about 90%%, right-skewed", in, lo, hi, skew)
	}
}
