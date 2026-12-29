package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// ---- 보정 모형 (합성 표본) ----

// synthRows 는 정답 확률이 sigmoid(bias + slope·로짓 + lenSlope·길이) 인 시험 표본을 만든다.
func synthRows(n int, seed int64, bias, slope, lenSlope float64) []trial {
	rng := rand.New(rand.NewSource(seed))
	rows := make([]trial, n)
	for i := range rows {
		p := .3 + .69*rng.Float64()
		size := 5 + rng.Intn(300)
		x := predictors(p, size)
		rows[i] = trial{p, size, rng.Float64() < sigmoid(bias+slope*x[1]+lenSlope*x[2])}
	}
	return rows
}

func TestGradeBands(t *testing.T) {
	want := []struct {
		p     float64
		grade string
	}{
		{0, "판단 곤란"}, {.199, "판단 곤란"}, {.2, "약한 단서"}, {.399, "약한 단서"},
		{.4, "가능성 있음"}, {.599, "가능성 있음"}, {.6, "유력"}, {.799, "유력"},
		{.8, "매우 유력"}, {.899, "매우 유력"}, {.9, "높은 신뢰도"}, {1, "높은 신뢰도"},
	}
	names := map[string]bool{}
	for _, w := range want {
		if got := grade(w.p); got != w.grade {
			t.Errorf("grade(%v) = %q, want %q", w.p, got, w.grade)
		}
		names[w.grade] = true
	}
	if len(names) != 6 {
		t.Errorf("등급이 여섯 개여야 한다: %v", names)
	}
}

func TestFitConfidenceNeedsThirtyRows(t *testing.T) {
	rows := synthRows(minCalibration, 1, -.5, .5, 0)
	for n, wantEstimate := range map[int]bool{0: false, 1: false, minCalibration - 1: false, minCalibration: true} {
		cal := fitConfidence(rows[:n])
		c := cal.predict(.8, .3, 60)
		if (c.Estimate != nil) != wantEstimate || c.N != n {
			t.Errorf("표본 %d건: 추정 %v, N=%d", n, c.Estimate, c.N)
		}
		if !wantEstimate && (c.Grade != "표본 부족" || cal.weights != confidencePrior || c.Low) {
			t.Errorf("표본 %d건에서 추정하면 안 된다: %+v", n, c)
		}
		if wantEstimate && (math.IsNaN(*c.Estimate) || *c.Estimate <= 0 || *c.Estimate >= 1 || c.Grade != grade(*c.Estimate)) {
			t.Errorf("추정값이 이상하다: %+v", c)
		}
		if math.Abs(c.Gap-.5) > 1e-12 || c.Length != 60 {
			t.Errorf("격차·길이가 보존되어야 한다: %+v", c)
		}
	}
}

func TestFitConfidenceCorrectsOverconfidence(t *testing.T) {
	// 모형이 확신하는 만큼 맞지 않고, 긴 글일수록 더 잘 맞는 자료.
	const bias, slope, lenSlope = -.5, .5, .4
	cal := fitConfidence(synthRows(6000, 2, bias, slope, lenSlope))
	truth := func(p float64, size int) float64 {
		x := predictors(p, size)
		return sigmoid(bias + slope*x[1] + lenSlope*x[2])
	}
	if math.Abs(.97-truth(.97, 50)) < .15 {
		t.Fatal("시험 자료가 과신하는 자료가 아니다")
	}
	for _, size := range []int{10, 50, 200} {
		prev := 0.
		for _, p := range []float64{.4, .5, .7, .9, .97} {
			est := *cal.predict(p, 0, size).Estimate
			if math.Abs(est-truth(p, size)) > .05 {
				t.Errorf("p=%v 길이 %d: 추정 %.3f, 실제 %.3f", p, size, est, truth(p, size))
			}
			if est <= prev || est <= 0 || est >= 1 {
				t.Errorf("1위 확률이 높을수록 추정이 커져야 한다: p=%v 길이 %d %.3f(앞 %.3f)", p, size, est, prev)
			}
			prev = est
		}
	}
	if short, long := *cal.predict(.8, 0, 10).Estimate, *cal.predict(.8, 0, 200).Estimate; long <= short {
		t.Errorf("자료에서 긴 글이 더 잘 맞았으므로 길이 효과가 반영되어야 한다: %.3f %.3f", short, long)
	}
}

func TestFitConfidenceNeverRewardsLowerScore(t *testing.T) {
	// 자료에서는 1위 확률이 높을수록 오히려 더 자주 틀렸더라도, 같은 길이에서
	// 점수가 높은 쪽의 추정이 낮아지지는 않는다(로짓 계수 하한 0).
	cal := fitConfidence(synthRows(3000, 3, .5, -.8, 0))
	if cal.weights[1] != 0 {
		t.Fatalf("로짓 계수는 0 이상이어야 한다: %v", cal.weights)
	}
	low, high := *cal.predict(.4, 0, 50).Estimate, *cal.predict(.95, 0, 50).Estimate
	if low != high {
		t.Errorf("점수 효과가 0이면 같은 길이에서 추정이 같아야 한다: %v %v", low, high)
	}
}

func TestFitConfidenceStable(t *testing.T) {
	rows := synthRows(2000, 4, -.3, .6, .2)
	base := fitConfidence(rows)

	// 표본 순서가 달라도 같은 계수.
	shuffled := append([]trial(nil), rows...)
	rand.New(rand.NewSource(9)).Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
	other := fitConfidence(shuffled)
	for j := range base.weights {
		if math.Abs(base.weights[j]-other.weights[j]) > 1e-9 {
			t.Errorf("표본 순서에 따라 계수가 달라짐: %v %v", base.weights, other.weights)
		}
	}

	// 표본 몇 건이 빠져도 추정이 거의 같다.
	fewer := fitConfidence(rows[:len(rows)-40])
	for _, p := range []float64{.5, .8, .95} {
		a, b := *base.predict(p, 0, 50).Estimate, *fewer.predict(p, 0, 50).Estimate
		if math.Abs(a-b) > .03 {
			t.Errorf("p=%v: 표본 2%%를 빼자 %.3f → %.3f", p, a, b)
		}
	}

	// 같은 입력은 항상 같은 출력.
	if again := fitConfidence(rows); !reflect.DeepEqual(base, again) {
		t.Error("같은 표본인데 결과가 다르다")
	}
}

func TestFitConfidenceExtremeRows(t *testing.T) {
	var rows []trial
	for i, p := range []float64{0, 1e-9, .5, 1 - 1e-12, 1} {
		for k := 0; k < 8; k++ {
			rows = append(rows, trial{p, i * k, (i+k)%2 == 0})
		}
	}
	allRight := make([]trial, 40)
	allWrong := make([]trial, 40)
	for i := range allRight {
		allRight[i] = trial{.9, 50, true}
		allWrong[i] = trial{.9, 50, false}
	}
	for name, r := range map[string][]trial{"극단값": rows, "모두 정답": allRight, "모두 오답": allWrong} {
		cal := fitConfidence(r)
		for _, w := range cal.weights {
			if math.IsNaN(w) || math.IsInf(w, 0) {
				t.Fatalf("%s: 계수가 유한하지 않다 %v", name, cal.weights)
			}
		}
		for _, p := range []float64{0, .5, 1} {
			for _, size := range []int{0, 1, 5000} {
				e := *cal.predict(p, 0, size).Estimate
				if math.IsNaN(e) || e < 0 || e > 1 {
					t.Errorf("%s: p=%v 길이 %d → %v", name, p, size, e)
				}
			}
		}
	}
	if r, w := *fitConfidence(allRight).predict(.9, 0, 50).Estimate, *fitConfidence(allWrong).predict(.9, 0, 50).Estimate; !(r > .9 && w < .5 && r > w) {
		t.Errorf("모두 맞은 자료와 모두 틀린 자료의 추정이 방향이 맞아야 한다: %.3f %.3f", r, w)
	}
}

func TestPredictNearbyAndLowSupport(t *testing.T) {
	var rows []trial
	for i := 0; i < 40; i++ {
		rows = append(rows, trial{.9, 50, i%10 != 0})
	}
	for i := 0; i < 5; i++ {
		rows = append(rows, trial{.5, 50, i%2 == 0}) // 확률이 다름
	}
	rows = append(rows, trial{.9, 500, true}) // 길이가 다름
	cal := fitConfidence(rows)

	c := cal.predict(.88, .5, 60)
	if c.N != len(rows) || c.Nearby != 40 || c.Low || c.Estimate == nil {
		t.Errorf("가까운 표본 40건이어야 한다: %+v", c)
	}
	if got := cal.predict(.88, .5, 120).Nearby; got != 0 {
		t.Errorf("길이가 두 배를 넘으면 비슷하지 않다: %d", got)
	}
	if got := cal.predict(.88, .5, 100).Nearby; got != 40 {
		t.Errorf("길이가 정확히 두 배면 비슷하다: %d", got)
	}
	if c := cal.predict(.7, .2, 50); c.Nearby != 0 || !c.Low || c.Estimate == nil {
		t.Errorf("비슷한 표본이 없으면 추정은 하되 경고해야 한다: %+v", c)
	}
	if c := cal.predict(.58, .2, 50); c.Nearby != 5 || !c.Low {
		t.Errorf("비슷한 표본 5건이면 경고: %+v", c)
	}
}

func TestConfidenceJSON(t *testing.T) {
	e := .62
	b, err := json.Marshal(Confidence{Gap: .25, N: 31, Nearby: 12, Length: 44, Estimate: &e, Grade: "유력"})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal(b, &m)
	for _, k := range []string{"gap", "n", "nearby", "length", "low", "estimate", "grade"} {
		if _, ok := m[k]; !ok {
			t.Errorf("JSON 에 %q 가 없다: %s", k, b)
		}
	}
	b, _ = json.Marshal(Confidence{Grade: "표본 부족"})
	if !strings.Contains(string(b), `"estimate":null`) {
		t.Errorf("추정이 없으면 null: %s", b)
	}
}

// ---- 시험/학습 분할 ----

func splitKeys(t Text) []string {
	var keys []string
	if b := strings.Join(strings.Fields(Normalize(t.Body)), ""); b != "" {
		keys = append(keys, "body:"+b)
	}
	if id := t.Meta["thread_id"]; id != "" {
		keys = append(keys, "thread:"+id)
	}
	return keys
}

func TestCalibrationSplitKeepsGroupsTogether(t *testing.T) {
	c := &Corpus{}
	for a := 0; a < 5; a++ {
		p := Person{Name: fmt.Sprintf("p%d", a)}
		n := 12
		switch a {
		case 3:
			n = 3
		case 4:
			n = 1
		}
		for i := 0; i < n; i++ {
			p.Texts = append(p.Texts, Text{Body: fmt.Sprintf("글 %d-%d 입니다", a, i), Meta: map[string]string{}})
		}
		c.People = append(c.People, p)
	}
	for i := 0; i < 4; i++ {
		c.People[0].Texts[i].Meta["thread_id"] = "t1"
	}
	c.People[1].Texts[0].Meta["thread_id"] = "t1" // 다른 사람의 글과 같은 게시물
	c.People[2].Texts[0].Body = "글  1-0   입니다"    // 1번 글과 띄어쓰기만 다른 같은 본문(이어서 묶임)
	for i := range c.People[3].Texts {            // 한 사람의 글이 전부 한 게시물
		c.People[3].Texts[i].Meta["thread_id"] = "solo"
	}

	docs := calibrationSplit(c)
	total := 0
	for _, p := range c.People {
		total += len(p.Texts)
	}
	if len(docs) != total {
		t.Fatalf("글 %d건 중 %d건만 분할", total, len(docs))
	}

	// 같은 thread_id 이거나 같은 본문이면, 이어진 것까지 모두 같은 묶음.
	seen := map[string]int{}
	used := map[int]bool{}
	for _, d := range docs {
		if d.fold < -1 || d.fold >= calibrationFold {
			t.Fatalf("묶음 번호 범위: %d", d.fold)
		}
		used[d.fold] = true
		for _, k := range splitKeys(d.text) {
			if f, ok := seen[k]; ok && f != d.fold {
				t.Errorf("%s 인 글이 묶음 %d 와 %d 로 갈렸다", k, f, d.fold)
			}
			seen[k] = d.fold
		}
	}
	chain := []int{docIndex(docs, 0, 0), docIndex(docs, 0, 3), docIndex(docs, 1, 0), docIndex(docs, 2, 0)}
	for _, i := range chain[1:] {
		if docs[i].fold != docs[chain[0]].fold {
			t.Errorf("여러 단계로 이어진 글이 갈렸다: %v", chain)
		}
	}

	// 어느 묶음을 빼도 모든 후보가 학습에 남는다.
	for a := range c.People {
		for k := 0; k < calibrationFold; k++ {
			left := false
			for _, d := range docs {
				left = left || (d.author == a && d.fold != k)
			}
			if !left {
				t.Errorf("묶음 %d 를 빼면 후보 %d 의 글이 학습에서 사라진다", k, a)
			}
		}
	}
	for _, a := range []int{3, 4} { // 글이 한 묶음뿐인 사람은 학습에만 쓴다.
		for _, d := range docs {
			if d.author == a && d.fold != -1 {
				t.Errorf("후보 %d 의 글이 시험으로 빠졌다", a)
			}
		}
	}
	if !used[0] && !used[1] && !used[2] {
		t.Error("시험으로 나뉜 글이 없다")
	}
	if !reflect.DeepEqual(docs, calibrationSplit(c)) {
		t.Error("분할이 실행마다 다르다")
	}
}

func docIndex(docs []quizText, author, n int) int {
	for i, d := range docs {
		if d.author == author {
			if n == 0 {
				return i
			}
			n--
		}
	}
	return -1
}

// ---- 판별기 통합 ----

func calibCorpus() *Corpus {
	subj := []string{"버스", "회의", "점심", "숙제", "산책", "택배", "영화", "빵집", "날씨", "주말"}
	c := &Corpus{}
	for _, s := range []struct {
		name, end string
		n         int
	}{{"갑", "했음ㅋㅋ", 30}, {"을", "했습니다.", 36}, {"병", "했어요~", 42}} {
		p := Person{Name: s.name}
		for i := 0; i < s.n; i++ {
			p.Texts = append(p.Texts, Text{Body: Normalize(fmt.Sprintf("%s %d번 얘기를 %s", subj[i%len(subj)], i, s.end))})
		}
		c.People = append(c.People, p)
	}
	return c
}

var (
	calOnce   sync.Once
	calFull   *Engine // Build: 순위 + 신뢰도
	calRanker *Engine // 신뢰도 보정을 뺀 판별기
	calErr    error
)

func calEngines(t *testing.T) (*Engine, *Engine) {
	t.Helper()
	calOnce.Do(func() {
		if calFull, calErr = Build(calibCorpus(), nil); calErr == nil {
			calRanker, calErr = buildRanker(calibCorpus(), nil)
		}
	})
	if calErr != nil {
		t.Fatal(calErr)
	}
	return calFull, calRanker
}

var calQueries = []string{"버스 3번 얘기를 했음ㅋㅋ", "회의 5번 얘기를 했습니다.", "점심 7번 얘기를 했어요~", "네", "처음 보는 문장이에요 ㅎㅎ"}

// 보정은 순위, 후보별 확률, 명단 밖 확률, 기본 자가 시험을 전혀 바꾸지 않는다.
func TestConfidenceKeepsRankingAndOutside(t *testing.T) {
	full, ranker := calEngines(t)
	if !reflect.DeepEqual(full.Self, ranker.Self) {
		t.Error("기본 자가 시험이 신뢰도 보정으로 바뀌었다")
	}
	for _, q := range calQueries {
		for _, mode := range []Mode{Style, Practical} {
			got, want := full.AnalyzeMode(q, mode), ranker.AnalyzeMode(q, mode)
			if want.Confidence != nil {
				t.Fatal("보정 없는 판별기에는 신뢰도가 없어야 한다")
			}
			if got.Confidence == nil {
				t.Fatalf("%q %s: 신뢰도가 없다", q, mode)
			}
			if !got.HasOpen || got.Outside != want.Outside {
				t.Errorf("%q %s: 명단 밖 확률이 바뀜 %v %v", q, mode, got.Outside, want.Outside)
			}
			got.Confidence = nil
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%q %s: 순위나 확률이 바뀜", q, mode)
			}
		}
	}
}

// 두 모드 모두 자기 모드의 표본으로 따로 보정한다.
func TestBothModesCalibratedIndependently(t *testing.T) {
	full, _ := calEngines(t)
	if len(full.conf) != 2 {
		t.Fatalf("두 모드의 보정이 필요하다: %d", len(full.conf))
	}
	for _, mode := range []Mode{Style, Practical} {
		cal := full.conf[mode]
		if len(cal.rows) < minCalibration {
			t.Fatalf("%s: 시험 표본 %d건", mode, len(cal.rows))
		}
		for _, q := range calQueries {
			r := full.AnalyzeMode(q, mode)
			c := r.Confidence
			if c == nil || c.Estimate == nil {
				t.Fatalf("%s %q: 추정이 있어야 한다: %+v", mode, q, c)
			}
			if *c.Estimate <= 0 || *c.Estimate >= 1 || c.Grade != grade(*c.Estimate) {
				t.Errorf("%s %q: 추정 %v 등급 %s", mode, q, *c.Estimate, c.Grade)
			}
			if c.N != len(cal.rows) || c.Nearby > c.N || c.Length != r.Size {
				t.Errorf("%s %q: %+v", mode, q, c)
			}
			if math.Abs(c.Gap-(r.Cands[0].P-r.Cands[1].P)) > 1e-15 || c.Gap < 0 {
				t.Errorf("%s %q: 격차 %v", mode, q, c.Gap)
			}
			if want := cal.predict(r.Cands[0].P, r.Cands[1].P, r.Size); !reflect.DeepEqual(c, want) {
				t.Errorf("%s %q: 다른 모드의 보정을 썼다", mode, q)
			}
		}
	}
	if reflect.DeepEqual(full.conf[Style].rows, full.conf[Practical].rows) {
		t.Error("두 모드의 시험 결과가 같다. 모드마다 따로 채점해야 한다")
	}
	if got := full.AnalyzeMode(calQueries[0], "").Confidence; !reflect.DeepEqual(got, full.AnalyzeMode(calQueries[0], Style).Confidence) {
		t.Error("모드를 비우면 문체 판별로 보정해야 한다")
	}
}

func TestConfidenceEmptyInput(t *testing.T) {
	full, _ := calEngines(t)
	for _, q := range []string{"", "  \n ", "\n\n"} {
		for _, mode := range []Mode{Style, Practical} {
			if r := full.AnalyzeMode(q, mode); r.Confidence != nil || len(r.Cands) != 0 {
				t.Errorf("%q: 빈 글에는 신뢰도가 없어야 한다: %+v", q, r.Confidence)
			}
		}
	}
}

func TestConfidenceBuildIsReproducible(t *testing.T) {
	full, _ := calEngines(t)
	again := calibrateModes(calibCorpus(), nil)
	if !reflect.DeepEqual(full.conf, again) {
		t.Error("같은 자료인데 보정이 다르다")
	}
}

func TestInsufficientDataGivesNoEstimate(t *testing.T) {
	same := &Corpus{} // 본문이 모두 같아 한 묶음이 되므로 시험할 글이 없다.
	for i, n := range []int{3, 6, 15} {
		p := Person{Name: []string{"A", "B", "C"}[i]}
		for range n {
			p.Texts = append(p.Texts, Text{Body: "오늘은 눈이 올 것 같아요."})
		}
		same.People = append(same.People, p)
	}
	tiny := &Corpus{People: []Person{
		mk("갑", "안녕하세요 오늘 날씨 좋네요", "저녁에 뭐 먹을까요", "내일 봅시다"),
		mk("을", "ㅋㅋ 그래", "아 몰라", "하이"),
		mk("병", "네 알겠습니다", "확인했습니다.", "감사합니다"),
	}}
	for name, c := range map[string]*Corpus{"같은 본문": same, "적은 자료": tiny} {
		e, err := Build(c, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range []Mode{Style, Practical} {
			r := e.AnalyzeMode("안녕 내일 봐", mode)
			cf := r.Confidence
			if cf == nil || cf.Estimate != nil || cf.Grade != "표본 부족" || cf.N >= minCalibration || cf.Low {
				t.Fatalf("%s %s: 표본 부족이어야 한다: %+v", name, mode, cf)
			}
			if len(r.Cands) != 3 || math.Abs(cf.Gap-(r.Cands[0].P-r.Cands[1].P)) > 1e-15 || cf.Length != r.Size {
				t.Errorf("%s %s: 순위와 격차는 그대로 나와야 한다: %+v", name, mode, cf)
			}
			if name == "같은 본문" && (cf.N != 0 || e.conf[mode].rows != nil) {
				t.Errorf("시험할 글이 없으면 표본도 없어야 한다: %+v", cf)
			}
		}
	}
}

// 글자만 무작위로 섞은 자료에는 문체 차이가 없다. 빠진 글로 채점하면 찍는 수준이어야 하고,
// 같은 글을 학습에 넣고 채점하면 외워서 높게 나온다. 보정 표본이 앞쪽(빠진 글)이어야 새지 않은 것이다.
func TestCalibrationRowsAreHeldOut(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	syl := []rune("가나다라마바사아자차카타파하거너더러머버서어저처커터퍼허")
	c := &Corpus{}
	for _, name := range []string{"갑", "을", "병"} {
		p := Person{Name: name}
		for i := 0; i < 40; i++ {
			var b strings.Builder
			for n := 30 + rng.Intn(21); n > 0; n-- {
				if rng.Intn(4) == 0 {
					b.WriteByte(' ')
				} else {
					b.WriteRune(syl[rng.Intn(len(syl))])
				}
			}
			p.Texts = append(p.Texts, Text{Body: Normalize(b.String())})
		}
		c.People = append(c.People, p)
	}
	cal := calibrateModes(c, nil)
	rows := cal[Style].rows
	if len(rows) < 60 {
		t.Fatalf("시험 표본 %d건", len(rows))
	}
	right := 0
	for _, r := range rows {
		if r.correct {
			right++
		}
	}
	held := float64(right) / float64(len(rows))

	ranker, err := buildRanker(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	hit, n := 0, 0
	for _, p := range c.People {
		for _, tx := range p.Texts {
			if ranker.analyze(tx.Body, Style, false).Cands[0].Name == p.Name {
				hit++
			}
			n++
		}
	}
	inSample := float64(hit) / float64(n)
	t.Logf("빠진 글 %.2f, 학습에 쓴 글 %.2f", held, inSample)
	if held > .6 {
		t.Errorf("차이가 없는 자료인데 빠진 글 정확도가 %.2f: 시험 글이 학습에 새고 있다", held)
	}
	if inSample < held+.2 {
		t.Errorf("학습에 쓴 글(%.2f)이 빠진 글(%.2f)보다 뚜렷이 높아야 이 시험이 새는 것을 잡아낸다", inSample, held)
	}
	// 새지 않은 표본으로 보정했으니, 표본이 있는 범위에서는 추정의 평균이 실제 정답률과 맞는다.
	mean, raw := 0., 0.
	for _, r := range rows {
		mean += *cal[Style].predict(r.first, 0, r.size).Estimate / float64(len(rows))
		raw += r.first / float64(len(rows))
	}
	t.Logf("추정 평균 %.2f, 원래 1위 확률 평균 %.2f", mean, raw)
	if math.Abs(mean-held) > .08 {
		t.Errorf("보정한 추정의 평균 %.2f 가 실제 정답률 %.2f 와 맞지 않는다", mean, held)
	}
	// 표본이 없는 범위(1위 확률 90%)로 벗어나면 추정을 믿을 수 없다는 경고가 있어야 한다.
	if c := cal[Style].predict(.9, .05, 40); c.Nearby < minNearby && !c.Low {
		t.Errorf("비슷한 표본이 %d건뿐인데 경고가 없다", c.Nearby)
	}
}
