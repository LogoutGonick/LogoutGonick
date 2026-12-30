package engine

import (
	"gonum.org/v1/gonum/mat"
	"math"
	"sort"
)

// A 방식은 원래 상위 후보들만 재정렬한다. 작성자 인덱스는 항상 Names 순서다.
type rankQuiz struct {
	fold, author, size int
	p, latent, twin    []float64
}
type rankHistory struct {
	count      []int
	pop, prior []float64
	mean       [][]float64
	logs       [][][]float64
	orders     []map[[3]int]int
	confused   [3][]map[int]int
	freq       [3][]int
	n          int
}
type reranker struct {
	history             *rankHistory
	weights, confidence []float64
	rows                []trial
	groups              map[int]calibration
}

func rankOrder(p []float64, k int) []int {
	ids := make([]int, len(p))
	for i := range ids {
		ids[i] = i
	}
	sort.SliceStable(ids, func(i, j int) bool { return p[ids[i]] > p[ids[j]] })
	return ids[:min(k, len(ids))]
}
func topKey(order []int) (key [3]int) { copy(key[:], order); return }
func logProfile(p []float64) []float64 {
	x := make([]float64, len(p))
	var m float64
	for i, v := range p {
		x[i] = math.Log(max(v, 1e-300))
		m += x[i] / float64(len(p))
	}
	for i := range x {
		x[i] -= m
	}
	return normalized(x)
}
func newHistory(counts []int, rows []rankQuiz, skip int) *rankHistory {
	n := len(counts)
	h := &rankHistory{count: make([]int, n), prior: make([]float64, n), pop: make([]float64, n), mean: make([][]float64, n), logs: make([][][]float64, n), orders: make([]map[[3]int]int, n)}
	for j := 0; j < 3; j++ {
		h.confused[j] = make([]map[int]int, n)
		h.freq[j] = make([]int, n)
	}
	for a, c := range counts {
		h.prior[a] = math.Log(float64(c))
		h.mean[a] = make([]float64, n)
		h.orders[a] = map[[3]int]int{}
		for j := 0; j < 3; j++ {
			h.confused[j][a] = map[int]int{}
		}
	}
	for _, r := range rows {
		if r.fold == skip {
			continue
		}
		a := r.author
		h.count[a]++
		h.n++
		for j, v := range r.p {
			h.pop[j] += v
			h.mean[a][j] += v
		}
		h.logs[a] = append(h.logs[a], logProfile(r.p))
		top := rankOrder(r.p, 3)
		h.orders[a][topKey(top)]++
		for j, id := range top {
			h.freq[j][id]++
			h.confused[j][a][id]++
		}
	}
	for a := range counts {
		h.pop[a] = math.Log(max(h.pop[a]/float64(max(1, h.n)), 1e-300))
		for j := range h.mean[a] {
			h.mean[a][j] = math.Sqrt(h.mean[a][j] / float64(max(1, h.count[a])))
		}
	}
	return h
}

type rankInput struct {
	order    []int
	features [][]float64
	target   int
}

func (h *rankHistory) input(r rankQuiz, k int, emb *embedding) rankInput {
	order := rankOrder(r.p, k)
	q := rankInput{order: order, target: -1}
	profile := logProfile(r.p)
	sqrt := make([]float64, len(r.p))
	for i, p := range r.p {
		sqrt[i] = math.Sqrt(p)
	}
	for i, a := range order {
		if a == r.author {
			q.target = i
		}
		nearest := [3]float64{-2, -2, -2}
		for _, x := range h.logs[a] {
			s := dot(profile, x)
			for j := range nearest {
				if s > nearest[j] {
					nearest[j], s = s, nearest[j]
				}
			}
		}
		count := h.count[a]
		near := 0.
		for j := 0; j < min(count, 3); j++ {
			near += nearest[j] / float64(min(count, 3))
		}
		conf := 0.
		for j, w := range []float64{1, .6, .4} {
			if j >= len(order) {
				break
			}
			id := order[j]
			freq := float64(1+h.freq[j][id]) / float64(h.n+len(r.p))
			conf += w * math.Log((float64(h.confused[j][a][id])/freq+20)/float64(count+20))
		}
		same := float64(h.orders[a][topKey(order)]) / float64(max(1, count))
		q.features = append(q.features, []float64{math.Log(max(1e-300, r.p[a])), h.prior[a], h.pop[a], dot(sqrt, h.mean[a]), near, conf, same, dot(r.latent, emb.centers[a]), dot(r.twin, emb.twins[a])})
	}
	return q
}

// 릿지 조건부 로짓. 신뢰도 학습 시에는 두 선택지와 별도 절편을 쓴다.
func ridgeChoice(data []rankInput, lambda float64, intercept bool) []float64 {
	if len(data) < minCalibration {
		return nil
	}
	d := len(data[0].features[0])
	w := make([]float64, d)
	loss := func(coef []float64, gradient, hessian []float64) float64 {
		total := 0.
		mean := make([]float64, d)
		for _, s := range data {
			p := softmax(logits(s.features, coef))
			total -= math.Log(max(p[s.target], 1e-300))
			if gradient == nil {
				continue
			}
			clear(mean)
			for j, x := range s.features {
				for k, v := range x {
					mean[k] += p[j] * v
				}
			}
			for j, v := range mean {
				gradient[j] += v - s.features[s.target][j]
			}
			for j, x := range s.features {
				for l, v := range x {
					delta := (v - mean[l]) * p[j]
					for k, u := range x {
						hessian[l*d+k] += delta * (u - mean[k])
					}
				}
			}
		}
		for j, v := range coef {
			lam := lambda
			if intercept && j == 0 {
				lam = 1e-6
			}
			total += lam * v * v / 2
			if gradient != nil {
				gradient[j] += lam * v
				hessian[j*d+j] += lam
			}
		}
		return total
	}
	for iter := 0; iter < 25; iter++ {
		g, H := make([]float64, d), make([]float64, d*d)
		before := loss(w, g, H)
		var step mat.VecDense
		if step.SolveVec(mat.NewDense(d, d, H), mat.NewVecDense(d, g)) != nil {
			return nil
		}
		next := make([]float64, d)
		accepted := false
		for rate := 1.; rate >= 1e-6; rate *= .5 {
			for i := range w {
				next[i] = w[i] - rate*step.AtVec(i)
			}
			if after := loss(next, nil, nil); after <= before {
				if before-after < 1e-8 {
					return next
				}
				w = next
				accepted = true
				break
			}
		}
		if !accepted {
			break
		}
	}
	return w
}
func rankWeights(q []rankInput, rows []rankQuiz, k, skip int) []float64 {
	var train []rankInput
	var sd [9]float64
	for i, row := range q {
		if rows[i].fold == skip || row.target < 0 || row.target >= k {
			continue
		}
		r := rankInput{target: row.target}
		var avg [9]float64
		for _, x := range row.features[:k] {
			for j, v := range x {
				avg[j] += v / float64(k)
			}
		}
		for _, x := range row.features[:k] {
			centered := make([]float64, len(x))
			for j, v := range x {
				centered[j] = v - avg[j]
				sd[j] += centered[j] * centered[j]
			}
			r.features = append(r.features, centered)
		}
		train = append(train, r)
	}
	if len(train) < minCalibration {
		return nil
	}
	for j := range sd {
		sd[j] = max(1e-6, math.Sqrt(sd[j]/float64(len(train)*k)))
	}
	for _, s := range train {
		for _, x := range s.features {
			for j := range x {
				x[j] /= sd[j]
			}
		}
	}
	w := ridgeChoice(train, 10, false)
	for j := range w {
		w[j] /= sd[j]
	}
	return w
}

// 상위 후보 점수 합을 유지하고 나머지 후보보다 낮아지지 않게 한다.
func rerankScores(p []float64, q rankInput, w []float64, size int) ([]float64, []float64) {
	z := logits(q.features, w)
	order := rankOrder(z, 2)
	best := order[0]
	top, second := p[q.order[0]], p[q.order[1]]
	change := 0.
	if best != 0 {
		change = 1
	}
	conf := []float64{math.Log(top / max(1e-12, 1-top)), math.Log1p(float64(size)), math.Log(top / second), math.Log(p[q.order[best]] / top), z[best] - z[0], 0, z[best] - z[order[1]], change}
	out := append([]float64(nil), p...)
	floor, mass := 0., 0.
	for _, a := range q.order {
		mass += p[a]
		out[a] = 0
	}
	for _, v := range out {
		floor = max(v, floor)
	}
	for j, v := range softmax(z) {
		out[q.order[j]] = floor + v*(mass-float64(len(z))*floor)
	}
	return out, conf
}
func fitRankConfidence(xs [][]float64, rows []trial) []float64 {
	if len(xs) < minCalibration {
		return nil
	}
	d := len(xs[0])
	avg, sd := make([]float64, d), make([]float64, d)
	for _, x := range xs {
		for j, v := range x {
			avg[j] += v / float64(len(xs))
		}
	}
	for _, x := range xs {
		for j, v := range x {
			sd[j] += (v - avg[j]) * (v - avg[j])
		}
	}
	for j := range sd {
		sd[j] = max(1e-5, math.Sqrt(sd[j]/float64(len(xs))))
	}
	train := make([]rankInput, len(xs))
	for i, x := range xs {
		u := []float64{1}
		for j, v := range x {
			u = append(u, (v-avg[j])/sd[j])
		}
		train[i].features = [][]float64{make([]float64, d+1), u}
		if rows[i].correct {
			train[i].target = 1
		}
	}
	w := ridgeChoice(train, 12, true)
	if len(w) == 0 {
		return nil
	}
	for j := range sd {
		w[j+1] /= sd[j]
		w[0] -= w[j+1] * avg[j]
	}
	return w
}
func candidateLimits(mode Mode, n int) (int, int) {
	if mode == Practical {
		return min(n, 10), min(n, 10)
	}
	return min(n, 5), min(n, 3)
}
func trainReranker(counts []int, rows []rankQuiz, folds [3]*embedding, mode Mode) *reranker {
	n := len(counts)
	k, l := candidateLimits(mode, n)
	inputs := make([]rankInput, len(rows))
	for fold, e := range folds {
		if e == nil {
			return nil
		}
		h := newHistory(counts, rows, fold)
		parallel(len(rows), func(i int) {
			if rows[i].fold == fold {
				inputs[i] = h.input(rows[i], k, e)
			}
		})
	}
	w := rankWeights(inputs, rows, l, -1)
	if w == nil {
		return nil
	}
	model := &reranker{weights: w, history: newHistory(counts, rows, -1), groups: map[int]calibration{}}
	var xs [][]float64
	batches := map[int][]trial{}
	for fold := range folds {
		cw := rankWeights(inputs, rows, l, fold)
		if cw == nil {
			continue
		}
		byAuthor := make([][]documentScore, n)
		for i, r := range rows {
			if r.fold != fold {
				continue
			}
			p, x := rerankScores(r.p, inputs[i], cw, r.size)
			first := rankOrder(p, 1)[0]
			model.rows = append(model.rows, trial{p[first], r.size, first == r.author})
			xs = append(xs, x)
			for j := range p {
				p[j] = math.Log(max(p[j], 1e-300))
			}
			byAuthor[r.author] = append(byAuthor[r.author], documentScore{p, r.size})
		}
		groupTrials(batches, byAuthor)
	}
	model.confidence = fitRankConfidence(xs, model.rows)
	if model.confidence == nil {
		return nil
	}
	for n, ts := range batches {
		model.groups[n] = fitConfidence(ts)
	}
	return model
}
