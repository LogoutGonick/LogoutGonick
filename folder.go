package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (a *app) currentDir() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.dir
}

func remembered(file, fallback string) string {
	b, err := os.ReadFile(file)
	if err == nil {
		if dir := strings.TrimSpace(string(b)); filepath.IsAbs(dir) {
			return dir
		}
	}
	return fallback
}

func remember(file, dir string) error {
	f, err := os.CreateTemp(filepath.Dir(file), ".folder-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(dir)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), file)
}

func (a *app) connectFolder(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Path    string
		Default bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&q) != nil {
		fail(w, "폴더 경로를 확인하세요.")
		return
	}
	dir := strings.Trim(strings.TrimSpace(q.Path), "\"")
	if q.Default {
		dir = a.defaultDir
	}
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, "\r\n") {
		fail(w, "드라이브 이름을 포함한 전체 경로를 입력하세요.")
		return
	}
	dir = filepath.Clean(dir)
	a.buildMu.Lock()
	defer a.buildMu.Unlock()
	if q.Default {
		if err := os.MkdirAll(dir, 0755); err != nil {
			fail(w, "기본 폴더를 만들 수 없습니다.")
			return
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		fail(w, "폴더를 읽을 수 없습니다. 경로와 접근 권한을 확인하세요.")
		return
	}
	for _, entry := range entries {
		if !q.Default && entry.IsDir() && entry.Name() == "자료" && hasSubfolders(filepath.Join(dir, entry.Name())) {
			fail(w, fmt.Sprintf("인물별 폴더가 들어 있는 하위 폴더를 선택하세요.\n%s", filepath.Join(dir, "자료")))
			return
		}
	}
	setting := dir
	if dir == a.defaultDir {
		setting = ""
	}
	if err := remember(a.settings, setting); err != nil {
		fail(w, "연결 설정을 저장할 수 없습니다. 실행 파일이 있는 폴더의 쓰기 권한을 확인하세요.")
		return
	}
	a.mu.Lock()
	a.dir = dir
	a.demo = false
	a.eng, a.corpus, a.profiles = nil, nil, nil
	a.errMsg = ""
	a.building, a.step = true, "연결한 폴더를 읽는 중"
	a.gen++
	a.mu.Unlock()
	a.buildLocked(false)
	writeJSON(w, map[string]bool{"ok": true})
}

func browseFolder(w http.ResponseWriter, r *http.Request) {
	dir, err := pickFolder()
	if err != nil {
		fail(w, "폴더 선택 창을 열지 못했습니다. 경로를 직접 입력하세요.")
		return
	}
	writeJSON(w, map[string]string{"path": dir})
}

func hasSubfolders(dir string) bool {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() {
			return true
		}
	}
	return false
}
