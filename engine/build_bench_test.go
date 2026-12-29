package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"testing"
	"time"
)

// 실제 사용과 같은 경로(Build → Analyze)로 정확도·확률의 정직함·명단 밖 판정을 잰다.
func TestBuildBench(t *testing.T) {
	f := os.Getenv("NSMC")
	if f == "" {
		t.Skip()
	}
	b, _ := os.ReadFile(f)
	T := map[string][]string{}
	json.Unmarshal(b, &T)
	var names []string
	for k := range T {
		names = append(names, k)
	}
	sort.Strings(names)
	var tst []string
	for i, n := range names {
		if i%2 == 1 {
			tst = append(tst, n)
		}
	}
	var n, k, reps int
	fmt.Sscanf(os.Getenv("SC"), "%d,%d,%d", &n, &k, &reps)
	if s := os.Getenv("AD"); s != "" {
		fmt.Sscanf(s, "%g", &adaptStrength)
	}
	M := 1 // 질문 글 하나에 이어 붙일 평 수
	if s := os.Getenv("M"); s != "" {
		fmt.Sscanf(s, "%d", &M)
	}
	R := rand.New(rand.NewSource(99))
	var acc, ll, self, tot, top3 float64
	var bin [10][3]float64
	var pos, neg []float64
	t0 := time.Now()
	for r := 0; r < reps; r++ {
		c := &Corpus{}
		var qs []struct {
			a string
			s string
		}
		pm := R.Perm(len(tst))
		for _, i := range pm[:n] {
			L := T[tst[i]]
			ix := R.Perm(len(L))
			p := Person{Name: tst[i]}
			for _, j := range ix[:k] {
				p.Texts = append(p.Texts, Text{Body: Normalize(L[j])})
			}
			for q := k; q+M <= min(len(ix), k+20*M); q += M {
				x := ""
				for _, j := range ix[q : q+M] {
					x += L[j] + " "
				}
				qs = append(qs, struct{ a, s string }{tst[i], x})
			}
			c.People = append(c.People, p)
		}
		e, err := Build(c, nil)
		if err != nil {
			t.Fatal(err)
		}
		self += e.Self.Acc
		for _, q := range qs {
			res := e.Analyze(q.s)
			tot++
			for i, cd := range res.Cands {
				if cd.Name == q.a {
					if i == 0 {
						acc++
					}
					if i < 3 {
						top3++
					}
					ll -= math.Log(cd.P)
				}
			}
			tp := res.Cands[0]
			bi := int(math.Min(tp.P*10, 9))
			bin[bi][0]++
			bin[bi][1] += tp.P
			if tp.Name == q.a {
				bin[bi][2]++
			}
			neg = append(neg, res.Outside)
		}
		for _, i := range pm[n:min(n+20, len(pm))] {
			L := T[tst[i]]
			for q := 0; q < 10 && (q+1)*M <= len(L); q++ {
				x := ""
				for _, s := range L[q*M : (q+1)*M] {
					x += s + " "
				}
				pos = append(pos, e.Analyze(x).Outside)
			}
		}
	}
	auc, cnt := 0.0, 0.0
	for i := 0; i < len(pos); i += 3 {
		for j := 0; j < len(neg); j += 3 {
			cnt++
			if pos[i] > neg[j] {
				auc++
			} else if pos[i] == neg[j] {
				auc += .5
			}
		}
	}
	mp, mn := 0.0, 0.0
	for _, x := range pos {
		mp += x / float64(len(pos))
	}
	for _, x := range neg {
		mn += x / float64(len(neg))
	}
	fmt.Printf("RESULT n=%d k=%d M=%d ad=%g acc %.3f top3 %.3f ll %.3f selfacc %.3f | openAUC %.3f out/in mean %.2f/%.2f | %.1fs\n", n, k, M, adaptStrength, acc/tot, top3/tot, ll/tot, self/float64(reps), auc/cnt, mp, mn, time.Since(t0).Seconds())
	for i := range bin {
		if bin[i][0] > 0 {
			fmt.Printf(" [%.2f→%.2f n%d]", bin[i][1]/bin[i][0], bin[i][2]/bin[i][0], int(bin[i][0]))
		}
	}
	fmt.Println()
}
