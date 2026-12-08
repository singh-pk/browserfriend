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
	previous, key rune
	interval      time.Duration
}

// run types text as one field and returns every key-down-to-key-down interval.
func run(typist *Typist, text string) []gap {
	typist.Field()

	var (
		out      []gap
		previous rune
		held     time.Duration
	)

	for i, r := range []rune(text) {
		timing := typist.Next(r)
		if i > 0 {
			out = append(out, gap{previous, r, held + timing.Before})
		}

		previous, held = r, timing.Hold
	}

	return out
}

func milliseconds(gaps []gap, keep func(gap) bool) []float64 {
	var out []float64

	for _, step := range gaps {
		if keep == nil || keep(step) {
			out = append(out, float64(step.interval)/float64(time.Millisecond))
		}
	}

	return out
}

func TestIntervalsRightSkewedAroundSpeed(t *testing.T) {
	t.Parallel()

	for seed := uint64(1); seed <= 5; seed++ {
		typist := seeded(seed)

		var gaps []gap
		for range 6 {
			gaps = append(gaps, run(typist, prose)...)
		}

		base := 60000 / (typist.WPM * 5)

		mean, deviation, skewness := stats(milliseconds(gaps, nil))
		if mean < base || mean > base*1.4 {
			t.Errorf("seed %d, %.0f wpm: mean interval %.0f ms, want %.0f..%.0f", seed, typist.WPM, mean, base, base*1.4)
		}

		if skewness < 0.8 {
			t.Errorf("seed %d: skewness %.2f, want right-skewed", seed, skewness)
		}

		// Plain letter to letter inside words: the core rhythm, without pauses or shifts.
		inner := milliseconds(gaps, func(step gap) bool {
			return unicode.IsLower(step.previous) && unicode.IsLower(step.key)
		})

		innerMean, innerDeviation, innerSkewness := stats(inner)
		if variation := innerDeviation / innerMean; variation < 0.3 || variation > 0.7 {
			t.Errorf("seed %d: letter-to-letter CV %.2f, want 0.3..0.7", seed, variation)
		}

		if innerSkewness <= 0 {
			t.Errorf("seed %d: letter-to-letter skewness %.2f, want > 0", seed, innerSkewness)
		}

		if variation := deviation / mean; variation < 0.3 {
			t.Errorf("seed %d: overall CV %.2f, too even", seed, variation)
		}
	}
}

func TestHoldTimes(t *testing.T) {
	t.Parallel()

	typist := seeded(7)

	var holds []float64
	for _, r := range strings.Repeat("the quick brown fox ", 100) {
		holds = append(holds, float64(typist.Next(r).Hold)/float64(time.Millisecond))
	}

	mean, deviation, skewness := stats(holds)
	if mean < 70 || mean > 100 || deviation < 10 || skewness <= 0 {
		t.Errorf("hold mean %.0f sd %.0f skew %.2f, want ~85 ms, spread, right-skewed", mean, deviation, skewness)
	}
}

func TestConsecutiveNotConstant(t *testing.T) {
	t.Parallel()

	intervals := milliseconds(run(seeded(3), prose), nil)
	same, totalStep := 0, 0.0

	for i := 1; i < len(intervals); i++ {
		if intervals[i] == intervals[i-1] {
			same++
		}

		totalStep += math.Abs(intervals[i] - intervals[i-1])
	}

	mean, _, _ := stats(intervals)
	if same > 0 || totalStep/float64(len(intervals)-1) < 0.25*mean {
		t.Errorf("%d repeated intervals, mean step %.0f ms against mean %.0f ms", same, totalStep/float64(len(intervals)-1), mean)
	}
}

func TestSessionsDiffer(t *testing.T) {
	t.Parallel()

	first, second := seeded(11), seeded(12)
	if first.WPM == second.WPM {
		t.Fatal("two sessions drew the same speed")
	}

	firstGaps, secondGaps := run(first, prose), run(second, prose)
	differ := 0

	for i := range firstGaps {
		if firstGaps[i].interval != secondGaps[i].interval {
			differ++
		}
	}

	if differ < len(firstGaps)*9/10 {
		t.Errorf("only %d of %d intervals differ between sessions", differ, len(firstGaps))
	}

	firstMean, _, _ := stats(milliseconds(firstGaps, nil))

	secondMean, _, _ := stats(milliseconds(secondGaps, nil))
	if math.Abs(firstMean-secondMean) < 1 {
		t.Errorf("session means %.1f and %.1f ms", firstMean, secondMean)
	}
}

func TestSameSeedSameSequence(t *testing.T) {
	t.Parallel()

	first, second := seeded(42), seeded(42)
	for _, r := range prose {
		if firstKey, secondKey := first.Next(r), second.Next(r); firstKey != secondKey {
			t.Fatalf("%q: %+v vs %+v", r, firstKey, secondKey)
		}
	}
}

func TestPunctuationAndCapitalsSlower(t *testing.T) {
	t.Parallel()

	typist := seeded(5)

	var gaps []gap
	for range 20 {
		gaps = append(gaps, run(typist, prose)...)
	}

	letters := func(step gap) bool { return unicode.IsLower(step.previous) && unicode.IsLower(step.key) }
	plain, _, _ := stats(milliseconds(gaps, letters))
	afterPunctuation, _, _ := stats(milliseconds(gaps, func(step gap) bool { return unicode.IsPunct(step.previous) }))
	capital, _, _ := stats(milliseconds(gaps, func(step gap) bool { return unicode.IsUpper(step.key) }))
	wordStart, _, _ := stats(milliseconds(gaps, func(step gap) bool { return step.previous == ' ' && unicode.IsLower(step.key) }))

	if afterPunctuation < plain*1.3 {
		t.Errorf("after punctuation %.0f ms, letters %.0f ms", afterPunctuation, plain)
	}

	if capital < plain*1.3 {
		t.Errorf("capitals %.0f ms, letters %.0f ms", capital, plain)
	}

	if wordStart < plain*1.15 {
		t.Errorf("word start %.0f ms, letters %.0f ms", wordStart, plain)
	}

	pairs, _, _ := stats(milliseconds(gaps, func(step gap) bool { return letters(step) && digraphs[string([]rune{step.previous, step.key})] }))
	if pairs >= plain {
		t.Errorf("common pairs %.0f ms, all letters %.0f ms", pairs, plain)
	}
}

func TestWarmUpAndTiring(t *testing.T) {
	t.Parallel()
	// Mean over many sessions of the first keys of a field against keys well into it.
	var early, middle, late []float64

	for seed := uint64(100); seed < 400; seed++ {
		typist := seeded(seed)
		base := 60000 / (typist.WPM * 5)
		text := strings.Repeat("lorem ipsum dolor sit amet ", 60)
		gaps := run(typist, text)

		relative := func(step gap) float64 { return float64(step.interval) / float64(time.Millisecond) / base }
		for i, step := range gaps {
			switch {
			case i < 10:
				early = append(early, relative(step))
			case i >= 100 && i < 300:
				middle = append(middle, relative(step))
			case i >= len(gaps)-200:
				late = append(late, relative(step))
			}
		}
	}

	earlyMean, _, _ := stats(early)
	middleMean, _, _ := stats(middle)

	lateMean, _, _ := stats(late)
	if earlyMean <= middleMean || lateMean <= middleMean {
		t.Errorf("relative means: first keys %.3f, middle %.3f, end %.3f; want warm-up and tiring", earlyMean, middleMean, lateMean)
	}
}

// Each step from one key to the next is scaled by what the keys are, before any randomness.
func TestKeyFactor(t *testing.T) {
	t.Parallel()

	style := Default
	for _, test := range []struct {
		previous, key rune
		want          float64
	}{
		{'x', 'q', 1},
		{'a', 'a', style.Repeat},
		{'t', 'h', style.Digraph},
		{'T', 'H', style.Digraph * style.Shifted},
		{' ', 'a', style.WordStart},
		{'\n', 'a', style.WordStart},
		{'.', ' ', style.AfterSentence},
		{'?', '\n', style.AfterSentence * style.Newline},
		{',', ' ', style.AfterPunct},
		{'.', 'a', style.AfterPunct},
		{'a', 'A', style.Shifted},
		{'a', '!', style.Shifted},
		{'a', '1', style.Digit},
		{'a', 'é', style.NonASCII},
		{'a', '\n', style.Newline},
		{'a', '-', style.Symbol},
	} {
		if got := seeded(1).keyFactor(test.previous, test.key); math.Abs(got-test.want) > 1e-12 {
			t.Errorf("keyFactor(%q, %q) = %.4f, want %.4f", test.previous, test.key, got, test.want)
		}
	}
}

// A field's first key comes at once and the next one waits; holds stay in their bounds.
func TestFieldFirstKeyHasNoWait(t *testing.T) {
	t.Parallel()

	typist := seeded(9)
	for range 3 {
		typist.Field()

		if key := typist.Next('a'); key.Before != 0 {
			t.Errorf("first key waits %v", key.Before)
		}

		if key := typist.Next('b'); key.Before < Milliseconds(Default.MinUpMs) || key.Hold < Milliseconds(Default.Hold[0]) || key.Hold > Milliseconds(Default.Hold[1]) {
			t.Errorf("second key %+v", key)
		}
	}

	if typist.Style() != Default {
		t.Errorf("Style() = %+v", typist.Style())
	}
}
