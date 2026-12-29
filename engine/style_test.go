package engine

import (
	"math"
	"reflect"
	"sync"
	"testing"
)

func TestModes(t *testing.T) {
	c := &Corpus{}
	for i, n := range []int{3, 6, 15} {
		p := Person{Name: []string{"A", "B", "C"}[i]}
		for range n {
			p.Texts = append(p.Texts, Text{Body: "오늘은 눈이 올 것 같아요."})
		}
		c.People = append(c.People, p)
	}
	e, err := Build(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	const input = "오늘은 비가 올 것 같아요."
	base := e.Analyze(input)
	if base.Mode != Style || !reflect.DeepEqual(base, e.AnalyzeMode(input, Style)) {
		t.Fatal("default mode")
	}
	real := e.AnalyzeMode(input, Practical)
	if real.Outside != base.Outside || real.Mode != Practical {
		t.Fatal("outside or mode")
	}
	odds := func(r *Result) float64 {
		p := map[string]float64{}
		sum := 0.
		for _, c := range r.Cands {
			sum += c.P
			p[c.Name] = c.P
		}
		if math.Abs(sum-1) > 1e-12 {
			t.Fatal("probability sum", sum)
		}
		return p["C"] / p["A"]
	}
	if got := odds(real) / odds(base); math.Abs(got-math.Pow(20./8, practicalFit.frequency)) > 1e-9 {
		t.Fatal("frequency adjustment", got)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			want := base
			if i%2 == 1 {
				want = real
			}
			if !reflect.DeepEqual(want, e.AnalyzeMode(input, want.Mode)) {
				t.Error("concurrent mode switch")
			}
		})
	}
	wg.Wait()
}

func TestRepeatedExpressionThreads(t *testing.T) {
	ts, issues := ParseFile("=====\n@thread_id: 42\n구름사다리\n=====\n@thread_id: 42\n구름사다리", "")
	if len(ts) != 2 || ts[0].Body != "구름사다리" || ts[0].Meta["thread_id"] != "42" {
		t.Fatal(ts, issues)
	}
	c := &Corpus{People: []Person{{Name: "a", Texts: ts}, {Name: "b", Texts: []Text{{Body: "파란 하늘"}}}}}
	score := func() float64 {
		v, _ := buildStyle(c).scores("구름사다리", []float64{.5, .5}, Style)
		return v[0]
	}
	same := score()
	ts[1].Meta["thread_id"] = "43"
	if score() <= same {
		t.Fatal("independent repetition not counted")
	}
}

func TestKeyboardPatterns(t *testing.T) {
	if keySequence("한글") != "gksrmf" {
		t.Fatal("keyboard conversion")
	}
	b := newKeyboardIndex([]Text{{Body: "한글 한글 한글 한글"}})
	if b.pattern("한그") != "dropf" || b.pattern("한글") != "" {
		t.Fatal("keyboard deletion")
	}
}
