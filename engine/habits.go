package engine

import (
	"strconv"
	"strings"
	"unicode"
)

// 습관 변수: "문장을 무엇으로 끝내는가"처럼 사람이 이해할 수 있는 선택지 묶음이다.
// 관측 하나는 (변수, 값)이며, 사람마다 값의 비율이 다르다는 점을 이용한다.

// Area 는 화면에 보여 주는 증거 영역이다.
type Area int

const (
	AreaPunct Area = iota
	AreaSpace
	AreaSpell
	AreaTone
	AreaWord
	nArea
)

// AreaNames 는 영역의 표시 이름이다.
var AreaNames = [nArea]string{"문장부호·웃음", "띄어쓰기·줄바꿈", "맞춤법·오타", "말투·어미", "단어 선택"}

type habitObs struct {
	area Area
	name string // 변수 이름
	val  string // 값 이름
}

type habitSet struct{ obs []habitObs }

func (h *habitSet) add(a Area, name, val string) {
	h.obs = append(h.obs, habitObs{a, name, val})
}

func runBin(n int, unit string) string {
	switch {
	case n <= 4:
		return strings.Repeat(unit, n)
	case n <= 6:
		return strings.Repeat(unit, 5) + "~6개"
	case n <= 10:
		return unit + " 7~10개"
	}
	return unit + " 11개 이상"
}

// choice 는 같은 뜻을 적는 여러 방법이다. 왼쪽이 찾을 글자, 오른쪽이 값 이름(비면 찾은 글자).
type choice struct {
	area Area
	name string
	alts [][2]string
}

func c(a Area, name string, alts ...string) choice {
	ch := choice{area: a, name: name}
	for _, s := range alts {
		if i := strings.IndexByte(s, '='); i > 0 {
			ch.alts = append(ch.alts, [2]string{s[:i], s[i+1:]})
		} else {
			ch.alts = append(ch.alts, [2]string{s, s})
		}
	}
	return ch
}

// 순서가 앞선 후보가 먼저 일치하면 그 자리는 소비된다. 긴 표기를 앞에 둔다.
var choices = []choice{
	// 띄어쓰기
	c(AreaSpace, "'것 같다' 띄어쓰기", "것 같", "것같", "거 같=것 같", "거같=것같", "꺼 같=것 같", "꺼같=것같"),
	c(AreaSpace, "'수 있다/없다' 띄어쓰기", " 수 있=수 있", " 수 없=수 있", " 수있=수있", " 수없=수있", "수있", "수없=수있", "수 있", "수 없=수 있"),
	c(AreaSpace, "'할 수' 띄어쓰기", "할 수", "할수", "될 수=할 수", "될수=할수", "볼 수=할 수", "볼수=할수", "알 수=할 수", "알수=할수"),
	c(AreaSpace, "'안 하다' 띄어쓰기", "안 하", "안하", "안 되=안 하", "안되=안하", "안 돼=안 하", "안돼=안하", "안 나=안 하", "안나=안하", "안 보=안 하", "안보=안하", "안 좋=안 하", "안좋=안하", "안 했=안 하", "안했=안하"),
	c(AreaSpace, "'못 하다' 띄어쓰기", "못 하", "못하", "못 해=못 하", "못해=못하", "못 했=못 하", "못했=못하", "못 보=못 하", "못보=못하"),
	c(AreaSpace, "'~ㄹ 때' 띄어쓰기", "할 때", "할때", "볼 때=할 때", "볼때=할때", "을 때=할 때", "을때=할때", "릴 때=할 때", "릴때=할때", "갈 때=할 때", "갈때=할때"),
	c(AreaSpace, "'하는 거/것' 띄어쓰기", "는 거", "는거", "는 것=는 거", "는것=는거", "는 게=는 거", "는게=는거", "는 건=는 거", "는건=는거"),
	c(AreaSpace, "'때문' 띄어쓰기", " 때문", "때문=붙여 씀(때문)"),
	c(AreaSpace, "'해 주다/보다' 띄어쓰기", "해 주", "해주", "해 줘=해 주", "해줘=해주", "해 보=해 주", "해보=해주", "해 봐=해 주", "해봐=해주"),
	c(AreaSpace, "'한번' 띄어쓰기", "한 번", "한번"),
	c(AreaSpace, "'더 이상' 띄어쓰기", "더 이상", "더이상"),
	c(AreaSpace, "'좀 더' 띄어쓰기", "좀 더", "좀더"),
	c(AreaSpace, "'듯하다' 띄어쓰기", " 듯", "듯=붙여 씀(~듯)"),
	c(AreaSpace, "'이 사람/그 사람' 띄어쓰기", "이 사람", "이사람", "그 사람=이 사람", "그사람=이사람", "저 사람=이 사람", "저사람=이사람"),
	// 맞춤법
	c(AreaSpell, "됐/됬", "됐", "됬"),
	c(AreaSpell, "돼요/되요", "돼요", "되요", "돼서=돼요", "되서=되요", "돼는=돼는(잘못)"),
	c(AreaSpell, "안/않 구분", "않되=않되(잘못)", "않하=않되(잘못)", "않해=않되(잘못)", "않나=않되(잘못)", "않보=않되(잘못)", "지 안=~지 안(잘못)", "지안=~지 안(잘못)", "지 않=~지 않", "지않=~지 않"),
	c(AreaSpell, "괜찮/괜찬", "괜찮", "괜찬", "갠찮", "갠찬", "괞찮=괜찬"),
	c(AreaSpell, "많/만", "많이", "마니", "만이=만이(많이)", "많은=많이"),
	c(AreaSpell, "ㅆ 받침", "했=ㅆ으로 씀", "었=ㅆ으로 씀", "았=ㅆ으로 씀", "겠=ㅆ으로 씀", "있=ㅆ으로 씀", "햇=ㅅ으로 씀(햇·엇·잇)", "엇=ㅅ으로 씀(햇·엇·잇)", "앗=ㅅ으로 씀(햇·엇·잇)", "겟=ㅅ으로 씀(햇·엇·잇)", "잇=ㅅ으로 씀(햇·엇·잇)", "됫=ㅅ으로 씀(햇·엇·잇)", "갓=ㅅ으로 씀(햇·엇·잇)"),
	c(AreaSpell, "없/업", "없", "업다=업(없)", "업네=업(없)", "업는=업(없)", "업음=업(없)", "업어=업(없)", "엄다=업(없)", "엄네=업(없)", "음슴", "읎=업(없)"),
	c(AreaSpell, "같아/같애", "같아", "같애", "가타=가타(같아)", "가튼=가타(같아)"),
	c(AreaSpell, "며칠/몇일", "며칠", "몇일"),
	c(AreaSpell, "왠/웬", "웬만", "왠만", "왠지=웬만", "웬지=왠만"),
	c(AreaSpell, "어이없/어의없", "어이없", "어이 없=어이없", "어의없", "어의 없=어의없"),
	c(AreaSpell, "오랜만/오랫만", "오랜만", "오랫만"),
	c(AreaSpell, "역할/역활", "역할", "역활"),
	c(AreaSpell, "희한/희안", "희한", "희안"),
	c(AreaSpell, "금세/금새", "금세", "금새"),
	c(AreaSpell, "일부러/일부로", "일부러", "일부로"),
	c(AreaSpell, "굳이/구지", "굳이", "구지", "궂이=구지"),
	c(AreaSpell, "무난/문안", "무난", "문안"),
	c(AreaSpell, "어떡해/어떻해", "어떡해", "어떻해", "어떻게", "어떡게=어떻해", "어떠케=어떻해"),
	c(AreaSpell, "할게/할께", "할게", "할께", "갈게=할게", "갈께=할께", "을게=할게", "을께=할께", "볼게=할게", "볼께=할께", "줄게=할게", "줄께=할께"),
	c(AreaSpell, "거/꺼", "을거=~ㄹ거", "을꺼=~ㄹ꺼", "을 거=~ㄹ거", "을 꺼=~ㄹ꺼", "할거=~ㄹ거", "할꺼=~ㄹ꺼", "할 거=~ㄹ거", "할 꺼=~ㄹ꺼", "을걸=~ㄹ거", "을껄=~ㄹ꺼", "할걸=~ㄹ거", "할껄=~ㄹ꺼"),
	c(AreaSpell, "바라/바래", "바랍", "바람니=바래", "바래", "바라요=바랍", "바램"),
	c(AreaSpell, "낫다/낳다", "낫다", "낳다", "나은=낫다", "낳은", "낫네=낫다", "낳네=낳다"),
	c(AreaSpell, "뵙/봽", "봬요", "뵈요", "봬=봬요", "뵐=봬요"),
	c(AreaSpell, "ㅂ니다/ㅁ니다", "습니다", "슴다", "습니당", "슴니다=~ㅁ니다", "함니다=~ㅁ니다", "임니다=~ㅁ니다", "읍니다"),
	// 단어 선택
	c(AreaWord, "뭐/머/모", "뭐", "머야=머", "머가=머", "먼가=머", "머지=머", "머임=머", "모야=모", "뭔가=뭐", "뭔=뭐"),
	c(AreaWord, "너무/넘", "너무", " 넘 =넘", "넘넘=넘", "넘나", "느무", "너무너무"),
	c(AreaWord, "조금/좀", "조금", "쪼금", "쫌", "좀"),
	c(AreaWord, "그냥/걍", "그냥", "걍", "기냥", "그냥저냥=그냥"),
	c(AreaWord, "근데/그런데", "그런데", "근데", "헌데", "근대"),
	c(AreaWord, "그리고/글고", "그리고", "글고", "글구", "그리구"),
	c(AreaWord, "제일/젤/가장", "제일", "젤", "가장"),
	c(AreaWord, "아무튼/암튼/하여튼", "아무튼", "암튼", "하여튼", "여튼", "어쨌든", "어쨋든", "어쨌던"),
	c(AreaWord, "처음/첨", "처음", " 첨=첨"),
	c(AreaWord, "다음/담", "다음", " 담에=담", "담번=담"),
	c(AreaWord, "역시", "역시", "역쉬", "역쉬나=역쉬"),
	c(AreaWord, "정말/진짜", "정말", "진짜", "진심", "레알", "ㄹㅇ", "ㅈㄴ", "존나", "졸라", "매우", "아주", "완전", "엄청", "굉장히", "상당히", "무척", "참 =참", "몹시", "겁나", "개꿀", "핵꿀"),
	c(AreaWord, "자기를 부르는 말", "제가=저", "저는=저", "저도=저", "전 =저", "내가=나", "나는=나", "나도=나", "난 =나", "본인", "필자", "우리", "저희", "이몸"),
	c(AreaWord, "재미/잼", "재미있", "재밌", "재밋", "잼있", "잼나", "재미없", "노잼", "꿀잼", "재미나"),
	c(AreaWord, "부정 표현", "별로", "전혀", "절대", "결코", "도저히", "딱히"),
	c(AreaWord, "추측 표현", "아마", "혹시", "어쩌면", "설마", "분명", "확실히", "솔직히", "사실 =사실", "개인적", "갠적"),
	c(AreaWord, "이어 주는 말", "그래서", "그러나", "하지만", "그렇지만", "그러니까", "그니까", "따라서", "그러면", "그럼", "또한", "게다가", "그래도", "아니 =아니", "즉 =즉", "예를 들"),
	c(AreaWord, "좋다/조타", "좋", "조아", "조으", "조타", "죠아"),
	c(AreaWord, "이렇게/이케", "이렇게", "이케", "이러케", "그렇게", "그케", "그러케"),
	c(AreaWord, "~랑/~와/~하고", "이랑", "랑 =이랑", "하고 ", "와 ", "과 "),
	c(AreaWord, "초성체", "ㅇㅇ", "ㄴㄴ", "ㅇㅋ", "ㄱㄱ", "ㄷㄷ", "ㅂㅂ", "ㅅㄱ", "ㄱㅅ", "ㅈㅅ", "ㅅㅂ", "ㅆㅂ", "ㅂㅅ", "ㅇㅈ", "ㄹㅇ", "ㅈㄴ", "ㅊㅊ", "ㄱㅊ", "ㅁㅊ", "ㅁㄹ", "ㄴㅇㄱ", "ㅎㅇ", "ㅗㅗ", "ㅉㅉ"),
}

func (ch *choice) scan(s string, h *habitSet) {
	for i := 0; i < len(s); {
		hit := false
		for _, a := range ch.alts {
			if strings.HasPrefix(s[i:], a[0]) {
				h.add(ch.area, ch.name, strings.TrimSpace(a[1]))
				i += len(a[0])
				hit = true
				break
			}
		}
		if !hit {
			if s[i] < 0x80 {
				i++
			} else {
				i += 3
				if i > len(s) {
					i = len(s)
				}
				for i < len(s) && s[i]&0xC0 == 0x80 {
					i++
				}
			}
		}
	}
}

// ending 은 문장 끝 말투의 종류를 가린다.
func ending(b []rune) string {
	n := len(b)
	for n > 0 && !isHangul(b[n-1]) && !isJamo(b[n-1]) && !unicode.IsLetter(b[n-1]) {
		n--
	}
	if n == 0 {
		return ""
	}
	b = b[:n]
	from := 0
	if n > 5 {
		from = n - 5
	}
	s := string(b[from:])
	l := b[n-1]
	has := func(xs ...string) bool {
		for _, x := range xs {
			if strings.HasSuffix(s, x) {
				return true
			}
		}
		return false
	}
	switch {
	case has("습니다", "입니다", "합니다", "됩니다", "십시오", "습니까", "입니까", "합니까") || (has("니다", "니까") && n > 2 && (jong(b[n-3]) == 'ㅂ')):
		return "~습니다체"
	case has("슴다", "슴돠", "니당", "니닷", "슴니다", "읍니다"):
		return "~슴다/~니당 변형"
	case has("네요"):
		return "~네요"
	case has("군요", "구요", "고요"):
		return "~" + string(b[n-2:])
	case has("죠", "지요", "쥬"):
		return "~죠/~지요"
	case has("는데요", "은데요", "던데요"):
		return "~는데요"
	case has("거든요", "잖아요", "까요", "나요", "가요", "래요", "세요", "예요", "에요", "이요", "대요"):
		return "~" + string(b[n-2:])
	case l == '요':
		return "~요(해요체)"
	case l == '욤' || l == '욧' || l == '염' || l == '여' || l == '용' || l == '영' || l == '유':
		return "~" + string(l) + "(요 변형)"
	case has("는데", "은데", "던데", "운데", "인데", "한데"):
		return "~는데(말끝 흐림)"
	case has("거든", "잖아", "더라", "구나", "구만", "군", "는가", "을까", "일까", "할까", "인가", "는지", "인지", "는듯", "인듯", "한듯", "을듯", "셈", "텐데", "다고", "냐고", "라고", "다니", "라니", "려나"):
		k := 2
		if l == '군' || l == '셈' {
			k = 1
		}
		if n < k {
			k = n
		}
		return "~" + string(b[n-k:])
	case l == '듯':
		return "~듯"
	case l == '다':
		return "~다(평서체)"
	case l == '당' || l == '닷' || l == '돠':
		return "~" + string(l) + "(다 변형)"
	case l == '네' || l == '냐' || l == '노' || l == '지' || l == '까' || l == '나' || l == '니' || l == '라' || l == '자' || l == '고' || l == '삼' || l == '긔' || l == '누' || l == '임' || l == '함' || l == '음' || l == '됨' || l == '게' || l == '걸' || l == '껄' || l == '서' || l == '만' || l == '면' || l == '어' || l == '아' || l == '해' || l == '야' || l == '대' || l == '데':
		return "~" + string(l)
	case jong(l) == 'ㅁ':
		return "~ㅁ(명사형)"
	case isJamo(l):
		return "자음·모음으로 끝"
	case l < 128:
		return "영문으로 끝"
	}
	return "명사 등 기타"
}

func extractHabits(rs []rune) []habitObs {
	h := &habitSet{}
	s := string(rs)
	n := len(rs)

	// 연속 부호·웃음
	for i := 0; i < n; {
		r := rs[i]
		j := i + 1
		for j < n && rs[j] == r {
			j++
		}
		run := j - i
		spaceBefore := i > 0 && rs[i-1] == ' '
		tag := func(name string) {
			if i > 0 && rs[i-1] != '\n' {
				if spaceBefore {
					h.add(AreaSpace, name, "앞을 띄움")
				} else {
					h.add(AreaSpace, name, "붙여 씀")
				}
			}
		}
		switch r {
		case '.':
			if run == 1 {
				if i > 0 && j < n && unicode.IsDigit(rs[i-1]) && unicode.IsDigit(rs[j]) {
					break
				}
				h.add(AreaPunct, "마침표 개수", ".")
				if j < n && isWordRune(rs[j]) {
					h.add(AreaSpace, "마침표 뒤", "안 띄움")
				} else if j < n && rs[j] == ' ' {
					h.add(AreaSpace, "마침표 뒤", "띄움")
				}
			} else {
				h.add(AreaPunct, "마침표 개수", runBin(run, "."))
				h.add(AreaPunct, "말줄임표 모양", runBin(run, "."))
				tag("말줄임표 앞")
				if j < n && isWordRune(rs[j]) {
					h.add(AreaSpace, "말줄임표 뒤", "안 띄움")
				} else if j < n && rs[j] == ' ' {
					h.add(AreaSpace, "말줄임표 뒤", "띄움")
				}
			}
		case '…':
			h.add(AreaPunct, "말줄임표 모양", "…(특수문자)")
		case ',':
			h.add(AreaPunct, "쉼표 개수", runBin(run, ","))
			if j < n && isWordRune(rs[j]) {
				h.add(AreaSpace, "쉼표 뒤", "안 띄움")
			} else if j < n && rs[j] == ' ' {
				h.add(AreaSpace, "쉼표 뒤", "띄움")
			}
		case '~':
			h.add(AreaPunct, "물결표 개수", runBin(run, "~"))
		case '!':
			h.add(AreaPunct, "느낌표 개수", runBin(run, "!"))
			tag("느낌표 앞")
		case '?':
			h.add(AreaPunct, "물음표 개수", runBin(run, "?"))
			tag("물음표 앞")
		case ';':
			h.add(AreaPunct, "땀(;) 개수", runBin(run, ";"))
		case 'ㅋ':
			h.add(AreaPunct, "ㅋ 개수", runBin(run, "ㅋ"))
			h.add(AreaPunct, "웃음 글자", "ㅋ")
			tag("ㅋㅋ 앞")
		case 'ㅎ':
			h.add(AreaPunct, "ㅎ 개수", runBin(run, "ㅎ"))
			h.add(AreaPunct, "웃음 글자", "ㅎ")
			tag("ㅎㅎ 앞")
		case 'ㅠ', 'ㅜ':
			h.add(AreaPunct, "우는 표시", runBin(run, string(r)))
			tag("ㅠㅠ 앞")
		case 'ㅡ':
			h.add(AreaPunct, "ㅡㅡ 표시", runBin(run, "ㅡ"))
		case '^':
			h.add(AreaPunct, "^^ 표시", runBin(run, "^"))
		case ' ':
			if run > 1 {
				h.add(AreaSpace, "빈칸 여러 개", "두 칸 이상")
			}
		case '"', '\'', '“', '‘', '「', '<', '《', '`', '[', '(', '*', '/', ':', '-', '+', '&', '%', '=', '#', '♥', '♡', '★', '☆', '·', '→':
			h.add(AreaPunct, "특수기호", string(r))
		}
		if r >= 0x1F300 && r <= 0x1FAFF {
			h.add(AreaPunct, "특수기호", "이모지")
		}
		i = j
	}

	// 줄바꿈
	sents := splitSentences(rs)
	if strings.ContainsRune(s, '\n') {
		for i := 0; i < n; {
			if rs[i] != '\n' {
				i++
				continue
			}
			j := i
			for j < n && rs[j] == '\n' {
				j++
			}
			k := j - i
			v := "엔터 " + strconv.Itoa(k) + "번"
			if k >= 4 {
				v = "엔터 4번 이상"
			}
			h.add(AreaSpace, "줄바꿈 엔터 횟수", v)
			i = j
		}
	}
	for i, st := range sents {
		if !st.last {
			v := "이어서 씀"
			if st.nl == 1 {
				v = "엔터 1번"
			} else if st.nl == 2 {
				v = "엔터 2번"
			} else if st.nl > 2 {
				v = "엔터 3번 이상"
			}
			h.add(AreaSpace, "문장과 문장 사이", v)
		}
		// 문장 끝
		t := strings.TrimSpace(st.tail)
		kind := "부호 없음"
		if t != "" {
			switch {
			case strings.Contains(t, "?") && strings.Contains(t, "!"):
				kind = "?! 섞어 씀"
			case strings.HasPrefix(t, "...") || strings.HasPrefix(t, "…"):
				kind = "말줄임표"
			case strings.HasPrefix(t, ".."):
				kind = "점 두 개(..)"
			case strings.HasPrefix(t, "."):
				kind = "마침표"
			default:
				r := []rune(t)[0]
				kind = map[rune]string{'!': "느낌표", '?': "물음표", '~': "물결표", 'ㅋ': "ㅋㅋ", 'ㅎ': "ㅎㅎ", 'ㅠ': "ㅠㅠ", 'ㅜ': "ㅜㅜ", '^': "^^", ';': ";;"}[r]
				if kind == "" {
					kind = "기타 기호"
				}
			}
		}
		h.add(AreaPunct, "문장 끝 부호", kind)
		if i == len(sents)-1 {
			h.add(AreaPunct, "글의 맨 끝", kind)
		}
		if e := ending(st.body); e != "" {
			h.add(AreaTone, "문장 끝 말투", e)
		}
		l := len(st.body)
		v := "30자 이하"
		switch {
		case l <= 8:
			v = "8자 이하"
		case l <= 16:
			v = "16자 이하"
		case l <= 30:
		case l <= 50:
			v = "50자 이하"
		case l <= 80:
			v = "80자 이하"
		default:
			v = "80자 초과"
		}
		h.add(AreaTone, "문장 길이", v)
	}
	if len(sents) > 0 {
		has := func(x string) string {
			if strings.Contains(s, x) {
				return "씀"
			}
			return "안 씀"
		}
		h.add(AreaPunct, "글에 마침표(.)를", has("."))
		h.add(AreaPunct, "글에 쉼표(,)를", has(","))
		if strings.ContainsAny(s, "ㅋㅎ") {
			h.add(AreaPunct, "글에 ㅋ·ㅎ을", "씀")
		} else {
			h.add(AreaPunct, "글에 ㅋ·ㅎ을", "안 씀")
		}
		h.add(AreaPunct, "글에 말줄임(..)을", has(".."))
	}

	// 어절 길이를 세면 띄어쓰기가 드문 글은 관측 수도 줄어든다.
	// 한글 사이에서 실제로 띄어 쓴 비율은 글마다 한 번씩 비교한다.
	pairs, gaps := 0, 0
	for i, r := range rs {
		if !isHangul(r) || i == 0 {
			continue
		}
		j := i - 1
		for j >= 0 && rs[j] == ' ' {
			j--
		}
		if j >= 0 && isHangul(rs[j]) {
			pairs++
			if j < i-1 {
				gaps++
			}
		}
	}
	if pairs >= 5 {
		v := "띄어쓰기 없음"
		switch {
		case 10*gaps >= 3*pairs:
			v = "30% 이상"
		case 5*gaps >= pairs:
			v = "20~30% 미만"
		case 10*gaps >= pairs:
			v = "10~20% 미만"
		case gaps > 0:
			v = "10% 미만"
		}
		h.add(AreaSpace, "한글 사이를 띄운 비율", v)
	}

	// 어절 길이: 붙여 쓰는 정도
	for _, w := range strings.Fields(s) {
		k := 0
		for _, r := range w {
			if isHangul(r) {
				k++
			}
		}
		if k == 0 {
			continue
		}
		v := strconv.Itoa(k) + "자"
		if k >= 7 {
			v = "7~9자"
			if k >= 10 {
				v = "10자 이상 붙여 씀"
			}
		}
		h.add(AreaSpace, "한 덩어리 길이", v)
	}

	// 문장 중간의 연결 어미
	ws := strings.Fields(s)
	for i, w := range ws {
		if i == len(ws)-1 {
			break
		}
		for _, e := range connectives {
			if strings.HasSuffix(w, e) {
				h.add(AreaTone, "문장을 잇는 말끝", "~"+e)
				break
			}
		}
	}
	for i := range choices {
		choices[i].scan(s, h)
	}
	return h.obs
}

var connectives = []string{"는데", "은데", "던데", "인데", "지만", "으나", "이나", "니까", "어서", "아서", "해서", "면서", "으며", "하며", "라서", "려고", "다가", "다면", "라면", "으면", "하면", "든지", "던지", "거나", "는지", "도록", "듯이", "구", "고", "며"}
