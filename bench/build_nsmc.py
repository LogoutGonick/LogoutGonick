"""정확도 시험 자료를 만든다.

  git clone --depth 1 https://github.com/e9t/nsmc <nsmc폴더>
  python3 bench/build_nsmc.py <nsmc폴더> nsmc.json

작성자 ID 가 앞 네 글자만 공개되어 있어, 흔한 앞글자일수록 여러 사람이 섞인다.
앞글자의 희소도에 비해 글이 많은 작성자부터 골라 섞임을 줄인다.
"""
import collections, glob, json, math, os, sys

src, dst = sys.argv[1:3]
start = int(sys.argv[3]) if len(sys.argv) > 3 else 0  # 순위 시작점
A = collections.defaultdict(dict)
for f in sorted(glob.glob(os.path.join(src, "raw", "*.json"))):
    for r in json.load(open(f, encoding="utf-8")):
        t = r["review"].strip()
        if len(t) >= 5:
            A[r["author"]][r["review_id"]] = (r["date"], t)
big, uni = collections.Counter(), collections.Counter()
for a, v in A.items():
    p = "^" + a[:4]
    for x, y in zip(p, p[1:]):
        big[x, y] += len(v)
        uni[x] += len(v)
N = sum(map(len, A.values()))


def score(a, n):
    p = "^" + a[:4]
    return math.log(n) - math.log(N) - sum(math.log(big[x, y] / uni[x]) for x, y in zip(p, p[1:]))


s = sorted(((score(a, len({t for _, t in v.values()})), a) for a, v in A.items() if len(v) >= 60 and len(a) == 8), reverse=True)
out = {}
for i, (_, a) in enumerate(s[start:start + 240]):
    out[f"A{i:03d}"] = list(dict.fromkeys(t for _, t in sorted(A[a].values())))
json.dump(out, open(dst, "w", encoding="utf-8"), ensure_ascii=False)
print(len(out), "명", sum(map(len, out.values())), "건")
