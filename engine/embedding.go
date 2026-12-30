package engine

import (
	"math"
	"math/rand"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"gonum.org/v1/gonum/mat"
)

var hangulRun = regexp.MustCompile("[가-힣]+")
var wordURL = regexp.MustCompile(`https?://\S+`)

// 문체 조각은 어절 뒤 두 음절, 자모, 기호와 공백을 남긴다.
func styleGrams(text string) map[string]int {
	s := wordURL.ReplaceAllString(norm.NFC.String(text), "URL")
	ends := []string{}
	s = hangulRun.ReplaceAllStringFunc(s, func(w string) string {
		r := []rune(w)
		tail := string(r[max(0, len(r)-2):])
		ends = append(ends, tail)
		return strings.Repeat("가", min(4, max(0, len(r)-2))) + tail
	})
	s = strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return '0'
		}
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return 'A'
		}
		return r
	}, s)
	shape := strings.Map(func(r rune) rune {
		if r >= '가' && r <= '힣' {
			return '가'
		}
		return r
	}, s)
	out := map[string]int{}
	add := func(prefix, t string, lo, hi int) {
		r := []rune(t)
		for n := lo; n <= hi; n++ {
			for i := 0; i+n <= len(r); i++ {
				out[prefix+string(r[i:i+n])]++
			}
		}
	}
	add("s", "^"+s+"$", 2, 4)
	add("p", "^"+shape+"$", 2, 5)
	add("e", strings.Join(ends, "|"), 1, 3)
	add("j", norm.NFD.String(s), 3, 4)
	return out
}

type gramWeight struct {
	id    int
	value float64
}
type embedding struct {
	dict           map[string]gramWeight
	basis          *mat.Dense
	first, second  *mat.Dense
	centers, twins [][]float64
}

func normalized(x []float64) []float64 {
	l := max(1e-7, math.Sqrt(dot(x, x)))
	for i := range x {
		x[i] /= l
	}
	return x
}
func (e *embedding) vector(g map[string]int) []gramWeight {
	var row []gramWeight
	for k, v := range g {
		if w, ok := e.dict[k]; ok {
			w.value *= 1 + math.Log(float64(v))
			row = append(row, w)
		}
	}
	sort.Slice(row, func(i, j int) bool { return row[i].id < row[j].id })
	var l float64
	for _, w := range row {
		l += w.value * w.value
	}
	for i := range row {
		row[i].value /= math.Sqrt(l)
	}
	return row
}
func projectRow(dst []float64, row []gramWeight, basis *mat.Dense) {
	for _, w := range row {
		v := basis.RawRowView(w.id)
		for j := range dst {
			dst[j] += w.value * v[j]
		}
	}
}
func (e *embedding) encode(t string) ([]float64, []float64) {
	_, d := e.basis.Dims()
	x := make([]float64, d)
	projectRow(x, e.vector(styleGrams(t)), e.basis)
	normalized(x)
	_, y, _ := e.forward(mat.NewDense(1, d, x))
	return x, y.RawRowView(0)
}

// 희소 TF-IDF 행렬의 무작위 부분공간 반복. 문서 수 제곱 크기의 행렬은 만들지 않는다.
func lsaProjection(rows [][]gramWeight, vocab int, rng *rand.Rand) *mat.Dense {
	n := len(rows)
	r := min(112, n, vocab)
	d := min(96, r)
	q := mat.NewDense(n, r, nil)
	for i := range q.RawMatrix().Data {
		q.RawMatrix().Data[i] = rng.NormFloat64()
	}
	m := mat.NewDense(vocab, r, nil)
	for iter := 0; iter < 4; iter++ {
		m.Zero()
		for i, row := range rows {
			v := q.RawRowView(i)
			for _, w := range row {
				dst := m.RawRowView(w.id)
				for j := range dst {
					dst[j] += v[j] * w.value
				}
			}
		}
		if iter == 3 {
			break
		}
		q.Zero()
		parallel(n, func(i int) { projectRow(q.RawRowView(i), rows[i], m) })
		// 얇은 QR 분해만 필요하다.
		var svd mat.SVD
		if !svd.Factorize(q, mat.SVDThinU) {
			return nil
		}
		svd.UTo(q)
	}
	var gram mat.SymDense
	gram.SymOuterK(1, m.T())
	var eig mat.EigenSym
	if !eig.Factorize(&gram, true) {
		return nil
	}
	var v mat.Dense
	eig.VectorsTo(&v)
	values := eig.Values(nil)
	for i := 0; i < r; i++ {
		row := v.RawRowView(i)
		for j := r - d; j < r; j++ {
			row[j] /= math.Pow(max(1e-6, values[j]), .75)
		}
	}
	var basis mat.Dense
	basis.Mul(m, v.Slice(0, r, r-d, r))
	return &basis
}

func trainEmbedding(c *Corpus, names []string, seed int64) *embedding {
	pos := authorPositions(names)
	var labels []int
	var words []map[string]int
	df := map[string]int{}
	for _, p := range c.People {
		for _, t := range p.Texts {
			g := styleGrams(t.Body)
			for k := range g {
				df[k]++
			}
			words = append(words, g)
			labels = append(labels, pos[p.Name])
		}
	}
	var keys []string
	for k, n := range df {
		if n >= 3 {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	sort.Strings(keys)
	e := &embedding{dict: map[string]gramWeight{}}
	for i, k := range keys {
		e.dict[k] = gramWeight{i, 1 + math.Log(float64(len(labels)+1)/float64(1+df[k]))}
	}
	rows := make([][]gramWeight, len(labels))
	parallel(len(rows), func(i int) { rows[i] = e.vector(words[i]); words[i] = nil })
	rng := rand.New(rand.NewSource(seed))
	e.basis = lsaProjection(rows, len(keys), rng)
	if e.basis == nil {
		return nil
	}
	_, d := e.basis.Dims()
	X := mat.NewDense(len(rows), d, nil)
	for i, row := range rows {
		v := X.RawRowView(i)
		projectRow(v, row, e.basis)
		normalized(v)
	}
	if !e.trainPairs(X, labels, len(names), rng) {
		return nil
	}
	_, Y, _ := e.forward(X)
	centers := func(x *mat.Dense) [][]float64 {
		_, dim := x.Dims()
		out := make([][]float64, len(names))
		for i := range out {
			out[i] = make([]float64, dim)
		}
		for i, a := range labels {
			for j, v := range x.RawRowView(i) {
				out[a][j] += v
			}
		}
		for i := range out {
			normalized(out[i])
		}
		return out
	}
	e.centers, e.twins = centers(X), centers(Y)
	return e
}
func (e *embedding) forward(x *mat.Dense) (*mat.Dense, *mat.Dense, []float64) {
	var h, z mat.Dense
	h.Mul(x, e.first)
	for i, t := range h.RawMatrix().Data {
		h.RawMatrix().Data[i] = math.Tanh(t)
	}
	z.Mul(&h, e.second)
	n, _ := x.Dims()
	length := make([]float64, n)
	for i := range length {
		v := z.RawRowView(i)
		length[i] = max(1e-6, math.Sqrt(dot(v, v)))
		for j := range v {
			v[j] /= length[i]
		}
	}
	return &h, &z, length
}

// 같은 작성자와 다른 작성자 쌍을 균등하게 뽑아 공유 인코더의 코사인 점수를 학습한다.
func (e *embedding) trainPairs(X *mat.Dense, labels []int, authors int, rng *rand.Rand) bool {
	groups := make([][]int, authors)
	for i, a := range labels {
		groups[a] = append(groups[a], i)
	}
	var valid []int
	for i, a := range labels {
		if len(groups[a]) >= 2 {
			valid = append(valid, i)
		}
	}
	if len(valid) == 0 || authors < 2 {
		return false
	}
	_, d := X.Dims()
	e.first = mat.NewDense(d, 80, nil)
	e.second = mat.NewDense(80, 48, nil)
	weights := []*mat.Dense{e.first, e.second}
	var m, v [2][]float64
	for i, w := range weights {
		data := w.RawMatrix().Data
		m[i] = make([]float64, len(data))
		v[i] = make([]float64, len(data))
		for j := range data {
			data[j] = rng.NormFloat64() * []float64{.18, .13}[i]
		}
	}
	batch := min(256, len(labels))
	u := mat.NewDense(3*batch, d, nil)
	for step := 1; step <= 160; step++ {
		for i := 0; i < batch; i++ {
			a := valid[rng.Intn(len(valid))]
			g := groups[labels[a]]
			b := a
			for b == a {
				b = g[rng.Intn(len(g))]
			}
			c := a
			for labels[c] == labels[a] {
				c = rng.Intn(len(labels))
			}
			for j, row := range []int{a, b, c} {
				copy(u.RawRowView(i+j*batch), X.RawRowView(row))
			}
		}
		h, o, l := e.forward(u)
		dz := mat.NewDense(3*batch, 48, nil)
		for i := 0; i < batch; i++ {
			for k := 1; k <= 2; k++ {
				j := i + k*batch
				left, right := o.RawRowView(i), o.RawRowView(j)
				g := sigmoid(5 * (dot(left, right) - .12))
				if k == 1 {
					g--
				}
				g *= 5 / float64(2*batch)
				a, b := dz.RawRowView(i), dz.RawRowView(j)
				for t := range a {
					a[t] += right[t] * g
					b[t] += left[t] * g
				}
			}
		}
		for i, length := range l {
			a, b := dz.RawRowView(i), o.RawRowView(i)
			proj := dot(a, b)
			for j := range a {
				a[j] = (a[j] - proj*b[j]) / length
			}
		}
		var dh, g1, g2 mat.Dense
		dh.Mul(dz, e.second.T())
		for i, t := range h.RawMatrix().Data {
			dh.RawMatrix().Data[i] *= 1 - t*t
		}
		g1.Mul(u.T(), &dh)
		g2.Mul(h.T(), dz)
		for i, grad := range []*mat.Dense{&g1, &g2} {
			w := weights[i].RawMatrix().Data
			mc, vc := 1-math.Pow(.9, float64(step)), 1-math.Pow(.999, float64(step))
			for j, t := range grad.RawMatrix().Data {
				m[i][j] = .9*m[i][j] + .1*t
				v[i][j] = .999*v[i][j] + .001*t*t
				w[j] -= .002 * (m[i][j] / mc) / (math.Sqrt(v[i][j]/vc) + 1e-7)
			}
		}
	}
	return true
}
