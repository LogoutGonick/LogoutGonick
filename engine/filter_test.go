package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAnalysisFilter(t *testing.T) {
	cases := []struct{ in, want string }{
		{"5. ai기반 먼지제거 기능", "5. ai기반 먼지제거 기능"},
		{"[사진] 국산 렌즈의 맛", "[사진] 국산 렌즈의 맛"},
		{"오pen.kakao.com/o/Ab12", ""},
		{"보세요 오pen . kakao . com/o/abc ㅋㅋ", "보세요 ㅋㅋ"},
		{"보세요 OPEN[.]KAKAO[.]COM/o/abc 좋아요", "보세요 좋아요"},
		{"유튜브 https://youtu.be/Abc123?t=40 확인", "유튜브 확인"},
		{"오늘\nwww.youtube.com/watch?v=abcd&k=3\n내일", "오늘\n내일"},
		{"공유 youtu．be/xx-1 공유", "공유 공유"},
		{"[디시콘]\n[동영상]", ""},
		{"o\u200dpen.kakao.com/o/xx", ""},
		{"<iframe src=\"https://youtube.com/embed/ABC\"></iframe>", ""},
		{"<video controls>\n<source src=\"movie.mp4\">\n</video>", ""},
		{"http://example.co.kr/test", ""},
		{"카메라 Nikon F3 좋아요 ㅋㅋ\n\n아  진짜?", "카메라 Nikon F3 좋아요 ㅋㅋ\n\n아  진짜?"},
		{"노출 1.5초. 3.14 ㅋㅋ", "노출 1.5초. 3.14 ㅋㅋ"},
	}
	for _, c := range cases {
		if got := AnalysisText(c.in, false); got != c.want {
			t.Errorf("%q => %q, want %q", c.in, got, c.want)
		}
	}
	if got := AnalysisText("영문 hello world 반가워요 ㅋㅋ", true); got != "영문 반가워요 ㅋㅋ" {
		t.Fatal(got)
	}
	if got := AnalysisText("English only!", true); got != "" {
		t.Fatal(got)
	}
}

func TestFilterOnDisk(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "CameraUser(code123)", "댓글.txt")
	src := "=====\n@식별코드: code123\n@닉네임: CameraUser\n@thread_id: abc\n오pen.kakao.com/o/Ab12\n=====\n@식별코드: code123\n@닉네임: CameraUser\n@thread_id: xyz\nhello 반갑습니다 ㅋㅋ"
	write(t, path, []byte(src))
	c, err := LoadFiltered(root, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if c.Skipped != 1 || c.Filtered != 1 || len(c.People) != 1 || c.People[0].Name != "CameraUser(code123)" || len(c.People[0].Texts) != 1 {
		t.Fatal(c)
	}
	tx := c.People[0].Texts[0]
	if tx.Body != "반갑습니다 ㅋㅋ" || tx.Meta["thread_id"] != "xyz" {
		t.Fatal(tx)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != src {
		t.Fatal("원문 변경")
	}
}
