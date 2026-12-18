# Smoke test for scripts\start.cmd on a Windows runner. It starts the script the way HomeBase does
# (cmd /c scripts\start.cmd --port N --no-browser, no terminal on stdin), waits for the launch URL,
# checks that a second start finds the running instance, then stops the process tree.
#
# When the runner has no usable keychain the app exits with "no keychain is available and stdin is
# not a terminal". That still proves the build, the embedded UI and the data dir checks, so it passes.
$ErrorActionPreference = 'Stop'
$tmp = if ($env:RUNNER_TEMP) { $env:RUNNER_TEMP } else { $env:TEMP }
# The data dir is under the user profile, not RUNNER_TEMP: the temp dir inherits an ACL that grants
# Users or Authenticated Users, which prdash refuses (as designed), while the profile is private.
$data = Join-Path $env:USERPROFILE ".prdash-smoke-$PID"
$out = Join-Path $tmp 'smoke.out.txt'
$err = Join-Path $tmp 'smoke.err.txt'
$in = Join-Path $tmp 'smoke.in.txt'
Remove-Item $data, $out, $err -Recurse -Force -ErrorAction SilentlyContinue
New-Item -ItemType File -Path $in -Force | Out-Null
$port = 4317

$p = Start-Process -FilePath 'cmd.exe' `
  -ArgumentList '/c', "scripts\start.cmd --port $port --no-browser --data-dir `"$data`"" `
  -RedirectStandardInput $in -RedirectStandardOutput $out -RedirectStandardError $err `
  -PassThru -NoNewWindow
try {
  $url = $null
  for ($i = 0; $i -lt 600 -and -not $url -and -not $p.HasExited; $i++) {
    Start-Sleep -Seconds 1
    $m = Select-String -Path $err -Pattern 'Open (http://127\.0\.0\.1:\d+/auth/launch#t=\S+)' -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($m) { $url = $m.Matches[0].Groups[1].Value }
  }
  if (-not $url) {
    $p.WaitForExit(5000) | Out-Null
    $o = Get-Content $out -Raw -ErrorAction SilentlyContinue
    $e = Get-Content $err -Raw -ErrorAction SilentlyContinue
    Write-Host "---- stdout`n$o`n---- stderr`n$e"
    if ($p.HasExited -and $o -match '==> go build' -and $e -match 'no keychain is available and stdin is not a terminal') {
      Write-Host 'no keychain on this runner: start.cmd built the app and prdash refused to prompt, as designed'
      exit 0
    }
    throw 'prdash did not print its launch URL'
  }
  Write-Host 'launch URL found'

  $root = ($url -split '/auth/launch')[0] + '/'
  $r = Invoke-WebRequest -Uri $root -UseBasicParsing -MaximumRedirection 0 -SkipHttpErrorCheck
  Write-Host "GET / -> $($r.StatusCode)"
  if ($r.StatusCode -ge 500) { throw 'server error on /' }

  $second = & (Join-Path (Get-Location) 'bin\prdash.exe') --no-browser --data-dir $data 2>&1 | Out-String
  Write-Host $second
  if ($LASTEXITCODE -ne 0) { throw 'second start did not find the running instance' }
  if ($second -notmatch 'Open http://127\.0\.0\.1:\d+/auth/launch') { throw 'second start did not print the URL' }

  $v = (& (Join-Path (Get-Location) 'bin\prdash.exe') --version | Out-String).Trim()
  $want = (Get-Content VERSION -Raw).Trim()
  if ($v -ne $want) { throw "--version printed '$v', want '$want'" }
  Write-Host "version $v"
} finally {
  if (-not $p.HasExited) { taskkill /PID $p.Id /T /F | Out-Null }
  Remove-Item $data -Recurse -Force -ErrorAction SilentlyContinue
}
