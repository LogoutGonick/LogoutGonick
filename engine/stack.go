package engine

import "math"

// 묶음별 점수를 하나의 확률로 합치는 단계.
// 글이 길수록 로그 가능도비가 커지므로 길이로 눌러 준 값도 함께 쓴다.

const nComp = nGroup + 1 // 묶음 점수 + 선형 분류기

const nFeat = nComp + nComp

// comps 는 작성자별 결합 입력이다. x[a][k]
func (m *model) comps(d *doc) [][]float64 { return m.compsParts(d, []*doc{d}) }

// compsParts 에서 분류기는 조각마다 채점해 평균을 낸다.
func (m *model) compsParts(d *doc, parts []*doc) [][]float64 {
	x := make([][]float64, m.A)
	s := make([][]float64, m.A)
	for a := range x {
		x[a] = make([]float64, nFeat)
		s[a] = make([]float64, nGroup)
	}
	m.scoreGroups(d, s)
	sv := make([]float64, m.A)
	if m.w != nil {
		t := make([]float64, m.A)
		for _, p := range parts {
			m.scoreSVM(p, t)
			for a := range t {
				sv[a] += t[a] / float64(len(parts))
			}
		}
	}
	L := float64(d.size)
	r1 := 1 / math.Sqrt(1+L/30)
	r2 := 1 / (1 + L/30)
	for a := range x {
		for g := 0; g < nGroup; g++ {
			x[a][g] = s[a][g] * r1 / 5
			x[a][nComp+g] = s[a][g] * r2 / 5
		}
		x[a][nGroup] = sv[a] * 3
		x[a][nComp+nGroup] = sv[a] * 3 / r1
	}
	return x
}

type sample struct {
	x [][]float64
	y int
	w float64

	size int
}

func softmax(z []float64) []float64 {
	mx := math.Inf(-1)
	for _, v := range z {
		mx = math.Max(mx, v)
	}
	p := make([]float64, len(z))
	s := 0.0
	for i, v := range z {
		p[i] = math.Exp(v - mx)
		s += p[i]
	}
	for i := range p {
		p[i] /= s
	}
	return p
}

func logits(x [][]float64, w []float64) []float64 {
	z := make([]float64, len(x))
	for a := range x {
		for k, v := range x[a] {
			z[a] += v * w[k]
		}
	}
	return z
}

// fitStack 은 조건부 로짓으로 결합 가중치를 학습한다. 가중치는 0 이상, prior 쪽으로 당긴다.
func fitStack(S []sample, prior []float64, lam float64, iters int) []float64 {
	n := len(prior)
	w := append([]float64(nil), prior...)
	m1 := make([]float64, n)
	m2 := make([]float64, n)
	W := 0.0
	for i := range S {
		W += S[i].w
	}
	const chunks = 16
	for it := 1; it <= iters; it++ {
		gs := make([][]float64, chunks)
		parallel(chunks, func(c int) {
			g := make([]float64, n)
			for i := c; i < len(S); i += chunks {
				s := &S[i]
				p := softmax(logits(s.x, w))
				for a := range s.x {
					e := p[a]
					if a == s.y {
						e--
					}
					e *= s.w
					for k, v := range s.x[a] {
						g[k] += e * v
					}
				}
			}
			gs[c] = g
		})
		lr := 0.03 * (1 - 0.9*float64(it)/float64(iters))
		for k := 0; k < n; k++ {
			g := lam * (w[k] - prior[k])
			for c := range gs {
				g += gs[c][k] / W
			}
			m1[k] = 0.9*m1[k] + 0.1*g
			m2[k] = 0.99*m2[k] + 0.01*g*g
			w[k] -= lr * (m1[k] / (1 - math.Pow(0.9, float64(it)))) / (math.Sqrt(m2[k]/(1-math.Pow(0.99, float64(it)))) + 1e-8)
			if w[k] < 0 {
				w[k] = 0
			}
		}
	}
	return w
}
