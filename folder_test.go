package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestConnectDirectory(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "자료")
	other := filepath.Join(t.TempDir(), "별도 자료")
	if err := os.MkdirAll(other, 0755); err != nil {
		t.Fatal(err)
	}
	a := &app{dir: dir, defaultDir: dir, settings: filepath.Join(base, ".data-folder")}
	post := func(route string, q any, code int) {
		t.Helper()
		b, _ := json.Marshal(q)
		r := httptest.NewRequest("POST", "http://127.0.0.1:1234/api/"+route, bytes.NewReader(b))
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s: %d %s", route, w.Code, w.Body.String())
		}
	}
	post("folder", map[string]string{"path": other}, 200)
	post("folder", map[string]string{"path": filepath.Join(other, "missing")}, 400)
	if remembered(a.settings, dir) != other || a.dir != other {
		t.Fatal("lost selection")
	}
	post("add", map[string]any{"name": "예시", "text": "기존 경로용", "gen": 0}, 400)
	if _, err := os.Stat(filepath.Join(other, "예시")); !os.IsNotExist(err) {
		t.Fatal("stale write")
	}
	post("folder", map[string]bool{"default": true}, 200)
	if a.dir != dir || remembered(a.settings, "moved") != "moved" {
		t.Fatal("default not restored")
	}
}
