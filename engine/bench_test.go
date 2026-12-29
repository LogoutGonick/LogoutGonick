package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"
	"testing"
)

type scen struct{ n, k, m int }

func genSamples(D map[string][]*rawDoc, T map[string][]string, names []string, sc scen, reps, seed int, p params) []sample {
	R := rand.New(rand.NewSource(int64(seed*1000003 + sc.n*101 + sc.k*7 + sc.m)))
	out := make([][]sample, reps)
	type job struct {
		au  []string
		idx [][]int
	}
	J := make([]job, reps)
	for r := range J {
		pm := R.Perm(len(names))[:sc.n]
		for _, i := range pm {
			J[r].au = append(J[r].au, names[i])
			J[r].idx = append(J[r].idx, R.Perm(len(T[names[i]])))
		}
	}
	parallel(reps, func(r int) {
		v := newVocab()
		var tr []*doc
		for a, nm := range J[r].au {
			for _, i := range J[r].idx[a][:sc.k] {
				tr = append(tr, v.index(D[nm][i], a, true))
			}
		}
		m := train(v, tr, sc.n, p, true)
		for a, nm := range J[r].au {
			rest := J[r].idx[a][sc.k:]
			for q := 0; q < 8 && (q+1)*sc.m <= len(rest); q++ {
				var rd *rawDoc
				if sc.m == 1 {
					rd = D[nm][rest[q]]
				} else {
					var ts []string
					for _, i := range rest[q*sc.m : (q+1)*sc.m] {
						ts = append(ts, T[nm][i])
					}
					rd = extractRaw(strings.Join(ts, " "))
				}
				out[r] = append(out[r], sample{x: m.comps(v.index(rd, a, false)), y: a, w: 1, size: rd.size})
			}
		}
	})
	var all []sample
	for _, o := range out {
		all = append(all, o...)
	}
	return all
}

func evalS(S []sample, w []float64) (acc, ll, top3 float64) {
	for _, s := range S {
		p := softmax(logits(s.x, w))
		rk := 0
		for a := range p {
			if a != s.y && p[a] >= p[s.y] {
				rk++
			}
		}
		if rk == 0 {
			acc++
		}
		if rk < 3 {
			top3++
		}
		ll -= math.Log(math.Max(p[s.y], 1e-12))
	}
	n := float64(len(S))
	return acc / n, ll / n, top3 / n
}

var compNames = []string{"C1", "C2", "C3", "C4", "M2", "M3", "M4", "M5", "J3", "J4", "J5", "W", "S", "Hp", "Hs", "Hsp", "Ht", "Hw", "SVM"}

func TestBench(t *testing.T) {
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
	D := map[string][]*rawDoc{}
	arr := make([][]*rawDoc, len(names))
	parallel(len(names), func(i int) {
		R := rand.New(rand.NewSource(int64(i)))
		L := T[names[i]]
		R.Shuffle(len(L), func(a, b int) { L[a], L[b] = L[b], L[a] })
		if len(L) > 120 {
			L = L[:120]
		}
		T[names[i]] = L
		arr[i] = make([]*rawDoc, len(L))
		for j, s := range L {
			L[j] = Normalize(s)
			arr[i][j] = extractRaw(L[j])
		}
	})
	var dev, tst []string
	for i, n := range names {
		D[n] = arr[i]
		if i%2 == 0 {
			dev = append(dev, n)
		} else {
			tst = append(tst, n)
		}
	}
	p := defParams
	if e := os.Getenv("P"); e != "" {
		// 예: "gw13=2,mu1=80,C=0.5"
		for _, kv := range strings.Split(e, ",") {
			var i int
			var x float64
			if n, _ := fmt.Sscanf(kv, "gw%d=%g", &i, &x); n == 2 {
				p.svmGW[i] = x
			} else if n, _ := fmt.Sscanf(kv, "mu%d=%g", &i, &x); n == 2 {
				p.mu[i] = x
			} else if n, _ := fmt.Sscanf(kv, "df=%g", &x); n == 1 {
				minDF = float32(x)
			} else if n, _ := fmt.Sscanf(kv, "C=%g", &x); n == 1 {
				p.svmC = x
			}
		}
	}
	scs := []scen{{3, 30, 1}, {5, 10, 1}, {5, 30, 1}, {10, 30, 1}, {5, 30, 3}, {10, 30, 3}, {10, 50, 5}, {8, 50, 1}}
	var trS []sample
	for _, s := range scs {
		x := genSamples(D, T, dev, s, 24, 1, p)
		for i := range x {
			x[i].w = 1 / float64(len(x))
		}
		trS = append(trS, x...)
	}
	w := fitStack(trS, make([]float64, nFeat), 0.002, 400)
	for i, n := range compNames {
		fmt.Printf("%s:%.2f/%.2f ", n, w[i], w[nComp+i])
	}
	fmt.Println()
	if out := os.Getenv("WRITE"); out != "" {
		var S []sample
		var sz []int
		for _, x := range trS {
			S = append(S, x)
			sz = append(sz, x.size)
		}
		op := fitOpen(openSamples(S, w, sz), make([]float64, nOpen), 0.001)
		src := fmt.Sprintf("package engine\n\n// 공개 한국어 단문 자료(작성자 120명)로 미리 맞춘 기본값이다. bench_test.go 가 만든다.\n// 실제 자료가 들어오면 자가 시험으로 다시 조정한다.\n\nconst adaptPrior = 20.0\n\nvar defWeights = %#v\n\nvar defOpen = %#v\n", w, op)
		os.WriteFile(out, []byte(src), 0o644)
	}
	if os.Getenv("SHOWW") != "" {
		fmt.Printf("W %#v\n", w)
	}
	for _, s := range []scen{{5, 30, 1}, {10, 30, 1}, {10, 30, 3}, {10, 50, 5}, {5, 10, 1}, {5, 30, 3}} {
		S := genSamples(D, T, tst, s, 40, 2, p)
		a, l, t3 := evalS(S, w)
		fmt.Printf("%v acc %.3f top3 %.3f ll %.3f |", s, a, t3, l)
		for i, n := range compNames {
			if os.Getenv("SHORT") != "" && i < nGroup {
				continue
			}
			o := make([]float64, nFeat)
			o[i] = 1
			a, _, _ := evalS(S, o)
			fmt.Printf(" %s %.2f", n, a)
		}
		fmt.Println()
	}
}
