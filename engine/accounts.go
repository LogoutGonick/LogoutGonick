package engine

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// Account records observations from the input, never an inferred identity.
type Account struct {
	Code     string   `json:"code"`
	Nick     string   `json:"nick"`
	Previous []string `json:"previous"`
	Date     string   `json:"date"`
	Count    int      `json:"count"`
	Person   string   `json:"person"`
	Folder   string   `json:"-"`
}
type Link struct{ A, B string }
type Match struct {
	Link
	Score float64
}
type AccountIndex struct {
	Accounts []*Account
	Matches  []Match
	Links    []Link
	Legacy   int
}

// The final parenthesized ASCII account code is reserved by the folder format.
var codedFolder = regexp.MustCompile(`^(.+)\(([a-zA-Z0-9_][a-zA-Z0-9_.:-]*)\)$`)

const LinksFile = "_account_links.json"

func SaveLinks(root string, links []Link) error {
	data, err := json.MarshalIndent(links, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(root, "_links-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(root, LinksFile))
}

type accountData struct {
	Account
	texts                []Text
	names                map[string]string
	graph, habits        vector
	graphKeys, habitKeys []string
}

func (a *accountData) observe(t Text, folder, nick string) {
	if a.Folder == "" {
		a.Folder = folder
	}
	a.texts = append(a.texts, t)
	if nick == "" {
		return
	}
	date := ""
	if d, err := time.Parse("2006-01-02", t.Meta["날짜"]); err == nil {
		date = d.Format("2006-01-02")
	}
	if prev, ok := a.names[nick]; !ok || date >= prev {
		a.names[nick] = date
	}
	if date >= a.Date {
		a.Nick, a.Date, a.Folder = nick, date, folder
	}
}
func (a *accountData) finish() {
	if a.Nick == "" {
		a.Nick = "ㅇㅇ"
	}
	for nick := range a.names {
		if nick != a.Nick {
			a.Previous = append(a.Previous, nick)
		}
	}
	sort.Strings(a.Previous)
	sort.SliceStable(a.Previous, func(i, j int) bool { return a.names[a.Previous[i]] > a.names[a.Previous[j]] })
	a.graph, a.habits = vector{}, vector{}
	seen := map[string]bool{}
	for _, t := range a.texts {
		if seen[t.Body] {
			continue
		}
		seen[t.Body] = true
		text := maskURL(t.Body)
		a.graph.add(structure(text))
		v := vector{}
		for _, h := range extractHabits([]rune(text)) {
			v[h.name+"\x00"+h.val]++
		}
		v.logTF()
		a.habits.add(v)
	}
	a.Count = len(seen)
	a.graph.unit()
	a.habits.unit()
	a.graphKeys = slices.Sorted(maps.Keys(a.graph))
	a.habitKeys = slices.Sorted(maps.Keys(a.habits))
}

// Similarity is a descriptive index, not a posterior probability. In
// particular a short greeting can match perfectly across unrelated people.
func similarity(a, b *accountData) float64 {
	var graph, habits float64
	for _, k := range a.graphKeys {
		graph += a.graph[k] * b.graph[k]
	}
	for _, k := range a.habitKeys {
		habits += a.habits[k] * b.habits[k]
	}
	return min(1, (graph+habits)/2)
}

func (c *Corpus) indexAccounts(root string, labels map[string]string) error {
	idx := &c.Accounts
	data, err := os.ReadFile(filepath.Join(root, LinksFile))
	if err == nil {
		if json.Unmarshal(data, &idx.Links) != nil {
			return fmt.Errorf("%s 형식이 잘못되었습니다", LinksFile)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	accounts := map[string]*accountData{}
	var list []*accountData
	var legacy []Person
	order := map[string]int{}
	for pos, p := range c.People {
		order[p.Name] = pos
		label := p.Name
		if v, ok := labels[p.Name]; ok {
			label = v
		}
		if strings.TrimSpace(label) == "" || strings.ContainsAny(label, "\r\n\x00") {
			return fmt.Errorf("잘못된 표시 이름")
		}
		old := Person{Name: label}
		order["legacy:"+label] = pos
		fallback, folderNick := "", label
		if parts := codedFolder.FindStringSubmatch(label); parts != nil {
			folderNick, fallback = parts[1], parts[2]
		} else if strings.HasPrefix(label, "ㅇㅇ(") && strings.HasSuffix(label, ")") {
			folderNick, fallback = "ㅇㅇ", strings.TrimSpace(label[len("ㅇㅇ("):len(label)-1])
		}
		for _, t := range p.Texts {
			code := t.Meta["식별코드"]
			if id := t.Meta["user_id"]; id != "" {
				if code != "" && id != code {
					return fmt.Errorf("%s %d번째 줄의 식별코드가 서로 다릅니다", t.File, t.Line)
				}
				code = id
			}
			nick := t.Meta["닉네임"]
			if nick == "" {
				nick = t.Meta["nickname"]
			}
			if code == "" {
				code = fallback
			}
			if code == "" {
				old.Texts = append(old.Texts, t)
				idx.Legacy++
				continue
			}
			if strings.ContainsAny(code, " \t\r\n\x00") || strings.ContainsAny(nick, "\r\n\x00") {
				return fmt.Errorf("%s %d번째 줄의 계정 정보를 확인하세요", t.File, t.Line)
			}
			if nick == "" && t.Meta["출처"] != "프로그램에서 직접 저장" {
				nick = folderNick
				if label == code {
					nick = "ㅇㅇ"
				}
			}
			a := accounts[code]
			if a == nil {
				a = &accountData{Account: Account{Code: code}, names: map[string]string{}}
				accounts[code] = a
				list = append(list, a)
				idx.Accounts = append(idx.Accounts, &a.Account)
			}
			a.observe(t, p.Name, nick)
		}
		if len(old.Texts) > 0 || len(p.Texts) == 0 {
			legacy = append(legacy, old)
		}
	}
	// Reconstruct the connected components from explicit user decisions.
	parent := map[string]string{}
	find := func(x string) string {
		for parent[x] != "" {
			x = parent[x]
		}
		return x
	}
	for _, link := range idx.Links {
		if link.A == "" || link.B == "" || link.A == link.B {
			return fmt.Errorf("%s 연결 정보 오류", LinksFile)
		}
		x, y := find(link.A), find(link.B)
		if x != y {
			parent[y] = x
		}
	}
	groups := map[string][]*accountData{}
	for _, a := range list {
		a.finish()
		r := find(a.Code)
		groups[r] = append(groups[r], a)
	}
	for i, a := range list {
		for _, b := range list[i+1:] {
			if find(a.Code) == find(b.Code) {
				continue
			}
			score := similarity(a, b)
			if score >= .90 {
				idx.Matches = append(idx.Matches, Match{Link{a.Code, b.Code}, score})
			}
		}
	}
	sort.SliceStable(idx.Matches, func(i, j int) bool { return idx.Matches[i].Score > idx.Matches[j].Score })
	names := map[string]bool{}
	for _, p := range legacy {
		if names[p.Name] {
			return fmt.Errorf("표시 이름이 중복됩니다")
		}
		names[p.Name] = true
	}
	c.People = legacy
	ranks := map[string]int{}
	for _, p := range legacy {
		ranks[p.Name] = order["legacy:"+p.Name]
	}
	for _, a := range list {
		group := groups[find(a.Code)]
		if group[0] != a {
			continue
		}
		name := a.Nick + "(" + a.Code + ")"
		if len(group) > 1 {
			name += fmt.Sprintf(" 외 %d계정", len(group)-1)
		}
		if names[name] {
			return fmt.Errorf("표시 이름 중복: %s", name)
		}
		names[name] = true
		ranks[name] = order[a.Folder]
		p := Person{Name: name}
		for _, b := range group {
			b.Person = name
			p.Texts = append(p.Texts, b.texts...)
		}
		c.People = append(c.People, p)
	}
	sort.SliceStable(c.People, func(i, j int) bool { return ranks[c.People[i].Name] < ranks[c.People[j].Name] })
	return nil
}
