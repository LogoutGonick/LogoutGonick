package engine

import (
	"math"
	"strings"
	"unicode"
)

// Use only frequent training words as possible intended spellings.
// These are keyboard edit patterns, not confirmed spelling errors.
func keySequence(word string) string {
	const initial = "rRseEfaqQtTdwWczxvg"
	vowels := [...]string{"k", "o", "i", "O", "j", "p", "u", "P", "h", "hk", "ho", "hl", "y", "n", "nj", "np", "nl", "b", "m", "ml", "l"}
	final := [...]string{"", "r", "R", "rt", "s", "sw", "sg", "e", "f", "fr", "fa", "fq", "ft", "fx", "fv", "fg", "a", "q", "qt", "t", "T", "d", "w", "c", "z", "x", "v", "g"}
	var out strings.Builder
	for _, r := range word {
		u := r - '가'
		out.WriteByte(initial[u/588])
		out.WriteString(vowels[u/28%21])
		out.WriteString(final[u%28])
	}
	return out.String()
}

type deletion struct {
	position, count int
	key             byte
}
type keyboardIndex struct {
	counts, frequent map[string]int
	removed          map[string][]deletion
}

func newKeyboardIndex(docs []Text) *keyboardIndex {
	b := &keyboardIndex{map[string]int{}, map[string]int{}, map[string][]deletion{}}
	for _, d := range docs {
		for _, w := range wordPattern.FindAllString(d.Body, -1) {
			b.counts[w]++
		}
	}
	for w, n := range b.counts {
		if n < 4 || len(w) > 3*64 {
			continue
		}
		k := keySequence(w)
		if len(k) < 5 {
			continue
		}
		b.frequent[k] = n
		for j := range k {
			h := k[:j] + k[j+1:]
			b.removed[h] = append(b.removed[h], deletion{j, n, k[j]})
		}
	}
	return b
}
func keyPosition(x byte) (float64, float64) {
	for i, row := range []string{"qwertyuiop", "asdfghjkl", "zxcvbnm"} {
		if j := strings.IndexByte(row, byte(unicode.ToLower(rune(x)))); j >= 0 {
			return float64(j) + [...]float64{0, .25, .75}[i], float64(i)
		}
	}
	return 0, 0
}

func (b *keyboardIndex) pattern(w string) string {
	// Bound the cost of deletion variants on unbroken pasted text.
	if len(w) > 3*64 {
		return ""
	}
	k := keySequence(w)
	best, pattern := 0, ""
	consider := func(n int, p string) {
		if n > best || n == best && p > pattern {
			best, pattern = n, p
		}
	}
	for _, d := range b.removed[k] {
		consider(d.count, "drop"+string(d.key))
	}
	for j := range k {
		h := k[:j] + k[j+1:]
		if n := b.frequent[h]; n > 0 {
			consider(n, "extra"+string(k[j]))
		}
		for _, d := range b.removed[h] {
			if j != d.position || k[j] == d.key {
				continue
			}
			x, y := keyPosition(k[j])
			u, v := keyPosition(d.key)
			if math.Hypot(x-u, y-v) <= 1.32 {
				consider(d.count, "near"+string(d.key)+string(k[j]))
			}
		}
	}
	if best >= 4*max(1, b.counts[w]) {
		return pattern
	}
	return ""
}
func (b *keyboardIndex) patterns(s string) vector {
	v := vector{}
	for _, w := range wordPattern.FindAllString(s, -1) {
		if p := b.pattern(w); p != "" {
			v[p]++
		}
	}
	v.logTF()
	return v
}
