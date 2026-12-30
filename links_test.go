package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"logoutgonick/engine"
)

func putRecord(t *testing.T, dir, folder, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, folder), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, folder, "글.txt"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestFolderCodeMigration(t *testing.T) {
	dir := t.TempDir()
	putRecord(t, dir, "봄날(demo_01)", "이전 기록")
	putRecord(t, dir, "여름날(demo_01)", "@날짜: 2026-01-01\n새 기록")
	putRecord(t, dir, "봄날(demo_02)", "다른 계정")
	c, err := engine.LoadCorpus(dir)
	if err != nil || len(c.People) != 2 {
		t.Fatal(c, err)
	}
	a := c.Accounts.Accounts[0]
	if a.Nick != "여름날" || a.Code != "demo_01" || a.Count != 2 || strings.Join(a.Previous, ",") != "봄날" {
		t.Fatal(a)
	}
}

func TestAccountHistoryAndCodes(t *testing.T) {
	dir := t.TempDir()
	putRecord(t, dir, "a", "=====\n@식별코드: demo1\n@닉네임: 새이름\n@날짜: 2026-02-01\n첫 글\n=====\n@user_id: demo2\n@nickname: 새이름\n두번째 글")
	putRecord(t, dir, "b", "=====\n@user_id: demo1\n@nickname: 옛이름\n@날짜: 2026-01-01\n세번째 글")
	putRecord(t, dir, "ㅇㅇ(demo1)", "이전 기록")
	putRecord(t, dir, "일반", "기존 자료")
	c, err := loadDisplayCorpus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.People) != 3 || len(c.Accounts.Accounts) != 2 || c.Accounts.Legacy != 1 {
		t.Fatal(c)
	}
	x, y := c.Accounts.Accounts[0], c.Accounts.Accounts[1]
	if x.Person == y.Person || x.Nick != "새이름" || x.Code != "demo1" || x.Count != 3 || strings.Join(x.Previous, ",") != "옛이름,ㅇㅇ" {
		t.Fatal(x, y)
	}
	for _, p := range c.People {
		for _, r := range p.Texts {
			if strings.Contains(r.Body, "@") {
				t.Fatal("metadata in text")
			}
		}
	}
}

func TestLinkPersistenceAndUndo(t *testing.T) {
	dir := t.TempDir()
	for _, id := range []string{"aa", "bb", "cc"} {
		var s strings.Builder
		for i := 0; i < 6; i++ {
			fmt.Fprintf(&s, "=====\n@식별코드: %s\n@닉네임: 예시\n오늘은 %s %d번이네요 ㅎㅎ\n", id, id, i)
		}
		putRecord(t, dir, id, s.String())
	}
	putRecord(t, dir, "dd", "@식별코드: dd\n@닉네임: 기타\n??????????")
	a := &app{dir: dir, key: "test"}
	a.build(false)
	if a.corpus == nil || len(a.corpus.Accounts.Matches) != 3 {
		t.Fatalf("matches: %+v", a.corpus.Accounts.Matches)
	}
	post := func(path string, req any, want int) {
		t.Helper()
		b, _ := json.Marshal(req)
		r := httptest.NewRequest("POST", "/api/"+path, strings.NewReader(string(b)))
		r.Host = "127.0.0.1:1"
		r.Header.Set("X-Key", "test")
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("status %d %s", w.Code, w.Body.String())
		}
	}
	link := func(x, y string, undo bool, want int) {
		post("link", map[string]any{"gen": a.gen, "A": x, "B": y, "undo": undo}, want)
	}
	link("aa", "dd", false, 400)
	link("aa", "bb", false, 200)
	if len(a.corpus.People) != 3 || len(a.corpus.Accounts.Matches) != 2 {
		t.Fatal("first merge")
	}
	post("link", map[string]any{"gen": 1, "A": "aa", "B": "cc"}, 400)
	name := a.corpus.Accounts.Accounts[0].Person
	post("add", map[string]any{"name": name, "text": "새로운 내용"}, 400)
	link("bb", "cc", false, 200)
	c, err := engine.LoadCorpus(dir)
	if err != nil || len(c.People) != 2 || len(c.Accounts.Links) != 2 || len(c.People[0].Texts) != 18 {
		t.Fatal(c, err)
	}
	post("add", map[string]any{"name": c.People[0].Name, "code": "bb", "text": "새로운 내용"}, 200)
	link("aa", "bb", true, 200)
	link("bb", "cc", true, 200)
	c, err = loadDisplayCorpus(dir)
	if err != nil || len(c.People) != 4 || len(c.People[1].Texts) != 7 || c.Accounts.Accounts[1].Nick != "예시" {
		t.Fatal(c, err)
	}
}
