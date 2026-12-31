package engine

import (
	"math"
	"strings"
	"unicode"
)

// 각 교차검증 폴드에서 학습에 쓰는 문서만 집계한다.
func newLatinProfile(texts []Text) latinProfile {
	p := latinProfile{n: float64(len(texts)), hits: make(map[string]float64)}
	for _, t := range texts {
		for _, f := range latinFeatures(t.Body) {
			p.hits[f]++
		}
	}
	return p
}

type latinProfile struct {
	n    float64
	hits map[string]float64
}

// 철자와 숫자 값은 저장하지 않고 문서마다 같은 특징은 한 번만 센다.
func latinFeatures(s string) []string {
	rs := []rune(s)
	kind := func(i int) byte {
		if i < 0 || i >= len(rs) {
			return '#'
		}
		r := rs[i]
		switch {
		case unicode.Is(unicode.Latin, r):
			if unicode.IsUpper(r) || unicode.IsTitle(r) {
				return 'X'
			}
			return 'x'
		case unicode.IsDigit(r):
			return '0'
		case unicode.IsSpace(r):
			return '_'
		case unicode.Is(unicode.Hangul, r):
			return 'K'
		}
		return '.'
	}
	var out []string
	seen := map[string]bool{}
	add := func(f string) {
		if !seen[f] {
			out = append(out, f)
			seen[f] = true
		}
	}
	for i := 0; i < len(rs); {
		j := i
		for j < len(rs) && strings.ContainsRune("Xx0", rune(kind(j))) {
			j++
		}
		if i == j {
			i++
			continue
		}
		b := make([]byte, j-i)
		for k := range b {
			b[k] = kind(i + k)
		}
		w := string(b)
		if strings.ContainsAny(w, "Xx") {
			add("shape" + w)
			add("boundary" + string([]byte{kind(i - 1), kind(j)}))
			add("left" + string(kind(i-1)))
			add("right" + string(kind(j)))
			if strings.Contains(w, "0") {
				add("mixed")
			}
			if kind(i-1) == '_' && kind(i-2) == '0' || kind(j) == '_' && kind(j+1) == '0' {
				add("spaceDigit")
			}
			letters := strings.ReplaceAll(w, "0", "")
			switch {
			case !strings.Contains(letters, "x"):
				add("upper")
			case !strings.Contains(letters, "X"):
				add("lower")
			case letters[0] == 'X' && !strings.Contains(letters[1:], "X"):
				add("title")
			default:
				add("other")
			}
		}
		i = j
	}
	if len(out) > 0 {
		add("latin")
	}
	return out
}
func (e *Engine) addLatin(s string, style []float64, mode Mode) {
	fs := latinFeatures(s)
	if len(fs) == 0 {
		return
	}
	weight := 0.5
	if mode == Practical {
		weight = 0.1
	}
	n := float64(len(style))
	v := make([]float64, len(style))
	for _, f := range fs {
		count, total := 0., 0.
		for _, a := range e.latin {
			count += a.hits[f]
			total += a.n
		}
		if count < 2 || count == total {
			continue
		}
		// 전체 출현율로 가상 문서 10건만큼 평활화한다.
		rate := count / total
		for i, a := range e.latin {
			v[i] += math.Log((a.hits[f] + 10*rate) / (a.n + 10) / rate)
		}
	}
	// 후보 간 표준화 후 극단적인 값이 순위를 지배하지 않게 제한한다.
	mean, variance := 0., 0.
	for _, x := range v {
		mean += x / n
	}
	for _, x := range v {
		variance += (x - mean) * (x - mean) / n
	}
	if variance < 1e-10 {
		return
	}
	for i, x := range v {
		style[i] += weight * max(-2.5, min(2.5, (x-mean)/math.Sqrt(variance)))
	}
}
