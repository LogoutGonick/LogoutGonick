package engine

import (
	"math"
	"sort"
)

// Trait 은 인물의 특징적인 습관이다.
type Trait struct {
	Area   string  `json:"area"`
	Habit  string  `json:"habit"`
	Value  string  `json:"value"`
	Mine   float64 `json:"mine"`
	Others float64 `json:"others"`
}

// Profile 은 인물의 문체 지문 요약이다.
type Profile struct {
	Name   string     `json:"name"`
	Texts  int        `json:"texts"`
	Chars  int        `json:"chars"`
	Test   PersonTest `json:"test"`
	Traits []Trait    `json:"traits"`
	Words  []string   `json:"words"`
}

// Profiles 는 모든 인물의 지문을 요약한다.
func (e *Engine) Profiles() []Profile {
	varOf := e.v.vars
	var hids []int32
	for id := range e.v.habit {
		hids = append(hids, id)
	}
	sort.Slice(hids, func(i, j int) bool { return hids[i] < hids[j] })
	out := make([]Profile, len(e.Names))
	for a := range out {
		p := Profile{Name: e.Names[a], Texts: e.Counts[a], Chars: e.Chars[a]}
		if a < len(e.Self.Persons) {
			p.Test = e.Self.Persons[a]
		}
		type st struct {
			t Trait
			s float64
		}
		var list []st
		for _, id := range hids {
			h := e.v.habit[id]
			mine, oth, seen := e.rate(id, varOf[h.name], a)
			if seen < 4 || mine <= oth {
				continue
			}
			// 얼마나 자주 드러나고 얼마나 남다른가
			s := math.Sqrt(math.Min(seen, 200)) * (mine - oth) * math.Log((mine+0.03)/(oth+0.03))
			list = append(list, st{Trait{AreaNames[h.area], h.name, h.val, mine, oth}, s})
		}
		sort.SliceStable(list, func(i, j int) bool { return list[i].s > list[j].s })
		per := map[string]string{}
		for _, x := range list {
			if len(p.Traits) == 10 {
				break
			}
			if _, dup := per[family(x.t.Habit)]; dup {
				continue
			}
			per[family(x.t.Habit)] = x.t.Habit
			p.Traits = append(p.Traits, x.t)
		}
		p.Words = e.favorite(a)
		out[a] = p
	}
	return out
}

type ws struct {
	w string
	s float64
}

// wordScore 는 그 사람이 남보다 유독 자주 쓰는 정도다.
func (e *Engine) wordScore(id int32, a int) float64 {
	n := e.m.count(id, a)
	if n < 2 {
		return 0
	}
	t := e.m.tot[a][gW]
	bg := e.m.bg[id]
	return n * math.Log((n+3*bg)/(t+3)/bg)
}

func topWords(l []ws, k int) []string {
	sort.SliceStable(l, func(i, j int) bool {
		if l[i].s != l[j].s {
			return l[i].s > l[j].s
		}
		return l[i].w < l[j].w
	})
	var out []string
	for _, x := range l {
		if len(out) == k {
			break
		}
		out = append(out, x.w)
	}
	return out
}

func (e *Engine) favorite(a int) []string {
	var l []ws
	for id, w := range e.v.word {
		if e.m.bg[id] == 0 {
			continue
		}
		if s := e.wordScore(id, a); s > 0.8 {
			l = append(l, ws{w, s})
		}
	}
	return topWords(l, 12)
}

func (e *Engine) sharedWords(d *doc, a int) []string {
	var l []ws
	for _, o := range d.f[gW] {
		if e.m.bg[o.id] == 0 {
			continue
		}
		if s := e.wordScore(o.id, a); s > 0.5 {
			l = append(l, ws{e.v.word[o.id], s})
		}
	}
	return topWords(l, 6)
}

// family 는 같은 현상을 달리 센 변수들을 화면에서 하나로 묶는다. 계산에는 영향이 없다.
func family(habit string) string {
	switch habit {
	case "마침표 개수", "말줄임표 모양", "글에 말줄임(..)을", "글에 마침표(.)를":
		return "점"
	case "문장 끝 부호", "글의 맨 끝":
		return "끝"
	case "문장과 문장 사이", "줄바꿈 엔터 횟수":
		return "엔터"
	case "ㅋ 개수", "ㅎ 개수", "웃음 글자", "글에 ㅋ·ㅎ을":
		return "웃음"
	case "쉼표 개수", "글에 쉼표(,)를":
		return "쉼표"
	}
	return habit
}
