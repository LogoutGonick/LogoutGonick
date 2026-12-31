// 로갓고닉: 짧은 글의 문체로 작성자를 추정하는 추리 게임용 프로그램.
package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"logoutgonick/engine"
)

const appName = "로갓고닉"

//go:embed web/index.html
var indexHTML []byte

type app struct {
	dir                              string // 자료 폴더
	defaultDir, settings, filterFile string
	excludeLatin                     bool
	key                              string

	mu       sync.RWMutex
	eng      *engine.Engine
	profiles []engine.Profile
	corpus   *engine.Corpus
	demo     bool
	building bool
	step     string
	errMsg   string
	gen      int // 학습이 끝날 때마다 증가
	sig      string

	buildMu sync.Mutex
	conns   atomic.Int64
	lastOut atomic.Int64
}

func exampleCorpus() *engine.Corpus {
	c := &engine.Corpus{}
	dirs, _ := fs.ReadDir(exampleFS, "example")
	for _, d := range dirs {
		p := engine.Person{Name: d.Name()}
		files, _ := fs.ReadDir(exampleFS, path.Join("example", d.Name()))
		for _, f := range files {
			b, _ := exampleFS.ReadFile(path.Join("example", d.Name(), f.Name()))
			ts, _ := engine.ParseFile(string(b), d.Name()+"/"+f.Name())
			p.Texts = append(p.Texts, ts...)
		}
		c.People = append(c.People, p)
	}
	return c
}

// signature 는 자료 폴더가 바뀌었는지 빠르게 알아보기 위한 값이다.
func (a *app) signature() string {
	var n, size, mt int64
	filepath.WalkDir(a.currentDir(), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		n++
		if i, err := d.Info(); err == nil && !d.IsDir() {
			size += i.Size()
			mt ^= i.ModTime().UnixNano() + int64(len(p))*7919
		}
		return nil
	})
	return fmt.Sprintf("%d/%d/%d", n, size, mt)
}

func (a *app) build(demo bool) {
	a.buildMu.Lock()
	defer a.buildMu.Unlock()
	a.buildLocked(demo)
}
func (a *app) buildLocked(demo bool) {
	sig := a.signature()
	a.mu.Lock()
	a.building, a.step, a.sig = true, "자료 폴더를 읽는 중", sig
	a.mu.Unlock()
	var c *engine.Corpus
	var err error
	if demo {
		c = exampleCorpus()
		for i, p := range c.People {
			texts := p.Texts[:0]
			for _, t := range p.Texts {
				t.Body = engine.AnalysisText(t.Body, a.excludeLatin)
				if t.Body != "" {
					texts = append(texts, t)
				}
			}
			c.People[i].Texts = texts
		}
	} else {
		c, err = engine.LoadFiltered(a.dir, displayMap(a.dir), a.excludeLatin)
	}
	var e *engine.Engine
	var pr []engine.Profile
	if err == nil {
		e, err = engine.Build(c, func(s string) {
			a.mu.Lock()
			a.step = s
			a.mu.Unlock()
		})
		if err == nil {
			pr = e.Profiles()
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.building, a.step, a.demo = false, "", demo
	a.gen++
	a.eng, a.profiles, a.corpus = e, pr, c
	a.errMsg = ""
	if err != nil {
		a.errMsg = err.Error()
	}
}

// watch 는 자료를 넣는 AI 가 작업을 멈추면(두 번 연속 같은 상태) 다시 학습한다.
func (a *app) watch() {
	prev := ""
	for range time.Tick(3 * time.Second) {
		if !a.buildMu.TryLock() {
			continue
		}
		s := a.signature()
		a.mu.RLock()
		old := a.sig
		a.mu.RUnlock()
		if s != old && s == prev {
			a.buildLocked(false)
		}
		a.buildMu.Unlock()
		prev = s
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src data:")
		w.Write(indexHTML)
	})
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		a.mu.RLock()
		defer a.mu.RUnlock()
		out := map[string]any{"building": a.building, "step": a.step, "demo": a.demo, "error": a.errMsg, "gen": a.gen, "dir": a.dir, "defaultDir": a.defaultDir, "screens": a.conns.Load()}
		out["excludeLatin"] = a.excludeLatin
		if a.corpus != nil {
			out["filtered"], out["skipped"] = a.corpus.Filtered, a.corpus.Skipped
			n := 0
			names := []string{}
			for _, p := range a.corpus.People {
				if len(p.Texts) == 0 {
					continue
				}
				n += len(p.Texts)
				names = append(names, p.Name)
			}
			out["texts"], out["people"], out["names"] = n, len(names), names
			is := a.corpus.Issues
			if is == nil {
				is = []engine.Issue{}
			}
			out["issues"] = is
		}
		if a.eng != nil {
			out["self"] = a.eng.Self
			out["advanced"] = a.eng.AdvancedModes()
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/accounts", func(w http.ResponseWriter, r *http.Request) {
		a.mu.RLock()
		defer a.mu.RUnlock()
		var index engine.AccountIndex
		if !a.demo && a.corpus != nil {
			index = a.corpus.Accounts
		}
		writeJSON(w, map[string]any{"gen": a.gen, "index": index})
	})
	mux.HandleFunc("POST /api/link", a.changeLink)
	mux.HandleFunc("GET /api/profiles", func(w http.ResponseWriter, r *http.Request) {
		a.mu.RLock()
		defer a.mu.RUnlock()
		pr := a.profiles
		if pr == nil {
			pr = []engine.Profile{}
		}
		writeJSON(w, pr)
	})
	mux.HandleFunc("POST /api/analyze", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Text  string
			Texts []string
			Mode  engine.Mode
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&q); err != nil {
			fail(w, "글을 읽지 못했습니다. 너무 길 수 있습니다.")
			return
		}
		a.mu.RLock()
		e, excludeLatin := a.eng, a.excludeLatin
		a.mu.RUnlock()
		if e == nil {
			fail(w, "아직 비교할 인물 자료가 없습니다.")
			return
		}
		if q.Mode != "" && q.Mode != engine.Style && q.Mode != engine.Practical {
			fail(w, "알 수 없는 판별 모드입니다.")
			return
		}
		if q.Texts == nil {
			q.Texts = []string{q.Text}
		}
		var texts []string
		var slots []int
		changed := false
		for i, raw := range q.Texts {
			t := engine.AnalysisText(raw, excludeLatin)
			if t != engine.Normalize(raw) {
				changed = true
			}
			if t != "" {
				texts = append(texts, t)
				slots = append(slots, i)
			}
		}
		if len(texts) == 0 && changed {
			fail(w, "링크와 제외 항목을 빼면 판별할 내용이 없습니다.")
			return
		}
		result := e.Compare(texts, q.Mode)
		if changed {
			result.InputSlots = slots
			result.Notes = append(result.Notes, fmt.Sprintf("필터 적용 후 %d개 입력칸을 분석했습니다. 원문은 그대로 유지됩니다.", len(texts)))
		}
		writeJSON(w, result)
	})
	mux.HandleFunc("POST /api/demo", func(w http.ResponseWriter, r *http.Request) {
		a.build(r.URL.Query().Get("on") == "1")
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/add", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Name, Text, Code string
			Texts            []string
			Gen              *int
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&q); err != nil {
			fail(w, "내용을 읽지 못했습니다.")
			return
		}
		a.buildMu.Lock()
		defer a.buildMu.Unlock()
		a.mu.RLock()
		demo, c := a.demo, a.corpus
		stale := q.Gen != nil && *q.Gen != a.gen
		a.mu.RUnlock()
		if stale {
			fail(w, "자료가 바뀌었습니다. 저장할 인물을 다시 확인하세요.")
			return
		}
		if info, err := os.Stat(a.dir); err != nil || !info.IsDir() {
			fail(w, "자료 폴더를 다시 연결하세요.")
			return
		}
		if demo {
			fail(w, "연습 모드에서는 저장하지 않습니다. 내 자료로 돌아간 뒤 저장하십시오.")
			return
		}
		if q.Texts == nil {
			q.Texts = []string{q.Text}
		}
		folder := displayFolder(a.dir, q.Name)
		if c != nil {
			var targets []*engine.Account
			for _, ac := range c.Accounts.Accounts {
				if ac.Person == q.Name {
					targets = append(targets, ac)
				}
			}
			if len(targets) == 1 && q.Code == "" {
				q.Code = targets[0].Code
			}
			if len(targets) > 0 || q.Code != "" {
				found := false
				for _, ac := range targets {
					if ac.Code == q.Code {
						folder = ac.Folder
						found = true
						break
					}
				}
				if !found {
					fail(w, "저장할 계정을 선택하세요. 자료가 바뀌었다면 인물 이름도 다시 선택하세요.")
					return
				}
			}
		}
		usable := false
		for _, raw := range q.Texts {
			if engine.AnalysisText(raw, a.excludeLatin) != "" {
				usable = true
				break
			}
		}
		if !usable {
			fail(w, "필터 적용 후 학습할 내용이 없어 저장하지 않았습니다.")
			return
		}
		if err := saveTexts(a.dir, folder, q.Texts, q.Code); err != nil {
			fail(w, err.Error())
			return
		}
		a.buildLocked(false)
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/filter", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ ExcludeLatin *bool }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&q) != nil || q.ExcludeLatin == nil {
			fail(w, "필터 설정을 확인하세요.")
			return
		}
		a.buildMu.Lock()
		defer a.buildMu.Unlock()
		if err := remember(a.filterFile, fmt.Sprint(*q.ExcludeLatin)); err != nil {
			fail(w, "필터 설정을 저장하지 못했습니다.")
			return
		}
		a.mu.Lock()
		a.excludeLatin = *q.ExcludeLatin
		demo := a.demo
		a.eng = nil
		a.gen++
		a.building = true
		a.mu.Unlock()
		a.buildLocked(demo)
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/folder", a.connectFolder)
	mux.HandleFunc("POST /api/browse", browseFolder)
	mux.HandleFunc("POST /api/open", func(w http.ResponseWriter, r *http.Request) {
		dir := a.currentDir()
		if err := openPath(dir); err != nil {
			fail(w, "폴더를 열지 못했습니다: "+dir)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})
	// 화면이 살아 있는지 알려 주는 연결. 브라우저로 띄운 경우 창이 닫히면 프로그램도 끝낸다.
	mux.HandleFunc("GET /api/alive", func(w http.ResponseWriter, r *http.Request) {
		a.conns.Add(1)
		defer func() { a.lastOut.Store(time.Now().Unix()); a.conns.Add(-1) }()
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, _, _ := net.SplitHostPort(r.Host)
		k := r.Header.Get("X-Key")
		if k == "" {
			k = r.URL.Query().Get("k")
		}
		if h != "127.0.0.1" || k != a.key {
			http.Error(w, "접근할 수 없습니다", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// addText 는 정답이 밝혀진 글을 그 인물의 자료에 덧붙인다.
func addText(dir, name, text string) error {
	return addTexts(dir, name, []string{text})
}

func addTexts(dir, name string, texts []string) error { return saveTexts(dir, name, texts, "") }
func saveTexts(dir, name string, texts []string, code string) error {
	name = strings.TrimSpace(name)
	if err := checkName(name); err != nil {
		return err
	}
	var b strings.Builder
	for _, s := range texts {
		text := engine.Normalize(s)
		if text == "" {
			continue
		}
		b.WriteString("=====\n@날짜: " + time.Now().Format("2006-01-02") + "\n@출처: 프로그램에서 직접 저장\n")
		if code != "" {
			b.WriteString("@식별코드: " + code + "\n")
		}
		lines := strings.Split(text, "\n")
		for i, l := range lines {
			// 본문이 구분선이나 정보 줄로 오해되지 않도록 한 칸 띄운다.
			if strings.HasPrefix(l, "=====") || (i == 0 && strings.HasPrefix(l, "@")) {
				l = " " + l
			}
			b.WriteString(l + "\n")
		}
	}
	if b.Len() == 0 {
		return fmt.Errorf("저장할 글이 비어 있습니다")
	}
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		return fmt.Errorf("폴더를 만들지 못했습니다: %v", err)
	}
	f, err := os.OpenFile(filepath.Join(p, "직접저장.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("파일을 열지 못했습니다: %v", err)
	}
	_, err = f.WriteString(b.String())
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return fmt.Errorf("저장하지 못했습니다: %v", err)
	}
	return nil
}

func checkName(n string) error {
	switch {
	case n == "":
		return fmt.Errorf("인물 이름을 적어 주십시오")
	case len([]rune(n)) > 40:
		return fmt.Errorf("이름이 너무 깁니다 (40자까지)")
	case strings.ContainsAny(n, "\\/:*?\"<>|\n\r\t"):
		return fmt.Errorf(`이름에 \ / : * ? " < > | 는 쓸 수 없습니다`)
	case strings.HasPrefix(n, "_") || strings.HasPrefix(n, ".") || strings.HasSuffix(n, "."):
		return fmt.Errorf("이름은 _ 나 . 로 시작하거나 . 로 끝날 수 없습니다")
	}
	switch b := strings.ToUpper(strings.SplitN(n, ".", 2)[0]); {
	case b == "CON" || b == "PRN" || b == "AUX" || b == "NUL",
		len(b) == 4 && (b[:3] == "COM" || b[:3] == "LPT") && b[3] >= '1' && b[3] <= '9':
		return fmt.Errorf("윈도에서 폴더 이름으로 쓸 수 없는 이름입니다")
	}
	return nil
}

// checkReport 는 자료를 넣은 AI 가 스스로 확인할 수 있는 점검 결과를 만든다.
func checkReport(dir string) (string, bool) {
	return filteredReport(dir, false)
}
func filteredReport(dir string, excludeLatin bool) (string, bool) {
	c, err := engine.LoadFiltered(dir, displayMap(dir), excludeLatin)
	if err != nil {
		return "결과: 실패\n자료 폴더를 열 수 없습니다: " + err.Error() + "\n", false
	}
	var b strings.Builder
	bad := 0
	for _, i := range c.Issues {
		if i.Level == "오류" {
			bad++
		}
	}
	ok := bad == 0 && len(c.People) >= 2
	if ok {
		b.WriteString("결과: 통과\n")
	} else {
		b.WriteString("결과: 고칠 것 있음\n")
	}
	fmt.Fprintf(&b, "자료 폴더: %s\n인물 %d명, 오류 %d건, 주의 %d건\n\n[인물별 글 수]\n", dir, len(c.People), bad, len(c.Issues)-bad)
	for _, p := range c.People {
		n := 0
		for _, t := range p.Texts {
			n += len([]rune(t.Body))
		}
		fmt.Fprintf(&b, "- %s: %d건, %d자\n", p.Name, len(p.Texts), n)
	}
	if len(c.People) < 2 {
		b.WriteString("\n인물이 두 명 이상 있어야 합니다.\n")
	}
	if len(c.Issues) > 0 {
		b.WriteString("\n[고칠 것]\n")
		for _, i := range c.Issues {
			fmt.Fprintf(&b, "- [%s] %s: %s\n", i.Level, i.Where, i.Msg)
		}
	}
	return b.String(), ok
}

func main() {
	exe, _ := os.Executable()
	base := filepath.Dir(exe)
	dir := flag.String("data", filepath.Join(base, "자료"), "자료 폴더")
	check := flag.Bool("check", false, "자료 폴더만 점검하고 점검결과.txt 를 남긴 뒤 끝낸다")
	port := flag.Int("port", 0, "개발용: 고정 포트")
	key := flag.String("key", "", "개발용: 고정 열쇠")
	noWin := flag.Bool("nowindow", false, "개발용: 창을 띄우지 않는다")
	flag.Parse()

	defaultDir := filepath.Join(base, "자료")
	settings := filepath.Join(base, ".data-folder")
	explicit := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "data" {
			explicit = true
		}
	})
	if !explicit {
		*dir = remembered(settings, defaultDir)
	}
	var mkErr error
	filterFile := filepath.Join(base, ".exclude-latin")
	setting, _ := os.ReadFile(filterFile)
	excludeLatin := string(setting) == "true"
	if explicit || *dir == defaultDir {
		mkErr = os.MkdirAll(*dir, 0755)
	}
	if *check {
		s, ok := filteredReport(*dir, excludeLatin)
		out := filepath.Join(filepath.Dir(*dir), "점검결과.txt")
		os.WriteFile(out, []byte(strings.ReplaceAll(s, "\n", "\r\n")), 0o644)
		fmt.Print(s)
		if !ok {
			os.Exit(1)
		}
		return
	}
	if mkErr != nil && explicit {
		alert("자료 폴더를 만들 수 없습니다.\n\n" + *dir + "\n\n프로그램을 바탕 화면이나 문서 폴더처럼 쓰기가 되는 곳으로 옮긴 뒤 다시 실행하십시오.")
		return
	}
	a := &app{dir: *dir, key: *key, settings: settings, filterFile: filterFile, excludeLatin: excludeLatin, defaultDir: defaultDir}
	if a.key == "" {
		b := make([]byte, 16)
		rand.Read(b)
		a.key = hex.EncodeToString(b)
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		alert("프로그램을 시작하지 못했습니다.\n\n" + err.Error())
		return
	}
	a.building, a.step = true, "준비 중"
	go func() { a.build(false); a.watch() }()
	go http.Serve(ln, a.handler())
	url := fmt.Sprintf("http://%s/?k=%s", ln.Addr(), a.key)
	if *noWin {
		fmt.Println(url)
		select {}
	}
	runWindow(url, func() { a.waitBrowserClosed() })
}

// waitBrowserClosed 는 브라우저로 띄운 화면이 모두 닫힐 때까지 기다린다.
func (a *app) waitBrowserClosed() {
	start := time.Now()
	for range time.Tick(time.Second) {
		if a.conns.Load() > 0 {
			continue
		}
		last := a.lastOut.Load()
		if last == 0 {
			if time.Since(start) > 2*time.Minute {
				return
			}
			continue
		}
		if time.Now().Unix()-last > 5 {
			return
		}
	}
}

func displayMap(dir string) map[string]string {
	var names map[string]string
	data, err := os.ReadFile(filepath.Join(dir, "_display.json"))
	if err != nil || json.Unmarshal(data, &names) != nil {
		return nil
	}
	return names
}
func loadDisplayCorpus(dir string) (*engine.Corpus, error) {
	return engine.LoadWithLabels(dir, displayMap(dir))
}
func displayFolder(dir, n string) string {
	for folder, label := range displayMap(dir) {
		if label == n && checkName(folder) == nil && filepath.IsLocal(folder) {
			return folder
		}
	}
	return n
}
