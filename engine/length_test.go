package engine

import "testing"

func TestShortLengthScore(t *testing.T) {
	v := newVocab()
	var docs []*doc
	for i, n := range []int{10, 11, 16, 21, 31} {
		docs = append(docs, &doc{author: i, size: n})
	}
	m := train(v, docs, 6, defParams, false)
	for i, n := range []int{10, 15, 20, 30, 31, 100} {
		out := make([][]float64, m.A)
		for a := range out {
			out[a] = make([]float64, nGroup)
		}
		m.scoreLength(&doc{size: n}, out)
		for a, scores := range out {
			x := scores[gH3]
			switch {
			case a == 5 || n > 30:
				if x != 0 {
					t.Errorf("자료가 없거나 긴 글: %d자 %d번 %g", n, a, x)
				}
			case a == i && x <= 0, a != i && x >= 0:
				t.Errorf("%d자 %d번 %g", n, a, x)
			}
		}
	}
}
