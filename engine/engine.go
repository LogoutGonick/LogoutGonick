package engine

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
	"unicode/utf8"
)

// Engine 은 한 자료 폴더로 학습을 마친 판별기다.
type Engine struct {
	Names     []string
	Counts    []int
	Chars     []int
	style     *styleIndex
	latin     []latinProfile
	v         *vocab
	m         *model
	w         []float64
	open      []float64
	Self      SelfTest
	advanced  map[Mode]*reranker
	embedding *embedding
	conf      map[Mode]calibration // 모드별 1위 신뢰도 보정. 순위와는 무관하다.
}

// SelfTest 는 가진 자료의 일부를 숨기고 스스로 맞혀 본 결과다.
type SelfTest struct {
	N       int          `json:"n"`
	Acc     float64      `json:"acc"`
	Top3    float64      `json:"top3"`
	Chance  float64      `json:"chance"`
	Bins    []LengthBin  `json:"bins"`
	Persons []PersonTest `json:"persons"`
}

// LengthBin 은 글 길이별 정확도다.
type LengthBin struct {
	Label string  `json:"label"`
	Max   int     `json:"max"`
	N     int     `json:"n"`
	Acc   float64 `json:"acc"`
}

// PersonTest 는 인물별 정확도와 가장 자주 헷갈리는 상대다.
type PersonTest struct {
	N        int     `json:"n"`
	Acc      float64 `json:"acc"`
	Confused string  `json:"confused"`
}

type item struct {
	author int
	full   *doc
	parts  []*doc // 학습용 조각(짧은 글이면 full 하나)
	cut    *doc   // 발췌 시험용
}

const pieceMax = 400

// 자가 시험에 쓰는 글 수의 상한
const maxQuiz = 2500

// pieces 는 긴 글을 줄·문장 경계에서 나눈다. 짧은 글로 맞히는 상황과 학습 조건을 비슷하게 한다.
func pieces(s string) []string {
	if utf8.RuneCountInString(s) <= pieceMax {
		return []string{s}
	}
	rs := []rune(s)
	var out []string
	for len(rs) > pieceMax {
		cut := 0
		for i := pieceMax - 1; i > pieceMax/2; i-- {
			if rs[i] == '\n' {
				cut = i
				break
			}
			if cut == 0 && rs[i] == ' ' && isTailRune(rs[i-1]) {
				cut = i
			}
		}
		if cut == 0 {
			for i := pieceMax - 1; i > pieceMax/2; i-- {
				if rs[i] == ' ' {
					cut = i
					break
				}
			}
		}
		if cut == 0 {
			cut = pieceMax - 1
		}
		if t := strings.Trim(string(rs[:cut+1]), "\n "); t != "" {
			out = append(out, t)
		}
		rs = rs[cut+1:]
	}
	if t := strings.Trim(string(rs), "\n "); utf8.RuneCountInString(t) >= 40 {
		out = append(out, t)
	}
	return out
}

// excerpt 는 긴 글에서 연속된 문장 한두 개를 잘라 낸다.
func excerpt(s string, r *rand.Rand) string {
	rs := []rune(s)
	if len(rs) < 70 {
		return ""
	}
	var cuts []int
	cuts = append(cuts, 0)
	for i := 1; i < len(rs); i++ {
		if rs[i-1] == '\n' && rs[i] != '\n' || (rs[i] != ' ' && rs[i-1] == ' ' && i > 1 && isTailRune(rs[i-2])) {
			cuts = append(cuts, i)
		}
	}
	if len(cuts) < 3 {
		return ""
	}
	a := r.Intn(len(cuts) - 1)
	b := a + 1
	for b < len(cuts)-1 && cuts[b]-cuts[a] < 25 {
		b++
	}
	return strings.Trim(string(rs[cuts[a]:cuts[b]]), "\n ")
}

// Build 는 자료로 판별기를 만들고, 두 모드의 1위 신뢰도를 보정한다.
// progress 는 nil 이어도 된다.
func Build(c *Corpus, progress func(string)) (*Engine, error) {
	e, err := buildRanker(c, progress)
	if err != nil {
		return nil, err
	}
	e.conf = calibrateWithRank(c, progress, e)
	return e, nil
}

// buildRanker 는 순위와 명단 밖 확률을 내는 판별기만 만든다(신뢰도 보정 제외).
// 보정할 때 묶음을 뺀 자료로 이 판별기를 다시 만든다.
func buildRanker(c *Corpus, progress func(string)) (*Engine, error) {
	if progress == nil {
		progress = func(string) {}
	}
	e := &Engine{v: newVocab()}
	type src struct {
		a int
		s string
	}
	var srcs []src
	for _, p := range c.People {
		if len(p.Texts) == 0 {
			continue
		}
		a := len(e.Names)
		e.latin = append(e.latin, newLatinProfile(p.Texts))
		e.Names = append(e.Names, p.Name)
		e.Counts = append(e.Counts, len(p.Texts))
		n := 0
		for _, t := range p.Texts {
			srcs = append(srcs, src{a, maskURL(t.Body)})
			n += utf8.RuneCountInString(t.Body)
		}
		e.Chars = append(e.Chars, n)
	}
	A := len(e.Names)
	if A < 2 {
		return nil, fmt.Errorf("인물이 두 명 이상 있어야 비교할 수 있습니다 (현재 %d명)", A)
	}
	progress(fmt.Sprintf("글 %d건의 문체를 뜯어보는 중", len(srcs)))
	items := make([]item, len(srcs))
	const batch = 256
	type rawItem struct {
		full, cut *rawDoc
		parts     []*rawDoc
	}
	for st := 0; st < len(srcs); st += batch {
		en := min(st+batch, len(srcs))
		raws := make([]rawItem, en-st)
		parallel(en-st, func(i int) {
			s := srcs[st+i].s
			ri := rawItem{full: extractRaw(s)}
			if ps := pieces(s); len(ps) > 1 {
				for _, p := range ps {
					ri.parts = append(ri.parts, extractRaw(p))
				}
			}
			if x := excerpt(s, rand.New(rand.NewSource(int64(st+i)))); x != "" {
				ri.cut = extractRaw(x)
			}
			raws[i] = ri
		})
		for i, ri := range raws {
			a := srcs[st+i].a
			it := item{author: a, full: e.v.index(ri.full, a, true)}
			for _, p := range ri.parts {
				it.parts = append(it.parts, e.v.index(p, a, true))
			}
			if it.parts == nil {
				it.parts = []*doc{it.full}
			}
			if ri.cut != nil {
				it.cut = e.v.index(ri.cut, a, true)
			}
			items[st+i] = it
		}
	}
	e.crossValidate(items, progress)
	progress("전체 자료로 마무리 학습 중")
	var all []*doc
	for _, it := range items {
		all = append(all, it.parts...)
	}
	e.m = train(e.v, all, A, defParams, true)
	progress("본문 유사도와 반복 표현을 색인하는 중")
	e.style = buildStyle(c)
	return e, nil
}

func (m *model) itemComps(it *item) [][]float64 { return m.compsParts(it.full, it.parts) }

func (e *Engine) crossValidate(items []item, progress func(string)) {
	A := len(e.Names)
	K := 5
	if len(items) > 4000 {
		K = 3
	}
	fold := make([]int, len(items))
	R := rand.New(rand.NewSource(7))
	seen := make([]int, A)
	off := R.Perm(A)
	quiz := make([]bool, len(items)) // 시험 문제로 쓸 글. 자료가 아주 많으면 인물마다 고르게 추린다.
	perPerson := max(10, maxQuiz/A)
	for _, i := range R.Perm(len(items)) {
		a := items[i].author
		fold[i] = (seen[a] + off[a]) % K
		quiz[i] = seen[a] < perPerson && e.Counts[a] > 1
		seen[a]++
	}
	var S []sample
	var sf []int // 표본의 폴드
	var sz []int
	per := make([]float64, A)
	for k := 0; k < K; k++ {
		progress(fmt.Sprintf("스스로 시험 보는 중 (%d/%d)", k+1, K))
		var tr []*doc
		var te []int
		for i := range items {
			if fold[i] == k {
				if quiz[i] {
					te = append(te, i)
				}
			} else {
				tr = append(tr, items[i].parts...)
			}
		}
		if len(te) == 0 {
			continue
		}
		m := train(e.v, tr, A, defParams, true)
		out := make([][]sample, len(te))
		parallel(len(te), func(j int) {
			it := &items[te[j]]
			out[j] = append(out[j], sample{x: m.itemComps(it), y: it.author, w: 1})
			if it.cut != nil {
				out[j] = append(out[j], sample{x: m.comps(it.cut), y: it.author, w: 1})
			}
		})
		for j, o := range out {
			for q, s := range o {
				S = append(S, s)
				sf = append(sf, k)
				d := items[te[j]].full
				if q == 1 {
					d = items[te[j]].cut
				}
				sz = append(sz, d.size)
				per[s.y]++
			}
		}
	}
	e.w = append([]float64(nil), defWeights...)
	e.open = append([]float64(nil), defOpen...)
	if len(S) == 0 {
		return
	}
	// 인물마다 같은 비중(자료가 많은 사람 쪽으로 기울지 않게)
	for i := range S {
		S[i].w = float64(len(S)) / (float64(A) * per[S[i].y])
	}
	lam := adaptStrength / float64(len(S))
	// 정직한 자가 시험: 가중치도 해당 폴드를 빼고 맞춘 것으로 채점한다.
	e.Self = SelfTest{Chance: 1 / float64(A), Bins: []LengthBin{{Label: "20자 이하", Max: 20}, {Label: "21~50자", Max: 50}, {Label: "51~120자", Max: 120}, {Label: "121자 이상", Max: 1 << 30}}}
	conf := make([]map[int]int, A)
	e.Self.Persons = make([]PersonTest, A)
	var hit, top3, W float64
	ws := make([][]float64, K)
	parallel(K, func(k int) {
		var tr []sample
		for i := range S {
			if sf[i] != k {
				tr = append(tr, S[i])
			}
		}
		ws[k] = fitStack(tr, defWeights, lam, 150)
	})
	for i := range S {
		s := &S[i]
		z := logits(s.x, ws[sf[i]])
		best, rk := 0, 0
		for a := range z {
			if z[a] > z[best] {
				best = a
			}
			if a != s.y && z[a] >= z[s.y] {
				rk++
			}
		}
		pt := &e.Self.Persons[s.y]
		pt.N++
		W += s.w
		ok := 0.0
		if rk == 0 {
			ok = 1
			hit += s.w
			pt.Acc++
		} else {
			if conf[s.y] == nil {
				conf[s.y] = map[int]int{}
			}
			conf[s.y][best]++
		}
		if rk < 3 {
			top3 += s.w
		}
		for b := range e.Self.Bins {
			if sz[i] <= e.Self.Bins[b].Max {
				e.Self.Bins[b].N++
				e.Self.Bins[b].Acc += ok
				break
			}
		}
	}
	e.Self.N = len(S)
	e.Self.Acc, e.Self.Top3 = hit/W, top3/W
	for b := range e.Self.Bins {
		if n := e.Self.Bins[b].N; n > 0 {
			e.Self.Bins[b].Acc /= float64(n)
		}
	}
	for a := range e.Self.Persons {
		pt := &e.Self.Persons[a]
		if pt.N > 0 {
			pt.Acc /= float64(pt.N)
		}
		mx := 0
		for b := 0; b < A; b++ {
			if n := conf[a][b]; n > mx && n*10 >= pt.N {
				mx = n
				pt.Confused = e.Names[b]
			}
		}
	}
	e.w = fitStack(S, defWeights, lam, 200)
	if A >= 3 {
		e.open = fitOpen(openSamples(S, e.w, sz), defOpen, 30/float64(len(S)))
	}
}

// ---- 명단 밖 인물 판정 ----

const nOpen = 6

var adaptStrength = adaptPrior

func openFeat(z []float64, skip int, size int) []float64 {
	b1, b2 := math.Inf(-1), math.Inf(-1)
	sum, n := 0.0, 0.0
	for a, v := range z {
		if a == skip {
			continue
		}
		if v > b1 {
			b1, b2 = v, b1
		} else if v > b2 {
			b2 = v
		}
		sum += v
		n++
	}
	if math.IsInf(b2, -1) {
		b2 = b1
	}
	l := math.Log(float64(size)/40 + 0.25)
	return []float64{1, math.Tanh(b1 / 4), math.Tanh((b1 - b2) / 2), math.Tanh((b1 - sum/n) / 5), l, math.Tanh(b1/4) * l}
}

type osample struct {
	f []float64
	y float64 // 1 = 명단에 없음
	w float64
}

// openSamples 는 진짜 작성자를 명단에서 지운 상황을 흉내 내 '명단 밖' 예시를 만든다.
func openSamples(S []sample, w []float64, sz []int) []osample {
	var out []osample
	for i := range S {
		z := logits(S[i].x, w)
		out = append(out, osample{openFeat(z, -1, sz[i]), 0, S[i].w}, osample{openFeat(z, S[i].y, sz[i]), 1, S[i].w})
	}
	return out
}

func sigmoid(x float64) float64 { return 1 / (1 + math.Exp(-x)) }

func dot(a, b []float64) float64 {
	s := 0.0
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

func fitOpen(S []osample, prior []float64, lam float64) []float64 {
	w := append([]float64(nil), prior...)
	n := len(w)
	W := 0.0
	for _, s := range S {
		W += s.w
	}
	for it := 0; it < 30; it++ { // 뉴턴법
		H := make([][]float64, n)
		g := make([]float64, n)
		for i := range H {
			H[i] = make([]float64, n+1)
			H[i][i] = lam + 1e-6
			g[i] = lam * (w[i] - prior[i])
		}
		for _, s := range S {
			p := sigmoid(dot(s.f, w))
			for i := range g {
				g[i] += s.w * (p - s.y) * s.f[i] / W
				for j := range g {
					H[i][j] += s.w * p * (1 - p) * s.f[i] * s.f[j] / W
				}
			}
		}
		for i := range H {
			H[i][n] = g[i]
		}
		for i := 0; i < n; i++ {
			for r := i + 1; r < n; r++ {
				k := H[r][i] / H[i][i]
				for c := i; c <= n; c++ {
					H[r][c] -= k * H[i][c]
				}
			}
		}
		step := 0.0
		d := make([]float64, n)
		for i := n - 1; i >= 0; i-- {
			d[i] = H[i][n]
			for c := i + 1; c < n; c++ {
				d[i] -= H[i][c] * d[c]
			}
			d[i] /= H[i][i]
			step = math.Max(step, math.Abs(d[i]))
		}
		for i := range w {
			w[i] -= d[i]
		}
		if step < 1e-6 {
			break
		}
	}
	return w
}

// ---- 판별 ----

// Evidence 는 근거 한 줄이다.
type Evidence struct {
	Area   string  `json:"area"`
	Habit  string  `json:"habit"`
	Value  string  `json:"value"`
	Mine   float64 `json:"mine"`   // 이 인물이 그렇게 쓰는 비율
	Others float64 `json:"others"` // 다른 후보들의 평균 비율
	N      int     `json:"n"`      // 이 글에서 나온 횟수
	Score  float64 `json:"score"`  // 양수면 유리, 음수면 불리
}

// Candidate 는 후보 한 명의 결과다.
type Candidate struct {
	Example int        `json:"example,omitempty"`
	Name    string     `json:"name"`
	P       float64    `json:"p"`
	Areas   []AreaVal  `json:"areas"`
	For     []Evidence `json:"for"`
	Anti    []Evidence `json:"anti"`
	Words   []string   `json:"words"`
}

// AreaVal 은 영역별 점수다. 후보 평균을 0으로 둔 로그 척도.
type AreaVal struct {
	Name string  `json:"name"`
	V    float64 `json:"v"`
}

// Result 는 글 하나의 판별 결과다.
type Comparison struct {
	Active     bool        `json:"active"`
	Ranking    []RankEntry `json:"ranking"`
	Confidence *Confidence `json:"confidence"`
}
type RankEntry struct {
	Name string  `json:"name"`
	P    float64 `json:"p"`
}
type Result struct {
	InputSlots []int       `json:"inputSlots,omitempty"`
	Comparison *Comparison `json:"comparison,omitempty"`
	Documents  int         `json:"documents,omitempty"`
	Mode       Mode        `json:"mode"`
	Size       int         `json:"size"`
	Cands      []Candidate `json:"cands"`
	Outside    float64     `json:"outside"` // 명단 밖 인물일 확률(반반이라고 놓고 시작)
	HasOpen    bool        `json:"hasOpen"`
	Bin        *LengthBin  `json:"bin"`
	Notes      []string    `json:"notes"`
	// 등록된 후보 1위에 대한 보정 신뢰도. 명단 안의 작성자라고 가정한 값이다.
	Confidence *Confidence `json:"confidence"`
}

// 모형이 아무리 확신해도 이만큼은 틀릴 여지를 남긴다.
const floorMix = 0.01

// Analyze 는 글의 작성자를 추정한다.
func (e *Engine) Analyze(text string) *Result {
	return e.AnalyzeMode(text, Style)
}

func (e *Engine) AnalyzeMode(text string, mode Mode) *Result {
	if mode != Practical {
		mode = Style
	}
	res := e.analyze(text, mode, true)
	if c, ok := e.conf[mode]; ok && len(res.Cands) >= 2 {
		res.Confidence = c.predict(res.Cands[0].P, res.Cands[1].P, res.Size)
	}
	return res
}

// analyze 는 순위를 계산한다. detail 이 false 이면 보정 시험에 필요 없는
// 명단 밖 확률과 근거 문장을 건너뛴다. 순위와 확률은 detail 과 무관하게 같다.
func (e *Engine) analyze(text string, mode Mode, detail bool) *Result {
	original := Normalize(text)
	text = maskURL(original)
	res := &Result{Mode: mode, Size: utf8.RuneCountInString(text)}
	if res.Size == 0 {
		return res
	}
	raw := extractRaw(text)
	full := e.v.index(raw, -1, false)
	parts := []*doc{full}
	if ps := pieces(text); len(ps) > 1 {
		parts = nil
		for _, p := range ps {
			parts = append(parts, e.v.index(extractRaw(p), -1, false))
		}
	}
	x := e.m.compsParts(full, parts)
	z := logits(x, e.w)
	p := softmax(z)
	A := len(p)
	if detail && A >= 3 {
		res.HasOpen = true
		res.Outside = math.Min(math.Max(sigmoid(dot(e.outsideFeatures(raw, full, z, p), outsideWeights)), 0.01), 0.99)
	}
	for i := range e.Self.Bins {
		if b := &e.Self.Bins[i]; res.Size <= b.Max {
			if b.N >= 10 {
				res.Bin = b
			}
			break
		}
	}
	for a := range p {
		p[a] = (1-floorMix)*p[a] + floorMix/float64(A)
	}
	style, prior := e.style.scores(original, p, mode)
	e.addLatin(original, style, mode)
	var styleMean, priorMean float64
	for i := range p {
		styleMean += style[i] / float64(A)
		priorMean += prior[i] / float64(A)
		p[i] = math.Log(p[i]) + style[i] + prior[i]
	}
	p = softmax(p)
	// 영역 점수
	mean := make([]float64, nFeat)
	for a := range x {
		for k, v := range x[a] {
			mean[k] += v / float64(A)
		}
	}
	for a := 0; a < A; a++ {
		c := Candidate{Name: e.Names[a], P: p[a]}
		var ar [nArea]float64
		rest := 0.0
		for k, v := range x[a] {
			d := (v - mean[k]) * e.w[k]
			g := k % nComp
			if g >= gH0 && g < nGroup {
				ar[g-gH0] += d
			} else {
				rest += d
			}
		}
		for i := range ar {
			c.Areas = append(c.Areas, AreaVal{AreaNames[i], ar[i]})
		}
		c.Areas = append(c.Areas, AreaVal{"글자 이음새 전반", rest})
		c.Areas = append(c.Areas, AreaVal{"본문 유사도·구조", style[a] - styleMean})
		if mode == Practical {
			c.Areas = append(c.Areas, AreaVal{"작성 빈도", prior[a] - priorMean})
		}
		if detail {
			c.For, c.Anti = e.evidence(full, a)
			c.Words = e.sharedWords(full, a)
		}
		res.Cands = append(res.Cands, c)
	}
	sort.SliceStable(res.Cands, func(i, j int) bool { return res.Cands[i].P > res.Cands[j].P })
	if res.Size < 20 {
		res.Notes = append(res.Notes, fmt.Sprintf("글이 %d자로 매우 짧습니다. 순위는 참고만 하고, 같은 사람이 쓴 다른 글이 있으면 별도 입력칸에 추가해 보십시오.", res.Size))
	}
	return res
}

func (e *Engine) rate(id, vr int32, a int) (mine, others float64, seen float64) {
	A := e.m.A
	n := 0.0
	for b := 0; b < A; b++ {
		t := e.m.vtot[b][vr]
		if b == a {
			seen = t
			if t > 0 {
				mine = e.m.count(id, b) / t
			}
			continue
		}
		if t >= 2 {
			others += e.m.count(id, b) / t
			n++
		}
	}
	if n > 0 {
		others /= n
	}
	return
}

func (e *Engine) evidence(d *doc, a int) (pro, con []Evidence) {
	L := float64(d.size)
	r1 := 1 / math.Sqrt(1+L/30)
	r2 := 1 / (1 + L/30)
	var all []Evidence
	for g := gH0; g < nGroup; g++ {
		w := (e.w[g]*r1 + e.w[nComp+g]*r2) / 5
		mu := e.m.p.mu[g]
		for i, o := range d.f[g] {
			if e.m.bg[o.id] == 0 {
				continue
			}
			vr := d.hvar[g][i]
			lp := func(b int) float64 {
				return math.Log((e.m.count(o.id, b) + mu*e.m.bg[o.id]) / (e.m.vtot[b][vr] + mu))
			}
			avg := 0.0
			for b := 0; b < e.m.A; b++ {
				avg += lp(b) / float64(e.m.A)
			}
			mine, oth, seen := e.rate(o.id, vr, a)
			if seen < 2 {
				continue
			}
			h := e.v.habit[o.id]
			all = append(all, Evidence{AreaNames[h.area], h.name, h.val, mine, oth, int(o.cnt), w * damp(o.cnt) * (lp(a) - avg)})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Score > all[j].Score })
	fresh := func(used map[string]string, h string) bool { // 겹치는 근거는 가장 강한 것만
		f := family(h)
		if o, ok := used[f]; ok && o != h {
			return false
		}
		used[f] = h
		return true
	}
	used := map[string]string{}
	for _, v := range all {
		if v.Score > 0.01 && v.Mine > v.Others && len(pro) < 6 && fresh(used, v.Habit) {
			pro = append(pro, v)
		}
	}
	used = map[string]string{}
	for i := len(all) - 1; i >= 0 && len(con) < 4; i-- {
		if v := all[i]; v.Score < -0.01 && v.Mine < v.Others && fresh(used, v.Habit) {
			con = append(con, v)
		}
	}
	return
}
