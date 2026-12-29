package engine

import "math"

// 정답 후보만 가린 자가 시험에서는 그 사람만 쓰던 표현도 어휘에 남는다.
// 실제 명단 밖 작성자로 보정할 때는 처음 보는 습관과 글자 조합도 반영한다.
func (e *Engine) outsideFeatures(raw *rawDoc, d *doc, z, p []float64) []float64 {
	old := dot(openFeat(z, -1, d.size), e.open)
	best, entropy := 0., 0.
	for _, q := range p {
		best = math.Max(best, q)
		if q > 0 {
			entropy -= q * math.Log(q)
		}
	}
	n := float64(len(p))
	total := 0.
	for _, k := range e.Counts {
		total += float64(k)
	}
	l := math.Log1p(float64(d.size) / 30)
	f := []float64{1, math.Tanh(old / 3), best, entropy / math.Log(n), l, math.Log(n), math.Log(total / n)}
	unknown := 0.
	for _, h := range raw.h {
		if _, ok := e.v.ids[hashKey(gH0+int(h.area), h.name+"\x00"+h.val)]; !ok {
			unknown++
		}
	}
	f = append(f, math.Log1p(unknown))
	for _, g := range []int{gC1, gC2, gC3, gC4, gM2, gM3, gW} {
		f = append(f, float64(len(d.f[g]))/float64(max(1, len(raw.f[g]))))
	}
	return f
}

// TestOutsideFit에서 짝수 작성자만으로 학습한 보정 계수.
var outsideWeights = []float64{-0.39786648951361775, 1.0487578557491708, -0.1371323644243886, 0.9876330794646456, 0.022688112386593913, 0.0497592608579343, 0.18179534765512026, 0.30196079675854953, -0.43410580042606917, -0.06388125722128442, 0.4778657439859527, -1.0184050442899115, -0.026647912466775225, -0.4852373878251964, -0.058107764291676835}
