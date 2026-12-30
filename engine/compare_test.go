package engine

import (
	"math"
	"reflect"
	"testing"
)

func TestComparePreservesOriginalAndPools(t *testing.T) {
	e, _ := calEngines(t)
	for _, mode := range []Mode{Style, Practical} {
		for _, texts := range [][]string{{"오늘은 회의했음ㅋㅋ"}, {"산책 좀 할까요?", "  ", "빵집 다녀왔어요~"}} {
			orig := e.AnalyzeMany(texts, mode)
			got := e.Compare(texts, mode)
			c := got.Comparison
			if c == nil || !c.Active || got.Confidence == nil || !reflect.DeepEqual(c.Confidence, orig.Confidence) {
				t.Fatal("기존 신뢰도 또는 A 방식 누락")
			}
			if len(c.Ranking) != len(orig.Cands) {
				t.Fatal("기존 후보 누락")
			}
			sum := 0.
			for i, v := range got.Cands {
				sum += v.P
				if v.P < 0 || math.IsNaN(v.P) || i > 0 && v.P > got.Cands[i-1].P {
					t.Fatal("점수 정렬 오류")
				}
				if c.Ranking[i] != (RankEntry{orig.Cands[i].Name, orig.Cands[i].P}) {
					t.Fatal("기존 순위 변경")
				}
			}
			if math.Abs(sum-1) > 1e-9 || got.Outside != orig.Outside {
				t.Fatal("점수 합 또는 명단 밖 변경")
			}
			if !reflect.DeepEqual(got, e.Compare(texts, mode)) {
				t.Fatal("재현성 오류")
			}
			if got.Confidence.Estimate == nil || math.IsNaN(*got.Confidence.Estimate) {
				t.Fatal("보정 실패")
			}
		}
	}
}

func TestCompareInsufficient(t *testing.T) {
	_, e := calEngines(t)
	got := e.Compare([]string{"샘플"}, Style)
	if got.Comparison.Active || got.Cands[0].Name != got.Comparison.Ranking[0].Name {
		t.Fatal("기본 방식 복귀 실패")
	}
	if e.Compare(nil, Style).Comparison != nil {
		t.Fatal("빈 입력")
	}
}

func TestRankMassAndCutoff(t *testing.T) {
	p := []float64{.55, .25, .15, .05}
	q := rankInput{order: []int{0, 1, 2}, features: [][]float64{{-2}, {1}, {3}}}
	got, _ := rerankScores(p, q, []float64{1}, 25)
	if got[3] != p[3] || got[2] <= got[1] || got[0] < got[3] {
		t.Fatal(got)
	}
	if math.Abs(got[0]+got[1]+got[2]-.95) > 1e-10 {
		t.Fatal("상위 점수 합 변경")
	}
}
