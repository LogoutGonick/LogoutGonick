#!/usr/bin/env bash
# 리눅스·맥·윈도(Git Bash) 어디서든 배포용 묶음을 만든다: dist/글지문.zip
set -euo pipefail
cd "$(dirname "$0")"
go run github.com/tc-hib/go-winres@v0.3.3 make --in winres/winres.json --arch amd64
out=dist/글지문
rm -rf "$out" dist/글지문.zip
mkdir -p "$out/자료" "$out/예시자료"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H windowsgui" -o "$out/글지문.exe" .
cp -r example/. "$out/예시자료/"
cp LICENSE THIRD-PARTY-NOTICES.txt docs/AI_자료수집_설명서.md docs/사용법.txt "$out/"
(cd dist && python3 -c "import shutil; shutil.make_archive('글지문','zip','.','글지문')")
ls -la "$out" dist/글지문.zip
