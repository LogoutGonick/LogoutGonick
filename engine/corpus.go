package engine

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/unicode/norm"
)

// Text 는 수집된 글 하나다.
type Text struct {
	Body string
	Meta map[string]string
	File string
	Line int
}

// Person 은 인물 하나와 그 사람이 쓴 글 모음이다.
type Person struct {
	Name  string
	Texts []Text
}

// Issue 는 자료 점검에서 나온 문제다.
type Issue struct {
	Level string `json:"level"` // 오류 | 주의
	Where string `json:"where"`
	Msg   string `json:"msg"`
}

// Corpus 는 자료 폴더 전체다.
type Corpus struct {
	Filtered, Skipped int
	Accounts          AccountIndex
	People            []Person
	Issues            []Issue
}

var (
	sepRe  = regexp.MustCompile(`^={5,}\s*$`)
	metaRe = regexp.MustCompile(`^@\s*([^:：\s]{1,10})\s*[:：]\s*(.*)$`)
	urlRe  = regexp.MustCompile(`https?://[^\s<>"']+`)
	leftRe = []struct {
		re  *regexp.Regexp
		msg string
	}{
		{regexp.MustCompile("(?m)^```"), "코드 표시(```)가 본문에 섞여 있습니다. 수집한 AI가 덧붙인 것이면 지워야 합니다."},
		{regexp.MustCompile(`(?m)^(작성자|닉네임|글쓴이|이름|제목|본문|내용)\s*[:：]`), "'작성자:' '본문:' 같은 꼬리표가 본문에 섞여 있습니다."},
		{regexp.MustCompile(`\[(이미지|사진|동영상|이모티콘|삭제된[^\]]*)\]|\((이미지|사진|동영상|이모티콘)\)`), "[이미지] 같은 설명이 본문에 섞여 있습니다. 본인이 친 글자가 아니면 지워야 합니다."},
		{regexp.MustCompile(`\(중략\)|\(생략\)|\[중략\]|\[생략\]|\(이하 생략\)`), "(중략)·(생략)이 들어 있습니다. 원문을 줄이지 말고 그대로 넣어야 합니다."},
	}
)

var knownMeta = map[string]bool{"날짜": true, "출처": true, "종류": true, "메모": true, "thread_id": true, "식별코드": true, "닉네임": true, "user_id": true, "nickname": true}

const urlMark = "\uE000"

func maskURL(s string) string { return urlRe.ReplaceAllString(s, urlMark) }

func decode(b []byte) (string, string, error) {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		b = b[3:]
	}
	if len(b) >= 2 && ((b[0] == 0xFF && b[1] == 0xFE) || (b[0] == 0xFE && b[1] == 0xFF)) {
		return "", "", fmt.Errorf("UTF-16으로 저장된 파일입니다. UTF-8로 다시 저장해야 합니다")
	}
	if utf8.Valid(b) {
		return string(b), "", nil
	}
	out, err := korean.EUCKR.NewDecoder().Bytes(b)
	if err != nil || strings.ContainsRune(string(out), utf8.RuneError) {
		return "", "", fmt.Errorf("글자 저장 방식을 알 수 없습니다. UTF-8로 다시 저장해야 합니다")
	}
	return string(out), "UTF-8이 아닌 옛 한글 방식(CP949)으로 저장되어 있습니다. 읽기는 했지만 UTF-8을 권합니다.", nil
}

// ParseFile 은 자료 파일 하나를 글 단위로 나눈다.
func ParseFile(s, file string) (texts []Text, issues []Issue) {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(s, "\n")
	var body []string
	meta := map[string]string{}
	start := 1
	head := true
	flush := func() {
		b := Normalize(strings.Join(body, "\n"))
		if b != "" {
			texts = append(texts, Text{Body: b, Meta: meta, File: file, Line: start})
		} else if len(meta) > 0 {
			issues = append(issues, Issue{"주의", fmt.Sprintf("%s %d번째 줄", file, start), "정보 줄(@)만 있고 본문이 비어 있습니다."})
		}
		body, meta, head = nil, map[string]string{}, true
	}
	for i, l := range lines {
		if sepRe.MatchString(l) {
			flush()
			start = i + 2
			continue
		}
		if head {
			if m := metaRe.FindStringSubmatch(norm.NFC.String(l)); m != nil {
				if knownMeta[m[1]] {
					meta[m[1]] = strings.TrimSpace(m[2])
					continue
				}
				issues = append(issues, Issue{"주의", fmt.Sprintf("%s %d번째 줄", file, i+1), "모르는 정보 줄 '@" + m[1] + "'이라 본문으로 읽었습니다. 쓸 수 있는 것은 @날짜 @출처 @종류 @메모 @thread_id @식별코드 @닉네임입니다."})
			}
			if strings.TrimSpace(l) == "" && len(body) == 0 {
				continue
			}
			head = false
		}
		body = append(body, l)
	}
	flush()
	return
}

// LoadCorpus 는 자료 폴더를 읽고 점검한다. 구조: 폴더/인물이름/*.txt
func LoadCorpus(root string) (*Corpus, error) { return LoadWithLabels(root, nil) }

func LoadWithLabels(root string, labels map[string]string) (*Corpus, error) {
	return LoadFiltered(root, labels, false)
}

func LoadFiltered(root string, labels map[string]string, excludeLatin bool) (*Corpus, error) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	c := &Corpus{}
	add := func(l, w, m string) { c.Issues = append(c.Issues, Issue{l, w, m}) }
	for _, e := range ents {
		name := norm.NFC.String(e.Name())
		if strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			continue
		}
		if !e.IsDir() {
			if strings.EqualFold(filepath.Ext(name), ".txt") {
				add("오류", name, "인물 폴더 밖에 있는 파일이라 읽지 않았습니다. '자료/인물이름/' 안으로 옮겨야 합니다.")
			}
			continue
		}
		p := Person{Name: name}
		dir := filepath.Join(root, e.Name())
		werr := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			rel, _ := filepath.Rel(root, path)
			rel = norm.NFC.String(filepath.ToSlash(rel))
			if err != nil {
				add("오류", rel, "열 수 없습니다: "+err.Error())
				return nil
			}
			base := d.Name()
			if path != dir && (strings.HasPrefix(base, "_") || strings.HasPrefix(base, ".")) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if !strings.EqualFold(filepath.Ext(base), ".txt") {
				if base != "desktop.ini" && base != "Thumbs.db" {
					add("주의", rel, ".txt 파일이 아니라서 읽지 않았습니다.")
				}
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				add("오류", rel, "열 수 없습니다: "+err.Error())
				return nil
			}
			s, warn, err := decode(b)
			if err != nil {
				add("오류", rel, err.Error()+".")
				return nil
			}
			if warn != "" {
				add("주의", rel, warn)
			}
			ts, is := ParseFile(s, rel)
			if len(ts) == 0 {
				add("주의", rel, "읽을 글이 없습니다.")
			}
			for _, t := range ts {
				clean := AnalysisText(t.Body, excludeLatin)
				if clean == "" {
					c.Skipped++
					continue
				}
				if clean != t.Body {
					c.Filtered++
				}
				t.Body = clean
				p.Texts = append(p.Texts, t)
			}
			c.Issues = append(c.Issues, is...)
			return nil
		})
		if werr != nil {
			add("오류", name, werr.Error())
		}
		c.People = append(c.People, p)
	}
	sort.SliceStable(c.People, func(i, j int) bool { return c.People[i].Name < c.People[j].Name })
	if err := c.indexAccounts(root, labels); err != nil {
		return nil, err
	}
	c.check()
	return c, nil
}

// 권장 분량. 근거는 README 의 시험 결과표.
const (
	MinTexts  = 5
	GoodTexts = 30
)

func (c *Corpus) check() {
	add := func(l, w, m string) { c.Issues = append(c.Issues, Issue{l, w, m}) }
	type loc struct {
		p int
		t Text
	}
	seen := map[string]loc{}
	for i := range c.People {
		p := &c.People[i]
		kept := p.Texts[:0]
		dup := 0
		for _, t := range p.Texts {
			where := fmt.Sprintf("%s %d번째 줄", t.File, t.Line)
			for _, l := range leftRe {
				if l.re.MatchString(t.Body) {
					add("주의", where, l.msg)
				}
			}
			n := utf8.RuneCountInString(t.Body)
			if n > 5000 {
				add("주의", where, "글 하나가 5,000자를 넘습니다. 구분선(=====)이 빠져 여러 글이 붙었는지 확인해야 합니다.")
			}
			if n >= 10 {
				if o, ok := seen[t.Body]; ok {
					if o.p == i {
						dup++
						continue
					}
					add("오류", where, fmt.Sprintf("똑같은 글이 '%s'의 자료(%s)에도 있습니다. 누구 글인지 확인해 한쪽을 지워야 합니다.", c.People[o.p].Name, o.t.File))
				} else {
					seen[t.Body] = loc{i, t}
				}
			}
			kept = append(kept, t)
		}
		p.Texts = kept
		if dup > 0 {
			add("주의", p.Name, fmt.Sprintf("같은 글이 중복되어 %d건을 뺐습니다.", dup))
		}
		switch n := len(p.Texts); {
		case n == 0:
			add("오류", p.Name, "읽을 수 있는 글이 없어 후보에서 뺐습니다.")
		case n < MinTexts:
			add("오류", p.Name, fmt.Sprintf("글이 %d건뿐이라 결과를 믿기 어렵습니다. 최소 %d건, 권장 %d건입니다.", n, MinTexts, GoodTexts))
		case n < GoodTexts:
			add("주의", p.Name, fmt.Sprintf("글이 %d건입니다. %d건까지 늘리면 정확도가 올라갑니다.", n, GoodTexts))
		}
	}
	sort.SliceStable(c.Issues, func(i, j int) bool { return c.Issues[i].Level == "오류" && c.Issues[j].Level != "오류" })
}
