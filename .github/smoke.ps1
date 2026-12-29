# 진짜 윈도에서 배포본을 실행해 창, 화면 연결, 판별, 저장, 점검, 종료를 확인한다.
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force shots | Out-Null
$w = Join-Path $env:RUNNER_TEMP '시험 폴더'
Expand-Archive 'dist/로갓고닉.zip' $w -Force
$d = Join-Path $w '로갓고닉'
$exe = Join-Path $d '로갓고닉.exe'
$H = @{ 'X-Key' = 't' }
$U = 'http://127.0.0.1:8799'
function Api($p, $b) {
  if ($null -ne $b) { Invoke-RestMethod "$U$p" -Method Post -Headers $H -ContentType 'application/json; charset=utf-8' -Body ([Text.Encoding]::UTF8.GetBytes(($b | ConvertTo-Json))) }
  else { Invoke-RestMethod "$U$p" -Headers $H }
}
function Until($what, $f) {
  foreach ($i in 1..60) { try { if (& $f) { "확인: $what (${i})"; return } } catch {}; Start-Sleep 1 }
  Shot 'fail'; throw "실패: $what"
}
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
function Shot($n) {
  $b = [System.Windows.Forms.SystemInformation]::VirtualScreen
  $m = New-Object System.Drawing.Bitmap $b.Width, $b.Height
  [System.Drawing.Graphics]::FromImage($m).CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
  $m.Save((Join-Path (Get-Location) "shots/$n.png"))
}

# 빈 자료 폴더는 점검에서 걸려야 한다
$p = Start-Process $exe '-check' -Wait -PassThru
if ($p.ExitCode -ne 1) { throw "빈 폴더 점검 종료값 $($p.ExitCode)" }

$p = Start-Process $exe '-port 8799 -key t' -PassThru
Until '창에 화면이 뜸' { (Api '/api/status').screens -ge 1 }
Until '윈도 창이 있음' { $p.Refresh(); $p.MainWindowTitle -eq '로갓고닉' }
$kids = Get-CimInstance Win32_Process -Filter "Name='msedgewebview2.exe'"
"내장 화면(WebView2) 프로세스 $(@($kids).Count)개"
Start-Sleep 2; Shot '1-empty'

# 다른 AI가 자료를 넣는 상황
Copy-Item (Join-Path $d '예시자료/*') (Join-Path $d '자료') -Recurse
Until '새 자료를 스스로 읽음' { $s = Api '/api/status'; $s.people -eq 5 -and -not $s.building -and $s.self }
$r = Api '/api/analyze' @{ text = "열쇠를 누가 가져갔는지는 알고 있음..`n말은 안 할게" }
"판별: $($r.cands[0].name) $([math]::Round($r.cands[0].p * 100))%"
if ($r.cands[0].name -ne '강도윤') { throw '판별 결과가 다름' }
Api '/api/add' @{ name = '강도윤'; text = "저장 시험..`n`n두 줄" } | Out-Null
if (-not (Test-Path (Join-Path $d '자료/강도윤/직접저장.txt'))) { throw '저장 안 됨' }
if ((Api '/api/status').texts -ne 61) { throw '저장한 글이 반영되지 않음' }

# 화면에 직접 입력
[System.Windows.Forms.SendKeys]::SendWait('{TAB}')
Start-Sleep 1; Shot '2-data'
$c = Start-Process $exe '-check' -Wait -PassThru
Get-Content (Join-Path $d '점검결과.txt') -Encoding utf8 | Select-Object -First 10
if ($c.ExitCode -ne 0) { throw '점검이 통과해야 함' }

$p.CloseMainWindow() | Out-Null
if (-not $p.WaitForExit(10000)) { throw '창을 닫아도 끝나지 않음' }
"종료값 $($p.ExitCode)"
