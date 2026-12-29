package engine

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/unicode/norm"
)

func write(t *testing.T, p string, b []byte) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseFileKeepsBodyVerbatim(t *testing.T) {
	src := "=====\r\n@날짜: 2026-01-01\r\n@출처: 게시판\r\n첫 줄..  두 칸\r\n\r\n\r\n셋째 문단 됬다\r\n=====\r\n@종류: 댓글\r\nㅋㅋ\r\n@날짜: 본문 속 골뱅이\r\n ===== 앞에 빈칸\r\n=====\r\n"
	ts, is := ParseFile(src, "x")
	if len(ts) != 2 || len(is) != 0 {
		t.Fatalf("글 %d건, 문제 %v", len(ts), is)
	}
	if ts[0].Body != "첫 줄..  두 칸\n\n\n셋째 문단 됬다" || ts[0].Meta["출처"] != "게시판" {
		t.Fatalf("%q %v", ts[0].Body, ts[0].Meta)
	}
	if ts[1].Body != "ㅋㅋ\n@날짜: 본문 속 골뱅이\n ===== 앞에 빈칸" {
		t.Fatalf("%q", ts[1].Body)
	}
	if one, _ := ParseFile("구분선 없는 파일은\n글 하나", "x"); len(one) != 1 {
		t.Fatal("구분선 없는 파일")
	}
	if _, is := ParseFile("=====\n@작성자: 철수\n본문", "x"); len(is) != 1 {
		t.Fatal("모르는 정보 줄을 알려야 한다")
	}
}

func TestLoadCorpusChecks(t *testing.T) {
	d := t.TempDir()
	body := "=====\n이것은 충분히 긴 시험용 글입니다\n=====\n이것은 충분히 긴 시험용 글입니다\n=====\n다른 글\n"
	write(t, filepath.Join(d, norm.NFD.String("가나"), "a.txt"), []byte("\xef\xbb\xbf"+body))
	cp, _ := korean.EUCKR.NewEncoder().Bytes([]byte("=====\n이것은 충분히 긴 시험용 글입니다\n"))
	write(t, filepath.Join(d, "다라", "하위", "b.txt"), cp)
	write(t, filepath.Join(d, "_보류", "c.txt"), []byte("무시"))
	write(t, filepath.Join(d, "떠돌이.txt"), []byte("밖"))
	write(t, filepath.Join(d, "다라", "그림.png"), []byte{1})
	c, err := LoadCorpus(d)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.People) != 2 || c.People[0].Name != "가나" || len(c.People[0].Texts) != 2 || len(c.People[1].Texts) != 1 {
		t.Fatalf("%+v", c.People)
	}
	all := fmt.Sprint(c.Issues)
	for _, w := range []string{"인물 폴더 밖", "CP949", "똑같은 글이 '가나'", "중복되어 1건", ".txt 파일이 아니라서"} {
		if !strings.Contains(all, w) {
			t.Errorf("점검에서 빠짐: %s\n%s", w, all)
		}
	}
}

func habitsOf(s string) map[string]bool {
	m := map[string]bool{}
	for _, o := range extractHabits([]rune(Normalize(s))) {
		m[o.name+"="+o.val] = true
	}
	return m
}

func TestHabits(t *testing.T) {
	for _, c := range []struct {
		s    string
		want []string
	}{
		{"글쎄요...\n\n모르겠네요", []string{"말줄임표 모양=...", "문장과 문장 사이=엔터 2번", "줄바꿈 엔터 횟수=엔터 2번", "문장 끝 말투=~네요", "글의 맨 끝=부호 없음"}},
		{"할수 있을것같다", []string{"'할 수' 띄어쓰기=할수", "'것 같다' 띄어쓰기=것같", "문장 끝 말투=~다(평서체)"}},
		{"그러면 않되 됬어 몇일 괜찬아", []string{"안/않 구분=않되(잘못)", "됐/됬=됬", "며칠/몇일=몇일", "괜찮/괜찬=괜찬"}},
		{"아ㅋㅋㅋ 진짜  웃겨ㅠㅠ", []string{"ㅋ 개수=ㅋㅋㅋ", "ㅋㅋ 앞=붙여 씀", "빈칸 여러 개=두 칸 이상", "우는 표시=ㅠㅠ"}},
		{"평점 3.5점", []string{"글에 ㅋ·ㅎ을=안 씀"}},
		{"확인했습니다.", []string{"문장 끝 말투=~습니다체", "문장 끝 부호=마침표", "ㅆ 받침=ㅆ으로 씀"}},
	} {
		got := habitsOf(c.s)
		for _, w := range c.want {
			if !got[w] {
				t.Errorf("%q 에서 %q 를 못 찾음: %v", c.s, w, got)
			}
		}
	}
	if habitsOf("평점 3.5점")["마침표 개수=."] {
		t.Error("소수점은 마침표가 아니다")
	}
}

func mk(n string, bodies ...string) Person {
	p := Person{Name: n}
	for _, b := range bodies {
		p.Texts = append(p.Texts, Text{Body: Normalize(b)})
	}
	return p
}

// 내용이 완전히 같고 엔터·말줄임 습관만 다른 두 사람을 가려내는지 본다.
func TestLayoutOnly(t *testing.T) {
	subj := []string{"오늘 날씨", "어제 회의", "저녁 메뉴", "버스 시간", "숙제 분량", "강아지 산책", "새 책상", "주말 계획", "감기 기운", "택배 상자", "동네 빵집", "영화 예매"}
	var a, b, cc []string
	for _, s := range subj {
		a = append(a, s+" 얘기 좀 하자\n\n나는 괜찮았어\n\n너는 어때")
		b = append(b, s+" 얘기 좀 하자\n나는 괜찮았어\n너는 어때")
		cc = append(cc, s+" 얘기 좀 하자... 나는 괜찮았어... 너는 어때...")
	}
	e, err := Build(&Corpus{People: []Person{mk("두번", a...), mk("한번", b...), mk("점점", cc...)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for want, s := range map[string]string{
		"두번": "기차표 구했어\n\n내일 출발이야", "한번": "기차표 구했어\n내일 출발이야", "점점": "기차표 구했어... 내일 출발이야...",
	} {
		r := e.Analyze(s)
		if r.Cands[0].Name != want || r.Cands[0].P < 0.6 {
			t.Errorf("%s: %s %.2f", want, r.Cands[0].Name, r.Cands[0].P)
		}
		sum := 0.0
		for _, c := range r.Cands {
			sum += c.P
			if math.IsNaN(c.P) {
				t.Fatal("NaN")
			}
		}
		if math.Abs(sum-1) > 1e-9 {
			t.Errorf("확률 합 %v", sum)
		}
	}
}

func TestExampleCharacters(t *testing.T) {
	c, err := LoadCorpus("../example")
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range c.Issues {
		if i.Level == "오류" || !strings.Contains(i.Msg, "늘리면") {
			t.Errorf("예시 자료 점검: %+v", i)
		}
	}
	e, err := Build(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range [][2]string{
		{"강도윤", "열쇠를 누가 가져갔는지는 알고 있음..\n말은 안 할게"},
		{"박만수", "허허 오늘은 날이 춥네요,,  감기들 조심하세요"},
		{"윤서아", "다들 잘 주무셨어요?\n\n저는 한숨도 못 잤어요~"},
		{"이수진", "회의록을 첨부합니다.\n누락된 부분은 내일까지 알려 주시기 바랍니다."},
		{"한지호", "아 졸려ㅋㅋㅋ 오늘 회의 걍 안감"},
	} {
		if r := e.Analyze(q[1]); r.Cands[0].Name != q[0] {
			t.Errorf("%s 의 글을 %s 로 봄", q[0], r.Cands[0].Name)
		}
	}
	e2, _ := Build(c, nil)
	if !reflect.DeepEqual(e.Analyze("같은 글이면 같은 답이 나와야 함.."), e2.Analyze("같은 글이면 같은 답이 나와야 함..")) {
		t.Error("실행할 때마다 결과가 다르다")
	}
	if len(e.Profiles()) != 5 {
		t.Error("지문 요약")
	}
}

func TestEdgeInputs(t *testing.T) {
	if _, err := Build(&Corpus{People: []Person{mk("혼자", "글")}}, nil); err == nil {
		t.Error("한 명이면 오류여야 한다")
	}
	e, err := Build(&Corpus{People: []Person{mk("갑", "안녕"), mk("을", "하이 ㅋㅋ"), mk("빈", "")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.Profiles()
	for _, s := range []string{"", "  \n ", "?", "ㅋ", "hello world", "😀😀", "\n\n\n", "=====", strings.Repeat("긴 글이다. ", 20000), "가\x00나", "https://a.b/c?d=e"} {
		r := e.Analyze(s)
		for _, c := range r.Cands {
			if math.IsNaN(c.P) || c.P < 0 || c.P > 1 {
				t.Errorf("%.10q: %v", s, c.P)
			}
		}
	}
}

func TestSplitKeepsText(t *testing.T) {
	long := strings.Repeat("이것은 한 문장입니다. 다음 문장이에요!\n", 60)
	n := 0
	for _, p := range pieces(Normalize(long)) {
		k := len([]rune(p))
		if k > pieceMax {
			t.Fatal("조각이 너무 김")
		}
		n += k
	}
	if n < len([]rune(long))*9/10 {
		t.Fatalf("글이 사라짐 %d", n)
	}
}
