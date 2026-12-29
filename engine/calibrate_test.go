package engine

import (
	"encoding/json"
	"math/rand"
	"os"
	"sort"
	"strings"
	"testing"
)

// NSMC를 지정하고 -run TestOutsideFit -v 로 보정 계수를 다시 구한다.
func TestOutsideFit(t *testing.T) {
	file := os.Getenv("NSMC")
	if file == "" {
		t.Skip()
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var data map[string][]string
	if err = json.Unmarshal(b, &data); err != nil {
		t.Fatal(err)
	}
	var names []string
	for name := range data {
		names = append(names, name)
	}
	sort.Strings(names)
	var dev []string
	for i := 0; i < len(names); i += 2 {
		dev = append(dev, names[i])
	}
	rng := rand.New(rand.NewSource(381))
	var rows []osample
	for _, sc := range []scen{{4, 10, 1}, {8, 5, 1}, {8, 5, 3}, {8, 10, 1}, {8, 30, 1}, {8, 30, 3}, {10, 30, 5}, {20, 30, 1}} {
		for rep := 0; rep < 12; rep++ {
			if len(dev) < 2*sc.n {
				t.Fatal("짝수 작성자 부족")
			}
			// 앞 n명만 등록하고 뒤 n명은 명단 밖 질문만 만든다.
			ix := rng.Perm(len(dev))
			c := &Corpus{}
			var queries [2][]string
			for i, j := range ix[:2*sc.n] {
				name := dev[j]
				texts := append([]string(nil), data[name]...)
				if len(texts) < sc.k+sc.m {
					t.Fatalf("%s 자료 부족", name)
				}
				rng.Shuffle(len(texts), func(a, b int) { texts[a], texts[b] = texts[b], texts[a] })
				y := i / sc.n
				if y == 0 {
					c.People = append(c.People, mk(name, texts[:sc.k]...))
					texts = texts[sc.k:]
				}
				for q := 0; q < 15 && len(texts) >= sc.m; q++ {
					queries[y] = append(queries[y], strings.Join(texts[:sc.m], " "))
					texts = texts[sc.m:]
				}
			}
			e, err := Build(c, nil)
			if err != nil {
				t.Fatal(err)
			}
			for y, qs := range queries {
				for _, s := range qs {
					r := extractRaw(maskURL(Normalize(s)))
					d := e.v.index(r, -1, false)
					z := logits(e.m.comps(d), e.w)
					rows = append(rows, osample{e.outsideFeatures(r, d, z, softmax(z)), float64(y), 1 / float64(len(qs))})
				}
			}
		}
	}
	t.Logf("%#v", fitOpen(rows, make([]float64, len(rows[0].f)), 0.0001))
}

func TestUnseenHabit(t *testing.T) {
	e, err := Build(&Corpus{People: []Person{mk("갑", "안녕"), mk("을", "그래"), mk("병", "반가워")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	z := []float64{0, 0, 0}
	p := softmax(z)
	score := func(mark string) float64 {
		raw := &rawDoc{size: 2, h: []habitObs{{AreaPunct, "글의 맨 끝", mark}}}
		d := e.v.index(raw, -1, false)
		f := e.outsideFeatures(raw, d, z, p)
		if len(f) != len(outsideWeights) {
			t.Fatal("보정 계수 수가 맞지 않음")
		}
		return dot(f, outsideWeights)
	}
	if !(score("물결표") > score("부호 없음")) {
		t.Fatal("처음 보는 끝 부호가 명단 밖 점수에 반영되지 않음")
	}
}
