package engine

import (
	"regexp"
	"strings"
	"unicode"
)

// 저장된 원문, 정보 줄과 계정명은 수정하지 않고 분석할 본문만 정리한다.
const linkDot = `[ \t]*(?:[.．。｡]|\[\.\]|\(\.\)|닷)[ \t]*`
const linkPath = `(?::[0-9]{1,5})?(?:[/?#][^\s<>"'()\[\]{}]*)?`
const labelPart = `[a-z0-9][a-z0-9_-]*`

var (
	mediaLine     = regexp.MustCompile(`^\s*\[(?:동영상|영상|유튜브|이미지|사진|이모티콘)\]\s*$`)
	webLink       = regexp.MustCompile(`(?i)www[0-9]*[.．。｡](?:[a-z0-9-]+[.．。｡])+[a-z]{2,63}\b` + linkPath)
	mediaTag      = regexp.MustCompile(`(?i)</?(?:iframe|video|source|embed|object|img|audio|track)\b[^>]*>|\[디시콘\]`)
	schemeLink    = regexp.MustCompile(`(?i)(?:h[tx]{2}ps?|ftp)[ \t]*[:：][ \t]*[/／]{2}[ \t]*[^\s<>"'()\[\]{}]+`)
	domainLink    = regexp.MustCompile(`(?i)(?:[a-z0-9._%+-]+@)?(?:오pen|오픈|유튜브|카카오|유outu|` + labelPart + `)(?:` + linkDot + labelPart + `)*` + linkDot + `(?:com|net|org|co|kr|io|tv|be|gg|ly|me|to|gl|cc|ai|app|dev|xyz|info|biz|link|site|cloud|shop|blog|news|video|live|studio|us|jp|uk|ru|cn|de|fr|ca|au|in|it|eu|edu|gov|mil|pro|online)\b` + linkPath)
	latinToken    = regexp.MustCompile(`[\p{Latin}]+(?:['’-][\p{Latin}]+)*`)
	invisibleLink = strings.NewReplacer("\u200c", "", "\u200d", "", "\u200e", "", "\u200f", "")
)

// 링크 앞뒤의 한글이 붙지 않도록 단어 사이에 공백 하나를 남긴다.
func removePieces(s string, re *regexp.Regexp) string {
	hits := re.FindAllStringIndex(s, -1)
	if len(hits) == 0 {
		return s
	}
	var b strings.Builder
	offset := 0
	for _, hit := range hits {
		start, end := hit[0], hit[1]
		// 목록 번호와 다음 영단어를 도메인으로 인식하지 않는다.
		if re == domainLink {
			host := strings.SplitN(s[start:end], "/", 2)[0]
			if strings.Count(host, ".") == 1 && strings.Contains(host, ". ") {
				left, _, _ := strings.Cut(host, ".")
				if strings.Trim(left, "0123456789 ") == "" || len(strings.TrimSpace(left)) == 1 {
					continue
				}
			}
		}
		if start < offset {
			continue
		}
		if start > 0 && s[start-1] == ' ' {
			for end < len(s) && s[end] == ' ' {
				end++
			}
		}
		b.WriteString(s[offset:start])
		if start > 0 && end < len(s) && s[start-1] != ' ' && s[end] != ' ' && s[start-1] != '\n' && s[end] != '\n' {
			b.WriteByte(' ')
		}
		offset = end
	}
	b.WriteString(s[offset:])
	return b.String()
}

func AnalysisText(s string, excludeLatin bool) string {
	s = Normalize(s)
	if strings.Contains(s, "<") && strings.Contains(s, "\n") {
		s = Normalize(removePieces(s, mediaTag))
	}
	if !strings.ContainsAny(s, ".．。｡:：닷[<\u200c\u200d\u200e\u200f") && !excludeLatin {
		return s
	}
	lines := strings.Split(s, "\n")
	kept := lines[:0]
	for _, line := range lines {
		if mediaLine.MatchString(line) {
			continue
		}
		t := line
		if strings.ContainsAny(t, ".．。｡:：닷[<") {
			t = removePieces(t, mediaTag)
			if strings.ContainsAny(t, "\u200c\u200d\u200e\u200f") {
				compact := invisibleLink.Replace(t)
				if domainLink.MatchString(compact) || schemeLink.MatchString(compact) {
					t = compact
				}
			}
			t = removePieces(t, schemeLink)
			t = removePieces(t, webLink)
			t = removePieces(t, domainLink)
		}
		if excludeLatin {
			t = removePieces(t, latinToken)
		}
		if t != line {
			t = strings.TrimSpace(t)
			if t == "" {
				continue
			}
		}
		kept = append(kept, t)
	}
	clean := strings.Trim(strings.Join(kept, "\n"), " \n")
	if clean != s && strings.IndexFunc(clean, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSymbol(r) }) < 0 {
		return ""
	}
	return clean
}
