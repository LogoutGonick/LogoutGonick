package engine

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
)

// Confidence 는 등록된 후보 가운데 1위가 맞을 가능성을 자료 자체의 시험으로 보정한 값이다.
// 작성자가 명단 안에 있다고 가정한 조건부 값이며, 순위와 명단 밖 확률은 바꾸지 않는다.
// 판별 모드마다 따로 보정한다.
type Confidence struct {
	Gap      float64  `json:"gap"`      // 1위와 2위 확률의 차이(0~1). 화면에서는 pp 로 보인다.
	N        int      `json:"n"`        // 보정에 쓴 시험 표본 수
	Nearby   int      `json:"nearby"`   // 1위 확률과 글 길이가 비슷한 시험 표본 수
	Length   int      `json:"length"`   // 판별한 글의 글자 수
	Low      bool     `json:"low"`      // 비슷한 표본이 적어 추정이 불안정함
	Estimate *float64 `json:"estimate"` // 1위가 맞을 확률. 표본이 부족하면 null
	Grade    string   `json:"grade"`
}

const (
	minCalibration  = 30  // 이보다 적은 시험 표본으로는 추정하지 않는다.
	minNearby       = 10  // 비슷한 표본이 이보다 적으면 불안정 경고를 낸다.
	nearbyBand      = 0.1 // 1위 확률이 이 안쪽이면 비슷하다고 본다.
	calibrationFold = 3
	confidenceRidge = 4.0
	gradeShort      = "표본 부족"
)

type trial struct {
	first   float64 // 1위 확률
	size    int
	correct bool
}

type calibration struct {
	groups  map[int]calibration
	rows    []trial
	weights [3]float64 // 절편, 1위 확률의 로짓, 길이
}

// 계수를 이 값(원래 확률 그대로)으로 끌어당긴다.
var confidencePrior = [3]float64{0, 1, 0}

func predictors(p float64, size int) [3]float64 {
	p = max(1e-6, min(1-1e-6, p))
	return [3]float64{1, math.Log(p / (1 - p)), math.Log((float64(size) + 1) / 51)}
}

func softplus(z float64) float64 {
	if z > 0 {
		return z + math.Log1p(math.Exp(-z))
	}
	return math.Log1p(math.Exp(z))
}

func confidenceLoss(w [3]float64, xs [][3]float64, rows []trial) float64 {
	loss := 0.0
	for i, x := range xs {
		z := dot(w[:], x[:])
		loss += softplus(z)
		if rows[i].correct {
			loss -= z
		}
	}
	for j := range w {
		d := w[j] - confidencePrior[j]
		loss += confidenceRidge / 2 * d * d
	}
	return loss
}

// solveFree 는 free 인 계수만으로 H·x = g 를 푼다. H 는 릿지 때문에 양의 정부호다.
func solveFree(h [3][3]float64, g [3]float64, free [3]bool) [3]float64 {
	var idx []int
	for j, f := range free {
		if f {
			idx = append(idx, j)
		}
	}
	n := len(idx)
	a := make([][]float64, n)
	for r := range a {
		a[r] = make([]float64, n+1)
		for c := range idx {
			a[r][c] = h[idx[r]][idx[c]]
		}
		a[r][n] = g[idx[r]]
	}
	for i := 0; i < n; i++ {
		p := i
		for r := i + 1; r < n; r++ {
			if math.Abs(a[r][i]) > math.Abs(a[p][i]) {
				p = r
			}
		}
		a[i], a[p] = a[p], a[i]
		for r := i + 1; r < n; r++ {
			k := a[r][i] / a[i][i]
			for c := i; c <= n; c++ {
				a[r][c] -= k * a[i][c]
			}
		}
	}
	var out [3]float64
	for i := n - 1; i >= 0; i-- {
		s := a[i][n]
		for c := i + 1; c < n; c++ {
			s -= a[i][c] * out[idx[c]]
		}
		out[idx[i]] = s / a[i][i]
	}
	return out
}

// newtonConfidence 는 릿지 로지스틱 손실의 최소점을 뉴턴법으로 찾는다. 손실이 볼록하고
// 릿지가 있어 해가 하나뿐이다. free 가 아닌 계수는 처음 값에 고정한다.
func newtonConfidence(xs [][3]float64, rows []trial, w [3]float64, free [3]bool) [3]float64 {
	for iter := 0; iter < 100; iter++ {
		var g [3]float64
		var h [3][3]float64
		for j := range g {
			g[j] = confidenceRidge * (w[j] - confidencePrior[j])
			h[j][j] = confidenceRidge
		}
		for i, x := range xs {
			p := sigmoid(dot(w[:], x[:]))
			e := p
			if rows[i].correct {
				e--
			}
			for j := range x {
				g[j] += e * x[j]
				for k := range x {
					h[j][k] += p * (1 - p) * x[j] * x[k]
				}
			}
		}
		step := solveFree(h, g, free)
		biggest := 0.0
		for _, s := range step {
			biggest = max(biggest, math.Abs(s))
		}
		if biggest < 1e-7 {
			// 해 근처에서는 뉴턴 걸음이 정확하다. 손실 차이가 반올림 오차에 묻히므로 그대로 따른다.
			for j := range w {
				w[j] -= step[j]
			}
			break
		}
		base := confidenceLoss(w, xs, rows)
		moved := false
		for t := 1.0; t > 1e-8; t /= 2 {
			next := w
			for j := range next {
				next[j] -= t * step[j]
			}
			if confidenceLoss(next, xs, rows) <= base {
				w, moved = next, true
				break
			}
		}
		if !moved {
			break
		}
	}
	return w
}

// fitConfidence 는 1위 확률의 로짓과 글 길이로 1위가 맞을 확률을 보정한다.
// 처음 확률을 그대로 쓰는 쪽으로 릿지 벌점을 주고, 같은 길이에서는 점수가 높을수록
// 확률이 낮아지지 않도록 로짓 계수를 0 이상으로 둔다.
func fitConfidence(rows []trial) calibration {
	c := calibration{rows: rows, weights: confidencePrior}
	if len(rows) < minCalibration {
		return c
	}
	xs := make([][3]float64, len(rows))
	for i, r := range rows {
		xs[i] = predictors(r.first, r.size)
	}
	w := newtonConfidence(xs, rows, confidencePrior, [3]bool{true, true, true})
	if w[1] < 0 {
		w[1] = 0
		w = newtonConfidence(xs, rows, w, [3]bool{true, false, true})
	}
	c.weights = w
	return c
}

func grade(p float64) string {
	switch {
	case p < .2:
		return "판단 곤란"
	case p < .4:
		return "약한 단서"
	case p < .6:
		return "가능성 있음"
	case p < .8:
		return "유력"
	case p < .9:
		return "매우 유력"
	default:
		return "높은 신뢰도"
	}
}

func (c calibration) predict(first, second float64, size int) *Confidence {
	r := &Confidence{Gap: first - second, N: len(c.rows), Length: size, Grade: gradeShort}
	for _, t := range c.rows {
		if math.Abs(t.first-first) <= nearbyBand && t.size*2 >= size && size*2 >= t.size {
			r.Nearby++
		}
	}
	if r.N < minCalibration {
		return r
	}
	x := predictors(first, size)
	p := sigmoid(dot(c.weights[:], x[:]))
	r.Estimate = &p
	r.Grade = grade(p)
	r.Low = r.Nearby < minNearby
	return r
}

type quizText struct {
	author int
	text   Text
	fold   int // -1 이면 학습에만 쓴다.
}

// calibrationSplit 은 글을 세 묶음으로 나눈다. 같은 thread_id 이거나 본문이 같은 글은
// (사람이 달라도, 여러 단계로 이어져도) 같은 묶음에 넣어 학습과 시험에 갈라지지 않게 한다.
// 어떤 묶음을 빼면 후보 한 명의 글이 학습에서 모두 사라지는 경우, 그 사람의 글은 학습에만 쓴다.
func calibrationSplit(c *Corpus) []quizText {
	var docs []quizText
	var parent []int
	root := func(i int) int {
		for i != parent[i] {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	owner := map[string]int{}
	for a, p := range c.People {
		for _, t := range p.Texts {
			i := len(docs)
			docs = append(docs, quizText{author: a, text: t, fold: -1})
			parent = append(parent, i)
			var keys []string
			if body := strings.Join(strings.Fields(Normalize(t.Body)), ""); body != "" {
				keys = append(keys, "body:"+body)
			}
			if id := t.Meta["thread_id"]; id != "" {
				keys = append(keys, "thread:"+id)
			}
			for _, key := range keys {
				if j, ok := owner[key]; ok {
					parent[root(i)] = root(j)
				} else {
					owner[key] = i
				}
			}
		}
	}
	folds := map[int]int{}
	for _, i := range rand.New(rand.NewSource(137)).Perm(len(docs)) {
		if g := root(i); !inFolds(folds, g) {
			folds[g] = len(folds) % calibrationFold
		}
	}
	// 글이 한 묶음에 몰린 사람은 시험으로 빼면 그 묶음의 학습 모형에서 후보가 사라진다.
	for i := 0; i < len(docs); {
		j, same := i, true
		for j < len(docs) && docs[j].author == docs[i].author {
			same = same && folds[root(j)] == folds[root(i)]
			j++
		}
		if same {
			for k := i; k < j; k++ {
				folds[root(k)] = -1
			}
		}
		i = j
	}
	for i := range docs {
		docs[i].fold = folds[root(i)]
	}
	return docs
}

func inFolds(m map[int]int, k int) bool {
	_, ok := m[k]
	return ok
}

// calibrateModes 는 묶음마다 그 묶음을 뺀 자료로 판별기를 처음부터 다시 만들어
// (가중치와 문체 색인 포함) 빠진 글을 두 모드로 채점하고, 모드별로 보정한다.
func calibrateModes(c *Corpus, progress func(string)) map[Mode]calibration {
	return calibrateWithRank(c, progress, nil)
}
func calibrateWithRank(c *Corpus, progress func(string), engine *Engine) map[Mode]calibration {
	docs := calibrationSplit(c)
	var folds [3]*embedding
	advanced := map[Mode][]rankQuiz{}
	limit := maxQuiz
	if engine != nil {
		limit = max(maxQuiz, min(10000, 4000000/len(engine.Names)))
	}
	legacy := make([]bool, len(docs))
	selected := make([]bool, len(docs))
	count := 0
	for _, i := range rand.New(rand.NewSource(138)).Perm(len(docs)) {
		if count == limit {
			break
		}
		if docs[i].fold >= 0 {
			legacy[i] = count < maxQuiz
			selected[i] = true
			count++
		}
	}
	modes := []Mode{Style, Practical}
	rows := map[Mode][]trial{}
	groups := map[Mode]map[int][]trial{Style: {}, Practical: {}}
	for k := 0; k < calibrationFold; k++ {
		train := &Corpus{People: make([]Person, len(c.People))}
		for i, p := range c.People {
			train.People[i].Name = p.Name
		}
		var test []quizText
		var original []bool
		for i, d := range docs {
			if d.fold != k {
				p := &train.People[d.author]
				p.Texts = append(p.Texts, d.text)
			} else if selected[i] {
				test = append(test, d)
				original = append(original, legacy[i])
			}
		}
		if len(test) == 0 {
			continue
		}
		if progress != nil {
			progress(fmt.Sprintf("두 모드의 1위 신뢰도 보정 중 (%d/%d)", k+1, calibrationFold))
		}
		ranker, err := buildRanker(train, nil)
		if err != nil {
			continue
		}
		positions := authorPositions(ranker.Names)
		vectors := make([]rankQuiz, len(test))
		if engine != nil && count >= minCalibration && len(ranker.Names) == len(engine.Names) {
			if progress != nil {
				progress(fmt.Sprintf("A 방식 문체 임베딩과 샴 네트워크 학습 중 (%d/3)", k+1))
			}
			enc := trainEmbedding(train, ranker.Names, int64(532+k))
			if enc != nil {
				parallel(len(test), func(j int) { vectors[j].latent, vectors[j].twin = enc.encode(test[j].text.Body) })
				folds[k] = &embedding{centers: enc.centers, twins: enc.twins}
			}
		}
		for _, mode := range modes {
			scores := make([]documentScore, len(test))
			batch := make([]trial, len(test))
			parallel(len(test), func(j int) {
				d := test[j]
				r := ranker.analyze(d.text.Body, mode, false)
				if len(r.Cands) < 2 {
					return
				}
				scores[j] = scoreDocument(r, positions)
				batch[j] = trial{r.Cands[0].P, r.Size, r.Cands[0].Name == c.People[d.author].Name}
			})
			byAuthor := make([][]documentScore, len(ranker.Names))
			for j, t := range batch {
				if t.size > 0 {
					a := positions[c.People[test[j].author].Name]
					if folds[k] != nil {
						r := vectors[j]
						r.size = t.size
						r.author = a
						r.fold = k
						r.p = make([]float64, len(ranker.Names))
						for id, v := range scores[j].logs {
							r.p[id] = math.Exp(v)
						}
						advanced[mode] = append(advanced[mode], r)
					}
					if !original[j] {
						continue
					}
					byAuthor[a] = append(byAuthor[a], scores[j])
					rows[mode] = append(rows[mode], t)
				}
			}
			groupTrials(groups[mode], byAuthor)
		}
	}
	if engine != nil && len(advanced[Style]) >= minCalibration {
		engine.advanced = map[Mode]*reranker{}
		if progress != nil {
			progress("A 방식 순위와 신뢰도 교차 검증 중")
		}
		for _, mode := range modes {
			engine.advanced[mode] = trainReranker(engine.Counts, advanced[mode], folds, mode)
		}
		if engine.advanced[Style] != nil || engine.advanced[Practical] != nil {
			if progress != nil {
				progress("전체 자료의 문체 임베딩과 샴 네트워크 학습 중")
			}
			engine.embedding = trainEmbedding(c, engine.Names, 531)
		}
	}
	out := map[Mode]calibration{}
	for _, mode := range modes {
		c := fitConfidence(rows[mode])
		c.groups = map[int]calibration{}
		for n, batch := range groups[mode] {
			c.groups[n] = fitConfidence(batch)
		}
		out[mode] = c
	}
	return out
}
