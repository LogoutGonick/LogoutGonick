package engine

import (
	"math"
	"slices"
	"testing"
)

func TestLatinPatterns(t *testing.T) {
	if !slices.Equal(latinFeatures("사진ISO400"), latinFeatures("사진ABC123")) {
		t.Fatal("spelling or numeric value leaked into pattern")
	}
	for _, v := range []string{"사진 ISO400", "사진iso400", "사진ISO 400", "사진Iso400"} {
		if slices.Equal(latinFeatures(v), latinFeatures("사진ISO400")) {
			t.Fatal(v)
		}
	}
	if len(latinFeatures(AnalysisText("한글 ISO400 https://youtu.be/abc", true))) != 0 {
		t.Fatal("excluded Latin still scored")
	}
	if newLatinProfile([]Text{{Body: "A1 B2"}}).hits["shapeX0"] != 1 {
		t.Fatal("repeated pattern counted twice")
	}
}

func TestLatinModeWeights(t *testing.T) {
	e := Engine{latin: []latinProfile{
		newLatinProfile([]Text{{Body: "ISO400"}, {Body: "ABC123"}}),
		newLatinProfile([]Text{{Body: "iso 400"}, {Body: "abc 123"}}),
	}}
	for mode, w := range map[Mode]float64{Style: 0.5, Practical: 0.1} {
		scores := make([]float64, 2)
		e.addLatin("한글 400", scores, mode)
		if scores[0] != 0 || scores[1] != 0 {
			t.Fatal(scores)
		}
		e.addLatin("XYZ999", scores, mode)
		if math.Abs(scores[0]-w) > 1e-9 || math.Abs(scores[1]+w) > 1e-9 {
			t.Fatal(mode, scores)
		}
	}
}
