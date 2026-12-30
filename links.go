package main

import (
	"encoding/json"
	"net/http"

	"logoutgonick/engine"
)

// Accept only a currently displayed pair, or undo an existing decision.
// Serialize the change and the rebuild with saves and file watching.
func (a *app) changeLink(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Gen  int
		A, B string
		Undo bool
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&q); err != nil {
		fail(w, "계정 정보를 확인하세요.")
		return
	}
	a.buildMu.Lock()
	defer a.buildMu.Unlock()
	a.mu.RLock()
	stale := a.demo || a.corpus == nil || a.gen != q.Gen
	c, sig := a.corpus, a.sig
	a.mu.RUnlock()
	if stale || sig != a.signature() {
		fail(w, "자료가 변경됐습니다. 학습이 끝나면 다시 확인하세요.")
		return
	}
	pair := engine.Link{A: q.A, B: q.B}
	links := append([]engine.Link{}, c.Accounts.Links...)
	valid := false
	if q.Undo {
		for i, l := range links {
			if l == pair {
				links = append(links[:i], links[i+1:]...)
				valid = true
				break
			}
		}
	} else {
		for _, m := range c.Accounts.Matches {
			if m.Link == pair {
				links = append(links, pair)
				valid = true
				break
			}
		}
	}
	if !valid {
		fail(w, "현재 목록에 없는 계정 조합입니다.")
		return
	}
	if err := engine.SaveLinks(a.dir, links); err != nil {
		fail(w, "연결 기록을 저장할 수 없습니다. "+err.Error())
		return
	}
	a.buildLocked(false)
	writeJSON(w, map[string]bool{"ok": true})
}
