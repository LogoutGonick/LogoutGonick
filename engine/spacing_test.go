package engine

import "testing"

func TestHangulSpacing(t *testing.T) {
	const key = "한글 사이를 띄운 비율="
	for text, want := range map[string]string{
		"가나다라마바사":    "띄어쓰기 없음",
		"가나다   라마바":  "20~30% 미만",
		"가나 다라 마바":   "30% 이상",
		"가나다. 라마바 사": "20~30% 미만",
	} {
		if !habitsOf(text)[key+want] {
			t.Errorf("%q: %s", text, want)
		}
	}
}
