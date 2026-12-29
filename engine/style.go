package engine

import (
	"maps"
	"math"
	"math/rand"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"unicode"
	"unicode/utf8"
)

// Mode changes the ranking of registered candidates only.
type Mode string

const (
	Style     Mode = "style"
	Practical Mode = "practical"
)

// Fold-averaged coefficients. PPM and per-author clustering had zero
// coefficients in both fits. Balance weighting was applied during fitting.
type coefficients struct{ near, graph, typo, repeat, topic, shortlist, frequency float64 }

var styleFit = coefficients{.76462102, 2.19744192, .60083524, .0755148, .178799, .85826011, 0}
var practicalFit = coefficients{0, 1.2141081, .14056875, .02021692, .14927566, .89540455, .88433806}

type vector map[string]float64

func (v vector) unit() {
	var n float64
	for _, k := range slices.Sorted(maps.Keys(v)) {
		x := v[k]
		n += x * x
	}
	if n > 0 {
		n = math.Sqrt(n)
		for k := range v {
			v[k] /= n
		}
	}
}
func (v vector) add(w vector) {
	for k, x := range w {
		v[k] += x
	}
}
func (v vector) cosine(w vector) float64 {
	var s float64
	for _, k := range slices.Sorted(maps.Keys(v)) {
		s += v[k] * w[k]
	}
	return s
}
func (v vector) logTF() {
	for k, x := range v {
		v[k] = math.Log1p(x)
	}
}
func (v vector) project(vocab vector) {
	for k := range v {
		if vocab[k] == 0 {
			delete(v, k)
		}
	}
	v.unit()
}

var nodePattern = regexp.MustCompile("[가-힣]+|[ㄱ-ㅎㅏ-ㅣ]+|[a-zA-Z]+|[0-9]+|[^\\s]|\\n")
var wordPattern = regexp.MustCompile("[가-힣]{2,}")

func structure(s string) vector {
	nodes := []string{"B"}
	for _, word := range nodePattern.FindAllString(s, -1) {
		r, _ := utf8.DecodeRuneInString(word)
		switch {
		case r >= '가' && r <= '힣':
			word = "H" + strconv.Itoa(min(utf8.RuneCountInString(word), 5))
		case r >= 'ㄱ' && r <= 'ㅣ':
			word = "J" + string(r) + strconv.Itoa(min(utf8.RuneCountInString(word), 3))
		case unicode.IsNumber(r):
			word = "N"
		case unicode.IsLetter(r):
			word = "L"
		case unicode.IsSpace(r) && r != '\n':
			continue
		}
		nodes = append(nodes, word)
	}
	nodes = append(nodes, "E")
	v := vector{}
	for i, a := range nodes {
		for k := 1; k <= 3 && i+k < len(nodes); k++ {
			v[strconv.Itoa(k)+a+" "+nodes[i+k]]++
		}
	}
	v.logTF()
	return v
}

// Spherical clustering of shortened Korean words. Only training texts
// participate, and a fixed seed keeps the topic partition reproducible.
func topicGroups(docs []Text) []int {
	vs := make([]vector, len(docs))
	df := vector{}
	for i, d := range docs {
		v := vector{}
		for _, w := range wordPattern.FindAllString(d.Body, -1) {
			if len(w) > 6 {
				w = w[:len(w)-3]
			} // Hangul syllables are three bytes each.
			v[w]++
		}
		for k := range v {
			df[k]++
		}
		vs[i] = v
	}
	for _, v := range vs {
		v.logTF()
		for k := range v {
			v[k] *= 1 + math.Log(float64(len(docs)+1)/(df[k]+1))
		}
		v.unit()
	}
	centers := make([]vector, min(len(docs), 16))
	for j, i := range rand.New(rand.NewSource(97)).Perm(len(docs))[:len(centers)] {
		centers[j] = vs[i]
	}
	labels := make([]int, len(docs))
	for range 6 {
		next := make([]vector, len(centers))
		for j := range next {
			next[j] = vector{}
		}
		for i, v := range vs {
			best, score := 0, 0.
			for j, c := range centers {
				if x := v.cosine(c); x > score+1e-12 {
					best, score = j, x
				}
			}
			labels[i] = best
			next[best].add(v)
		}
		for _, v := range next {
			v.unit()
		}
		centers = next
	}
	return labels
}

type gramHit struct {
	doc   int
	value float64
}
type gramIndex struct {
	idf  float64
	hits []gramHit
}
type authorStyle struct {
	graph, typo vector
	norm        float64
	start, end  int
}
type styleIndex struct {
	grams               map[string]*gramIndex
	authors             []authorStyle
	graphKeys, typoKeys vector
	keys                *keyboardIndex
	topics, threads     []int
}

// Boundary markers are used only for TF-IDF. Repetition uses interior
// substrings of 3–6 runes, once per document.
func substrings(s string) vector {
	r := []rune("^" + s + "$")
	v := vector{}
	for i := range r {
		for k := 2; k <= 6 && i+k <= len(r); k++ {
			if k == 6 && (i == 0 || i+k == len(r)) {
				continue
			}
			v[string(r[i:i+k])]++
		}
	}
	return v
}

func buildStyle(c *Corpus) *styleIndex {
	b := &styleIndex{grams: map[string]*gramIndex{}, graphKeys: vector{}, typoKeys: vector{}}
	var docs []Text
	for _, p := range c.People {
		if len(p.Texts) == 0 {
			continue
		}
		a := authorStyle{graph: vector{}, typo: vector{}, start: len(docs)}
		docs = append(docs, p.Texts...)
		a.end = len(docs)
		b.authors = append(b.authors, a)
	}
	b.keys = newKeyboardIndex(docs)
	b.topics = topicGroups(docs)
	threads := map[string]int{}
	norms := make([]float64, len(docs))
	for i, d := range docs {
		id := d.Meta["thread_id"]
		group := -1 - i // Legacy files have no thread identifier.
		if id != "" {
			if _, ok := threads[id]; !ok {
				threads[id] = len(threads)
			}
			group = threads[id]
		}
		b.threads = append(b.threads, group)
		for g, n := range substrings(d.Body) {
			t := b.grams[g]
			if t == nil {
				t = &gramIndex{}
				b.grams[g] = t
			}
			t.hits = append(t.hits, gramHit{i, math.Log1p(n)})
		}
	}
	for i := range b.authors {
		a := &b.authors[i]
		for _, d := range docs[a.start:a.end] {
			a.graph.add(structure(d.Body))
			a.typo.add(b.keys.patterns(d.Body))
		}
		b.graphKeys.add(a.graph)
		b.typoKeys.add(a.typo)
		a.graph.unit()
		a.typo.unit()
	}
	keys := slices.Sorted(maps.Keys(b.grams))
	for _, g := range keys {
		t := b.grams[g]
		if utf8.RuneCountInString(g) == 6 {
			if len(t.hits) < 2 {
				delete(b.grams, g)
			}
			continue
		}
		t.idf = 1 + math.Log(float64(len(docs)+1)/float64(len(t.hits)+1))
		for j, h := range t.hits {
			x := h.value * t.idf
			t.hits[j].value = x
			norms[h.doc] += x * x
		}
	}
	for i, x := range norms {
		norms[i] = math.Sqrt(x)
	}
	for _, g := range keys {
		t := b.grams[g]
		if t == nil || t.idf == 0 {
			continue
		}
		a, sum := 0, 0.
		for j, h := range t.hits {
			if h.doc >= b.authors[a].end {
				b.authors[a].norm += sum * sum
				sum = 0
				a = sort.Search(len(b.authors), func(i int) bool { return b.authors[i].end > h.doc })
			}
			x := h.value / norms[h.doc]
			t.hits[j].value = x
			sum += x
		}
		b.authors[a].norm += sum * sum
	}
	for i := range b.authors {
		a := &b.authors[i]
		a.norm = math.Sqrt(max(a.norm, 1e-12))
	}
	return b
}

func nearest3(values []float64) float64 {
	var x, y, z float64
	for _, v := range values {
		switch {
		case v > x:
			x, y, z = v, x, y
		case v > y:
			y, z = v, y
		case v > z:
			z = v
		}
	}
	return (x + y + z) / float64(2+min(len(values), 3))
}

func (b *styleIndex) scores(text string, p []float64, mode Mode) ([]float64, []float64) {
	w := styleFit
	if mode == Practical {
		w = practicalFit
	}
	n := len(p)
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return p[order[i]] > p[order[j]] })
	top := order[:min(20, n)]
	listed := make([]bool, n)
	for _, a := range top {
		listed[a] = true
	}
	graph, typo := structure(text), b.keys.patterns(text)
	graph.project(b.graphKeys)
	typo.project(b.typoKeys)
	query := substrings(text)
	for g, x := range query {
		if t := b.grams[g]; t != nil {
			query[g] = math.Log1p(x) * t.idf
		} else {
			delete(query, g)
		}
	}
	query.unit()
	sim := make([]float64, len(b.topics))
	repeat, topic, rerank := make([]float64, n), make([]float64, n), make([]float64, n)
	type match struct {
		a               int
		sum             float64
		repeated, multi bool
	}
	var matches []match
	for _, g := range slices.Sorted(maps.Keys(query)) {
		x := query[g]
		hits := b.grams[g].hits
		matches = matches[:0]
		count := 0
		for len(hits) > 0 {
			first := hits[0].doc
			a := sort.Search(n, func(j int) bool { return b.authors[j].end > first })
			m := match{a: a}
			for len(hits) > 0 && hits[0].doc < b.authors[a].end {
				h := hits[0]
				hits = hits[1:]
				sim[h.doc] += x * h.value
				m.sum += h.value
				m.repeated = m.repeated || b.threads[h.doc] != b.threads[first]
				m.multi = m.multi || b.topics[h.doc] != b.topics[first]
			}
			if listed[a] {
				count++
			}
			matches = append(matches, m)
		}
		rarity := math.Log(float64(len(top)+1) / float64(count+1))
		k := utf8.RuneCountInString(g)
		boost := math.Log(float64(n+1)/float64(len(matches)+1)) * float64(k) / 6
		for _, m := range matches {
			a := m.a
			if listed[a] {
				rerank[a] += x * rarity * m.sum / b.authors[a].norm
			}
			if k >= 3 && len(matches) <= 10 && m.repeated && g[0] != '^' && g[len(g)-1] != '$' {
				repeat[a] = max(repeat[a], boost)
				if m.multi {
					topic[a] = max(topic[a], boost)
				}
			}
		}
	}
	mean := 0.
	for _, a := range top {
		mean += rerank[a] / float64(len(top))
	}
	for _, a := range top {
		rerank[a] -= mean
	}
	style, prior := make([]float64, n), make([]float64, n)
	for i, a := range b.authors {
		style[i] = w.near*nearest3(sim[a.start:a.end]) + w.graph*graph.cosine(a.graph) + w.typo*typo.cosine(a.typo) + w.repeat*repeat[i] + w.topic*topic[i] + w.shortlist*rerank[i]
		prior[i] = w.frequency * math.Log(float64(a.end-a.start+5))
	}
	return style, prior
}
