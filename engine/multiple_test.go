package engine

import (
	"math"
	"reflect"
	"testing"
)

func TestIndependentInputs(t *testing.T) {
	e, _ := calEngines(t)
	const post = "버스가 늦네요.\n두 번째 줄입니다."
	for _, mode := range []Mode{Style, Practical} {
		single := e.AnalyzeMode(post, mode)
		if !reflect.DeepEqual(single, e.AnalyzeMany([]string{" ", post, "\n"}, mode)) {
			t.Fatal("single input changed")
		}
		if r := e.AnalyzeMany(nil, mode); r.Size != 0 || len(r.Cands) != 0 {
			t.Fatal("empty input")
		}
		texts := []string{post, "그러게요 ㅎㅎ", "저도 기다려요!"}
		got := e.AnalyzeMany(texts, mode)
		expected := map[string]float64{}
		length := 0
		for _, s := range texts {
			r := e.AnalyzeMode(s, mode)
			length += r.Size
			for _, c := range r.Cands {
				expected[c.Name] += math.Log(c.P) / 3
			}
		}
		if got.Documents != 3 || got.Size != length || got.Bin != nil {
			t.Fatal("document boundaries")
		}
		sum := 0.
		for _, v := range expected {
			sum += math.Exp(v)
		}
		for _, c := range got.Cands {
			if math.Abs(c.P-math.Exp(expected[c.Name])/sum) > 1e-12 || c.Example < 1 || c.Example > 3 {
				t.Fatal("pooling", c.Name)
			}
		}
		if got.Confidence.N != len(e.conf[mode].groups[3].rows) || got.Confidence.N > len(e.conf[mode].rows)/3 {
			t.Fatal("wrong calibration size")
		}
		repeated := e.AnalyzeMany([]string{post, post}, mode)
		for i, c := range repeated.Cands {
			if math.Abs(c.P-single.Cands[i].P) > 1e-12 {
				t.Fatal("repeated prior")
			}
		}
	}
}

func TestGroupTrialsKeepAuthorsSeparate(t *testing.T) {
	rows := map[int][]trial{}
	a := documentScore{[]float64{-1, -2}, 4}
	b := documentScore{[]float64{-2, -1}, 7}
	groupTrials(rows, [][]documentScore{{a, a, a}, {b, b, b, b}})
	if len(rows[2]) != 3 || len(rows[3]) != 2 || len(rows[4]) != 1 {
		t.Fatal(rows)
	}
	for k, rs := range rows {
		for _, r := range rs {
			if !r.correct || (r.size != 4*k && r.size != 7*k) {
				t.Fatal("mixed authors")
			}
		}
	}
}
