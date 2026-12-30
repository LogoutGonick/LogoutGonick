package engine

import (
	"math"
	"sort"
)

func (e *Engine) AdvancedModes() map[Mode]bool {
	return map[Mode]bool{Style: e.embedding != nil && e.advanced[Style] != nil, Practical: e.embedding != nil && e.advanced[Practical] != nil}
}

func (e *Engine) applyRank(out *Result, inputs []string, docs []documentScore) {
	if len(out.Cands) < 2 {
		return
	}
	ref := &Comparison{Confidence: out.Confidence}
	out.Comparison = ref
	for _, c := range out.Cands {
		ref.Ranking = append(ref.Ranking, RankEntry{c.Name, c.P})
	}
	model := e.advanced[out.Mode]
	if model == nil || e.embedding == nil {
		return
	}
	positions := authorPositions(e.Names)
	if docs == nil {
		docs = []documentScore{scoreDocument(out, positions)}
	}
	k, _ := candidateLimits(out.Mode, len(e.Names))
	var prob, x []float64
	for i, t := range inputs {
		r := rankQuiz{author: -1, p: make([]float64, len(e.Names)), size: docs[i].size}
		for j, v := range docs[i].logs {
			r.p[j] = math.Exp(v)
		}
		r.latent, r.twin = e.embedding.encode(t)
		q := model.history.input(r, k, e.embedding)
		prob, x = rerankScores(r.p, q, model.weights, r.size)
		for j, v := range prob {
			docs[i].logs[j] = math.Log(max(v, 1e-300))
		}
	}
	if len(inputs) > 1 {
		prob, _ = pooledScores(docs)
	}
	for i, c := range out.Cands {
		out.Cands[i].P = prob[positions[c.Name]]
	}
	sort.SliceStable(out.Cands, func(i, j int) bool { return out.Cands[i].P > out.Cands[j].P })
	first, second := out.Cands[0].P, out.Cands[1].P
	if len(inputs) > 1 {
		cal := model.groups[len(inputs)]
		out.Confidence = cal.predict(first, second, out.Size)
	} else {
		cal := calibration{rows: model.rows}
		conf := cal.predict(first, second, out.Size)
		estimate := sigmoid(model.confidence[0] + dot(x, model.confidence[1:]))
		conf.Estimate = &estimate
		conf.Grade = grade(estimate)
		out.Confidence = conf
	}
	ref.Active = true
}
