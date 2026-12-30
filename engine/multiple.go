package engine

import (
	"math"
	"sort"
)

// 각 글의 문체를 독립적으로 분석한다. 로그 점수의 평균을 쓰면 같은
// 작성 빈도 가중치가 글의 개수만큼 거듭 곱해지지 않는다.
type documentScore struct {
	logs []float64
	size int
}

func authorPositions(names []string) map[string]int {
	positions := make(map[string]int, len(names))
	for i, name := range names {
		positions[name] = i
	}
	return positions
}

func scoreDocument(r *Result, positions map[string]int) documentScore {
	d := documentScore{make([]float64, len(positions)), r.Size}
	for _, c := range r.Cands {
		d.logs[positions[c.Name]] = math.Log(max(c.P, 1e-300))
	}
	return d
}

func pooledScores(docs []documentScore) ([]float64, int) {
	logits := make([]float64, len(docs[0].logs))
	size := 0
	for _, d := range docs {
		size += d.size
		for i, x := range d.logs {
			logits[i] += x
		}
	}
	for i := range logits {
		logits[i] /= float64(len(docs))
	}
	return softmax(logits), size
}

// 같은 시험 묶음에서 같은 작성자의 글만 합친다. 한 글은 같은 건수의
// 시험에 한 번만 쓴다. 30세트를 만들 수 없는 큰 건수는 추정하지 않는다.
func groupTrials(rows map[int][]trial, byAuthor [][]documentScore) {
	for a, docs := range byAuthor {
		for n := 2; n <= min(len(docs), maxQuiz/minCalibration); n++ {
			for i := 0; i+n <= len(docs); i += n {
				p, size := pooledScores(docs[i : i+n])
				best := 0
				for j, v := range p {
					if v > p[best] {
						best = j
					}
				}
				rows[n] = append(rows[n], trial{p[best], size, best == a})
			}
		}
	}
}

// AnalyzeMany 는 각 칸을 같은 작성자가 쓴 독립된 글로 취급한다.
func (e *Engine) AnalyzeMany(texts []string, mode Mode) *Result {
	return e.analyzeBatch(texts, mode, false)
}

// Compare는 두 방식에서 같은 원본 점수와 근거를 공유한다.
func (e *Engine) Compare(texts []string, mode Mode) *Result {
	return e.analyzeBatch(texts, mode, true)
}
func (e *Engine) analyzeBatch(texts []string, mode Mode, compare bool) *Result {
	var inputs []string
	for _, s := range texts {
		if t := Normalize(s); t != "" {
			inputs = append(inputs, t)
		}
	}
	if len(inputs) == 0 {
		return e.AnalyzeMode("", mode)
	}
	if len(inputs) == 1 {
		r := e.AnalyzeMode(inputs[0], mode)
		if compare {
			e.applyRank(r, inputs, nil)
		}
		return r
	}
	if mode != Practical {
		mode = Style
	}
	n := len(inputs)
	out := &Result{Mode: mode, Documents: n, Cands: make([]Candidate, len(e.Names))}
	positions := authorPositions(e.Names)
	docs := make([]documentScore, 0, n)
	for j, s := range inputs {
		r := e.analyze(s, mode, true)
		out.HasOpen = r.HasOpen
		out.Outside += r.Outside / float64(n)
		docs = append(docs, scoreDocument(r, positions))
		for _, c := range r.Cands {
			dest := &out.Cands[positions[c.Name]]
			if j == 0 {
				dest.Name = c.Name
				dest.Areas = make([]AreaVal, len(c.Areas))
			}
			for k, v := range c.Areas {
				dest.Areas[k].Name = v.Name
				dest.Areas[k].V += v.V / float64(n)
			}
			// 구체적인 예시는 해당 후보가 가장 높은 점수를 받은 글에서 가져온다.
			if j == 0 || c.P > dest.P {
				dest.P = c.P
				dest.Example = j + 1
				dest.For, dest.Anti, dest.Words = c.For, c.Anti, c.Words
			}
		}
	}
	p, total := pooledScores(docs)
	out.Size = total
	for i := range out.Cands {
		out.Cands[i].P = p[i]
	}
	sort.SliceStable(out.Cands, func(i, j int) bool { return out.Cands[i].P > out.Cands[j].P })
	cal := e.conf[mode].groups[n]
	out.Confidence = cal.predict(out.Cands[0].P, out.Cands[1].P, total)
	if total < 20 {
		out.Notes = append(out.Notes, "입력한 글의 총 길이가 20자 미만입니다. 순위는 참고용으로만 보세요.")
	}
	if compare {
		e.applyRank(out, inputs, docs)
	}
	return out
}
