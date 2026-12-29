// Package engine 은 짧은 한국어 글의 작성자를 문체만으로 추정하는 핵심 엔진이다.
package engine

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Normalize 는 문체 정보를 건드리지 않고 표기 방식의 기술적 차이만 없앤다.
// (맥에서 분리된 자모, 윈도 줄바꿈, 보이지 않는 문자, 줄 끝 공백)
func Normalize(s string) string {
	s = norm.NFC.String(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\u00a0' || r == '\u3000' || r == '\t':
			b.WriteByte(' ')
		case r == '\ufeff' || r == '\u200b' || r == '\u2060' || r == '\u00ad':
		case r != '\n' && unicode.IsControl(r):
		default:
			b.WriteRune(r)
		}
	}
	lines := strings.Split(b.String(), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n ")
}

func isHangul(r rune) bool { return r >= 0xAC00 && r <= 0xD7A3 }
func isJamo(r rune) bool   { return r >= 0x3131 && r <= 0x3163 }
func isWordRune(r rune) bool {
	return isHangul(r) || isJamo(r) || unicode.IsLetter(r) || unicode.IsDigit(r)
}

var (
	choTab  = []rune("ㄱㄲㄴㄷㄸㄹㅁㅂㅃㅅㅆㅇㅈㅉㅊㅋㅌㅍㅎ")
	jungTab = []rune("ㅏㅐㅑㅒㅓㅔㅕㅖㅗㅘㅙㅚㅛㅜㅝㅞㅟㅠㅡㅢㅣ")
	jongTab = []rune("\x00ㄱㄲㄳㄴㄵㄶㄷㄹㄺㄻㄼㄽㄾㄿㅀㅁㅂㅄㅅㅆㅇㅈㅊㅋㅌㅍㅎ")
)

// split 은 음절을 초성·중성·종성으로 나눈다. 종성이 없으면 0.
func split(r rune) (cho, jung, jong rune) {
	n := r - 0xAC00
	return choTab[n/588], jungTab[n%588/28], jongTab[n%28]
}

func jong(r rune) rune {
	if !isHangul(r) {
		return 0
	}
	return jongTab[(r-0xAC00)%28]
}

func toJamo(rs []rune) []rune {
	out := make([]rune, 0, len(rs)*3)
	for _, r := range rs {
		if isHangul(r) {
			a, b, c := split(r)
			out = append(out, a, b)
			if c != 0 {
				out = append(out, c)
			}
		} else {
			out = append(out, r)
		}
	}
	return out
}

// mask 는 내용어를 지우고 문체의 뼈대만 남긴다.
// 한글 덩어리는 끝 두 음절(조사·어미가 있는 자리)만 남기고 '가'로, 로마자는 A/a, 숫자는 0.
func mask(rs []rune) []rune {
	out := make([]rune, len(rs))
	for i := 0; i < len(rs); {
		if !isHangul(rs[i]) {
			r := rs[i]
			switch {
			case unicode.IsDigit(r):
				r = '0'
			case r < 128 && unicode.IsUpper(r):
				r = 'A'
			case r < 128 && unicode.IsLower(r):
				r = 'a'
			}
			out[i] = r
			i++
			continue
		}
		j := i
		for j < len(rs) && isHangul(rs[j]) {
			j++
		}
		keep := 2
		if j-i <= 2 {
			keep = 1
		}
		for k := i; k < j; k++ {
			if k >= j-keep {
				out[k] = rs[k]
			} else {
				out[k] = '가'
			}
		}
		i = j
	}
	return out
}

// sentence 는 문장 하나와 그 끝 모양이다.
type sentence struct {
	body []rune // 끝 부호·웃음 표시를 뺀 본문
	tail string // 끝 부호·웃음 표시(공백 포함)
	nl   int    // 뒤따르는 줄바꿈 수
	last bool
}

func isTailRune(r rune) bool {
	switch r {
	case '.', '…', '!', '?', '~', ';', '^', 'ㅋ', 'ㅎ', 'ㅠ', 'ㅜ', '！', '？', '。', '-', '♥', '♡', '*':
		return true
	}
	return r >= 0x1F300 && r <= 0x1FAFF
}

func splitSentences(rs []rune) []sentence {
	var out []sentence
	start := 0
	n := len(rs)
	emit := func(bodyEnd, tailEnd, nl, next int) {
		b := []rune(strings.TrimSpace(string(rs[start:bodyEnd])))
		if len(b) > 0 {
			out = append(out, sentence{body: b, tail: string(rs[bodyEnd:tailEnd]), nl: nl})
		} else if nl > 0 && len(out) > 0 {
			out[len(out)-1].nl += nl
		}
		start = next
	}
	i := 0
	for i < n {
		r := rs[i]
		if r == '\n' {
			j := i
			for j < n && rs[j] == '\n' {
				j++
			}
			emit(i, i, j-i, j)
			i = j
			continue
		}
		if !isTailRune(r) || (r == '.' && i > 0 && i+1 < n && unicode.IsDigit(rs[i-1]) && unicode.IsDigit(rs[i+1])) || r == '-' || r == '*' {
			i++
			continue
		}
		j := i
		for j < n && (isTailRune(rs[j]) || (rs[j] == ' ' && j+1 < n && isTailRune(rs[j+1]))) {
			j++
		}
		k := j
		for k < n && rs[k] == ' ' {
			k++
		}
		nl := 0
		for k < n && rs[k] == '\n' {
			nl++
			k++
		}
		b := i
		for b > start && rs[b-1] == ' ' {
			b--
		}
		emit(b, j, nl, k)
		if k == i {
			k++
		}
		i = k
	}
	if start < n {
		emit(n, n, 0, n)
	}
	if len(out) > 0 {
		out[len(out)-1].last = true
	}
	return out
}
