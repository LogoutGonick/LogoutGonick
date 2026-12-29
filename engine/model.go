package engine

import (
	"hash/fnv"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// ---- 특징 추출 ----

// 특징 묶음. 묶음마다 별도의 확률 모형을 두고, 마지막에 가중치를 달리해 합친다.
const (
	gC1 = iota // 글자 1~4개 연속
	gC2
	gC3
	gC4
	gM2 // 내용어를 지운 뼈대 2~5개 연속
	gM3
	gM4
	gM5
	gJ3 // 자모 3~5개 연속
	gJ4
	gJ5
	gW  // 어절
	gS  // 어절 끝 두 글자
	gH0 // 습관 변수(영역별)
	gH1
	gH2
	gH3
	gH4
	nGroup
)

type occ struct {
	id  int32
	cnt float32
}

type doc struct {
	author int
	size   int // 글자 수
	f      [nGroup][]occ
	hvar   [nGroup][]int32 // 습관 묶음에서 각 occ 의 변수 번호
}

type vocab struct {
	mu    sync.Mutex
	ids   map[uint64]int32
	group []uint8
	// 습관만 이름을 보관한다.
	habit map[int32]habitObs
	word  map[int32]string
	vars  map[string]int32
}

func newVocab() *vocab {
	return &vocab{ids: map[uint64]int32{}, habit: map[int32]habitObs{}, word: map[int32]string{}, vars: map[string]int32{}}
}

func hashKey(g int, s string) uint64 {
	h := fnv.New64a()
	h.Write([]byte{byte(g)})
	h.Write([]byte(s))
	return h.Sum64()
}

type rawDoc struct {
	size int
	f    [nGroup]map[string]float32
	h    []habitObs
}

func extractRaw(text string) *rawDoc {
	rs := []rune(text)
	d := &rawDoc{size: len(rs)}
	for g := range d.f {
		d.f[g] = map[string]float32{}
	}
	pad := make([]rune, 0, len(rs)+2)
	pad = append(pad, '\x02')
	pad = append(pad, rs...)
	pad = append(pad, '\x03')
	grams := func(rs []rune, n, g int) {
		for i := 0; i+n <= len(rs); i++ {
			d.f[g][string(rs[i:i+n])]++
		}
	}
	for n := 1; n <= 4; n++ {
		grams(pad, n, gC1+n-1)
	}
	m := mask(pad)
	for n := 2; n <= 5; n++ {
		grams(m, n, gM2+n-2)
	}
	j := toJamo(pad)
	for n := 3; n <= 5; n++ {
		grams(j, n, gJ3+n-3)
	}
	for _, w := range strings.Fields(text) {
		d.f[gW][w]++
		r := []rune(w)
		if len(r) >= 3 {
			d.f[gS][string(r[len(r)-2:])]++
		}
	}
	d.h = extractHabits(rs)
	return d
}

func (v *vocab) index(r *rawDoc, author int, grow bool) *doc {
	d := &doc{author: author, size: r.size}
	get := func(g int, s string) (int32, bool) {
		k := hashKey(g, s)
		id, ok := v.ids[k]
		if !ok {
			if !grow {
				return -1, false
			}
			id = int32(len(v.group))
			v.ids[k] = id
			v.group = append(v.group, uint8(g))
		}
		return id, true
	}
	for g := 0; g < gH0; g++ {
		keys := make([]string, 0, len(r.f[g]))
		for s := range r.f[g] {
			keys = append(keys, s)
		}
		sort.Strings(keys) // 결과가 실행할 때마다 같도록
		for _, s := range keys {
			id, ok := get(g, s)
			if ok {
				if g == gW && grow {
					v.word[id] = s
				}
				d.f[g] = append(d.f[g], occ{id, r.f[g][s]})
			}
		}
	}
	type kv struct {
		o habitObs
		n float32
	}
	m := map[habitObs]int{}
	var list []kv
	for _, o := range r.h {
		if i, ok := m[o]; ok {
			list[i].n++
		} else {
			m[o] = len(list)
			list = append(list, kv{o, 1})
		}
	}
	for _, x := range list {
		g := gH0 + int(x.o.area)
		id, ok := get(g, x.o.name+"\x00"+x.o.val)
		if !ok {
			continue
		}
		vr, ok := v.vars[x.o.name]
		if !ok {
			if !grow {
				continue
			}
			vr = int32(len(v.vars))
			v.vars[x.o.name] = vr
		}
		if grow {
			v.habit[id] = x.o
		}
		d.f[g] = append(d.f[g], occ{id, x.n})
		d.hvar[g] = append(d.hvar[g], vr)
	}
	return d
}

// ---- 학습 ----

type params struct {
	mu    [nGroup]float64 // 배경 확률 쪽으로 당기는 세기
	svmC  float64
	svmGW [nGroup]float64
}

var minDF = float32(2)

var defParams = params{
	mu:    [nGroup]float64{200, 500, 800, 800, 400, 600, 800, 800, 400, 400, 400, 300, 200, 4, 4, 4, 4, 4},
	svmC:  1,
	svmGW: [nGroup]float64{1.5, 1, 1, 0.7, 1, 1, 0.7, 0.5, 0.5, 0.5, 0, 1, 1, 1.6, 1.3, 1, 1, 1},
}

// model 은 작성자 A명의 통계다.
type model struct {
	length []lengthStats
	p      params
	A      int
	nf     int
	post   [][]acnt  // [특징] 그 특징을 쓴 작성자와 횟수
	bg     []float64 // 작성자를 동등하게 본 배경 확률
	tot    [][nGroup]float64
	vtot   [][]float64 // [작성자][습관 변수]
	idf    []float32
	cid    []int32     // 특징 번호 → SVM 압축 번호(-1 이면 안 씀)
	w      [][]float32 // SVM 가중치 [작성자][압축 번호]
	bias   []float32
}

type acnt struct {
	a int32
	c float32
}

func damp(c float32) float64 {
	if c <= 1 {
		return float64(c)
	}
	return math.Sqrt(float64(c))
}

func train(v *vocab, docs []*doc, A int, p params, withSVM bool) *model {
	nf := len(v.group)
	m := &model{p: p, A: A, nf: nf}
	m.length = make([]lengthStats, A)
	m.post = make([][]acnt, nf)
	m.tot = make([][nGroup]float64, A)
	m.vtot = make([][]float64, A)
	for a := range m.vtot {
		m.vtot[a] = make([]float64, len(v.vars))
	}
	df := make([]float32, nf)
	varOf := make([]int32, nf)
	for _, d := range docs {
		m.length[d.author].total++
		if b := shortBin(d.size); b >= 0 {
			m.length[d.author].bins[b]++
		}
		for g := range d.f {
			for i, o := range d.f[g] {
				c := damp(o.cnt)
				m.addCount(o.id, d.author, float32(c))
				m.tot[d.author][g] += c
				df[o.id]++
				if g >= gH0 {
					m.vtot[d.author][d.hvar[g][i]] += c
					varOf[o.id] = d.hvar[g][i]
				}
			}
		}
	}
	// 배경: 자료가 많은 사람에게 끌려가지 않도록 작성자별 비율의 평균과 전체 합계를 섞는다.
	m.bg = make([]float64, nf)
	var gN [nGroup]float64
	for _, g := range v.group {
		gN[g]++
	}
	vN := make([]float64, len(v.vars))
	vS := make([]float64, len(v.vars))
	for id, g := range v.group {
		if g >= gH0 && df[id] > 0 {
			vN[varOf[id]]++
		}
	}
	for id, ps := range m.post {
		g := v.group[id]
		for _, pc := range ps {
			if g >= gH0 {
				m.bg[id] += float64(pc.c) / (m.vtot[pc.a][varOf[id]] + 5)
			} else {
				m.bg[id] += float64(pc.c) / (m.tot[pc.a][g] + 200)
			}
		}
	}
	for id, g := range v.group {
		if g >= gH0 && df[id] > 0 {
			vS[varOf[id]] += m.bg[id]
		}
	}
	for id, g := range v.group {
		if df[id] == 0 { // 학습 자료에 없던 특징은 채점에서 뺀다
			m.bg[id] = 0
			continue
		}
		if g >= gH0 {
			if df[id] > 0 {
				vr := varOf[id]
				m.bg[id] = (m.bg[id] + 0.05) / (vS[vr] + 0.05*(vN[vr]+1))
			}
		} else {
			m.bg[id] = (m.bg[id] + 0.1/(gN[g]+1)) / (float64(A) + 0.1)
		}
	}
	if withSVM {
		m.trainSVM(v, docs, df)
	}
	return m
}

func (m *model) addCount(id int32, a int, c float32) {
	ps := m.post[id]
	for i := len(ps) - 1; i >= 0; i-- {
		if int(ps[i].a) == a {
			ps[i].c += c
			return
		}
	}
	m.post[id] = append(ps, acnt{int32(a), c})
}

func (m *model) count(id int32, a int) float64 {
	for _, pc := range m.post[id] {
		if int(pc.a) == a {
			return float64(pc.c)
		}
	}
	return 0
}

// scoreGroups 는 묶음별 로그 가능도비(배경 대비)를 작성자마다 구한다.
func (m *model) scoreGroups(d *doc, out [][]float64) {
	m.scoreLength(d, out)
	base := make([]float64, m.A)
	for g := range d.f {
		mu := m.p.mu[g]
		if g < gH0 {
			for a := range base {
				base[a] = math.Log(mu / (m.tot[a][g] + mu))
			}
		}
		for i, o := range d.f[g] {
			if int(o.id) >= m.nf || m.bg[o.id] == 0 {
				continue
			}
			bg := m.bg[o.id]
			c := damp(o.cnt)
			for a := range base {
				if g >= gH0 {
					out[a][g] += c * math.Log(mu/(m.vtot[a][d.hvar[g][i]]+mu))
				} else {
					out[a][g] += c * base[a]
				}
			}
			for _, pc := range m.post[o.id] {
				out[pc.a][g] += c * math.Log(1+float64(pc.c)/(mu*bg))
			}
		}
	}
}

// ---- 선형 분류기 (L2-SVM, 이중 좌표 하강) ----

type sv struct {
	id []int32
	x  []float32
}

func (m *model) vec(d *doc) sv {
	var s sv
	tot := 0.0
	for g := range d.f {
		gw := m.p.svmGW[g]
		if gw == 0 {
			continue
		}
		st, ss := len(s.x), 0.0
		for _, o := range d.f[g] {
			if int(o.id) >= m.nf || m.cid[o.id] < 0 {
				continue
			}
			x := (1 + math.Log(float64(o.cnt))) * float64(m.idf[o.id])
			s.id = append(s.id, m.cid[o.id])
			s.x = append(s.x, float32(x))
			ss += x * x
		}
		if ss > 0 {
			k := gw / math.Sqrt(ss)
			for i := st; i < len(s.x); i++ {
				s.x[i] *= float32(k)
			}
			tot += gw * gw
		}
	}
	if tot > 0 {
		k := float32(1 / math.Sqrt(tot))
		for i := range s.x {
			s.x[i] *= k
		}
	}
	return s
}

func (m *model) trainSVM(v *vocab, docs []*doc, df []float32) {
	m.idf = make([]float32, m.nf)
	N := float64(len(docs))
	m.cid = make([]int32, m.nf)
	nc := 0
	for i, f := range df {
		m.cid[i] = -1
		if f >= minDF { // 한 번만 나온 특징은 일반화되지 않는다
			m.cid[i] = int32(nc)
			nc++
			m.idf[i] = float32(math.Log((1+N)/(1+float64(f))) + 1)
		}
	}
	xs := make([]sv, len(docs))
	nA := make([]float64, m.A)
	parallel(len(docs), func(i int) { xs[i] = m.vec(docs[i]) })
	for _, d := range docs {
		nA[d.author]++
	}
	m.w = make([][]float32, m.A)
	m.bias = make([]float32, m.A)
	parallel(m.A, func(a int) {
		w := make([]float32, nc)
		b := float32(0)
		al := make([]float64, len(docs))
		if nA[a] == 0 {
			m.w[a] = w
			return
		}
		cp := m.p.svmC * math.Sqrt(N/(2*nA[a]))
		cn := m.p.svmC
		rng := uint64(12345 + a)
		order := make([]int, len(docs))
		for i := range order {
			order[i] = i
		}
		prev := math.Inf(1)
		for ep := 0; ep < 25; ep++ {
			maxPG := 0.0
			kept := 0
			for i := len(order) - 1; i > 0; i-- {
				rng = rng*6364136223846793005 + 1442695040888963407
				j := int((rng >> 33) % uint64(i+1))
				order[i], order[j] = order[j], order[i]
			}
			for _, i := range order {
				x := &xs[i]
				y, C := -1.0, cn
				if docs[i].author == a {
					y, C = 1, cp
				}
				var dot float32
				for k, id := range x.id {
					dot += w[id] * x.x[k]
				}
				D := 1 / (2 * C)
				G := y*float64(dot+b) - 1 + D*al[i]
				pg := G
				if al[i] == 0 && G > 0 {
					if G > prev { // 이미 확실히 갈린 글은 다음 바퀴부터 건너뛴다
						continue
					}
					pg = 0
				}
				order[kept] = i
				kept++
				if math.Abs(pg) > maxPG {
					maxPG = math.Abs(pg)
				}
				if pg == 0 {
					continue
				}
				na := math.Max(al[i]-G/(2+D), 0)
				dl := float32((na - al[i]) * y)
				al[i] = na
				for k, id := range x.id {
					w[id] += dl * x.x[k]
				}
				b += dl
			}
			order = order[:kept]
			if maxPG < 0.1 {
				break
			}
			prev = maxPG
		}
		m.w[a], m.bias[a] = w, b
	})
}

func (m *model) scoreSVM(d *doc, out []float64) {
	x := m.vec(d)
	for a := range out {
		s := m.bias[a]
		w := m.w[a]
		for k, id := range x.id {
			s += w[id] * x.x[k]
		}
		out[a] = float64(s)
	}
}

func parallel(n int, f func(int)) {
	w := runtime.GOMAXPROCS(0)
	if w > n {
		w = n
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	next := 0
	for k := 0; k < w; k++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				i := next
				next++
				mu.Unlock()
				if i >= n {
					return
				}
				f(i)
			}
		}()
	}
	wg.Wait()
}

type lengthStats struct {
	bins  [4]float64
	total float64
}

// 긴 입력은 짧은 글 여러 편을 합쳤을 수 있다. 짧은 입력에서만
// 평소 한 편을 이 정도 분량으로 마치는 비율을 말투 점수에 반영한다.
func shortBin(n int) int {
	switch {
	case n <= 10:
		return 0
	case n <= 15:
		return 1
	case n <= 20:
		return 2
	case n <= 30:
		return 3
	default:
		return -1
	}
}

func (m *model) scoreLength(d *doc, out [][]float64) {
	b := shortBin(d.size)
	if b < 0 {
		return
	}
	// 짧은 글 네 구간과 30자 초과 구간에 한 건씩 더해 배경 비율을 구한다.
	hits, total := 1.0, 5.0
	for _, h := range m.length {
		hits += h.bins[b]
		total += h.total
	}
	bg := hits / total
	const prior = 4
	for a, h := range m.length {
		p := (h.bins[b] + prior*bg) / (h.total + prior)
		out[a][gH3] += math.Log(p / bg)
	}
}
