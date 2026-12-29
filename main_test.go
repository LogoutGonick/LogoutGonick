package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"logoutgonick/engine"
)

func TestAddTextRoundTrip(t *testing.T) {
	d := t.TempDir()
	body := "@날짜: 처럼 시작하는 글..\n\n\n=====\n끝  두 칸"
	if err := addText(d, "홍길동", body); err != nil {
		t.Fatal(err)
	}
	addText(d, "홍길동", "두 번째 글")
	b, _ := os.ReadFile(filepath.Join(d, "홍길동", "직접저장.txt"))
	ts, is := engine.ParseFile(string(b), "")
	if len(ts) != 2 || len(is) != 0 {
		t.Fatalf("%d건 %v", len(ts), is)
	}
	if strings.TrimSpace(ts[0].Body) != strings.Replace(body, "\n=====", "\n =====", 1) {
		t.Fatalf("%q", ts[0].Body)
	}
	for _, bad := range []string{"", "../밖", "a/b", "_숨김", "CON", "com1.txt", "점.", ".."} {
		if addText(d, bad, "글") == nil {
			t.Errorf("%q 를 막아야 한다", bad)
		}
	}
}

func TestServerRejectsStrangers(t *testing.T) {
	a := &app{dir: t.TempDir(), key: "열쇠"}
	for _, c := range []struct {
		host, key string
		code      int
	}{{"127.0.0.1:1", "", 403}, {"evil.com", "열쇠", 403}, {"127.0.0.1:1", "열쇠", 200}} {
		r := httptest.NewRequest("GET", "/api/status", nil)
		r.Host = c.host
		r.Header.Set("X-Key", c.key)
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		if w.Code != c.code {
			t.Errorf("%+v → %d", c, w.Code)
		}
	}
}

func TestCheckReport(t *testing.T) {
	if s, ok := checkReport("example"); !ok || !strings.HasPrefix(s, "결과: 통과") {
		t.Fatal(s)
	}
	if _, ok := checkReport(t.TempDir()); ok {
		t.Fatal("빈 폴더는 통과할 수 없다")
	}
}

func TestDisplayNamesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := addText(dir, "sample", "오늘은 날씨가 맑습니다."); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_display.json"), []byte(`{"sample":"예시?"}`), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := loadDisplayCorpus(dir)
	if err != nil || len(c.People) != 1 || c.People[0].Name != "예시?" || displayFolder(dir, c.People[0].Name) != "sample" {
		t.Fatal("표시 이름과 폴더 연결 실패", err)
	}
}

func TestAddTextsSeparate(t *testing.T) {
	dir := t.TempDir()
	if err := addTexts(dir, "예시", []string{"첫 줄\n둘째 줄", " ", "댓글 하나", "댓글 둘"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "예시", "직접저장.txt"))
	if err != nil {
		t.Fatal(err)
	}
	ts, _ := engine.ParseFile(string(data), "")
	if len(ts) != 3 || ts[0].Body != "첫 줄\n둘째 줄" || ts[1].Body != "댓글 하나" || ts[2].Body != "댓글 둘" {
		t.Fatal(ts)
	}
}
