param([ValidateRange(60,43200)][int]$Seconds = 21600, [switch]$AttachExisting)
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$output = Join-Path $root 'build\quality-phase2'
$adb = Join-Path $env:LOCALAPPDATA 'Android\Sdk\platform-tools\adb.exe'
$package = 'ru.cryon.app.yandextest'
$remote = "/sdcard/Android/data/$package/files/quality-phase2-memory-$Seconds.jsonl"
$memory = Join-Path $output "android-$Seconds-memory.jsonl"
$metrics = Join-Path $output "android-$Seconds-processes.jsonl"
$result = Join-Path $output "android-$Seconds-result.json"
foreach ($path in $(if ($AttachExisting) { @($result) } else { @($memory,$metrics,$result) })) {
    if (Test-Path -LiteralPath $path) { throw "Preserve the previous run before restarting: $path" }
}
$begin = [DateTime]::UtcNow
$arguments = @('shell','am','instrument','-r','-w','-e','class','ru.cryon.app.BackgroundPlaybackTest#extendedMixedPlaybackSoak','-e','cryonExtendedSoakSeconds',[string]$Seconds,'-e','cryonMusicFile','/data/local/tmp/cryon-phase2-music.mp3','-e','timeout_msec','46800000',"$package.test/androidx.test.runner.AndroidJUnitRunner")
if ($AttachExisting) {
    $start = Get-Content -LiteralPath (Join-Path $output "android-$Seconds-start.json") -Raw | ConvertFrom-Json
    $begin = ([DateTime]$start.startUtc).ToUniversalTime()
    $process = Get-Process -Id $start.pid
} else {
    $process = Start-Process -FilePath $adb -ArgumentList $arguments -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $output "android-$Seconds.out.log") -RedirectStandardError (Join-Path $output "android-$Seconds.err.log")
    @{startUtc=$begin.ToString('o');pid=$process.Id;seconds=$Seconds;head=(& git -C $root rev-parse HEAD);device=(& $adb devices)} | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $output "android-$Seconds-start.json") -Encoding utf8
}
while (-not $process.HasExited) {
    $live = ([string](& $adb shell pidof $package)).Trim()
    $info = if ($live) { (& $adb shell dumpsys meminfo $live) -join "`n" } else { 'process absent' }
    $cpu = (& $adb shell dumpsys cpuinfo) | Select-String -SimpleMatch $package
    @{elapsedSeconds=([DateTime]::UtcNow-$begin).TotalSeconds;pid=$live;meminfo=$info;cpu=($cpu -join "`n")} | ConvertTo-Json -Compress | Add-Content -LiteralPath $metrics -Encoding utf8
    & $adb pull $remote $memory *> $null
    Start-Sleep -Seconds 30
    $process.Refresh()
}
$process.WaitForExit()
& $adb pull $remote $memory *> $null
$raw = Get-Content -LiteralPath (Join-Path $output "android-$Seconds.out.log") -Raw
@{startUtc=$begin.ToString('o');endUtc=[DateTime]::UtcNow.ToString('o');seconds=$Seconds;adbExitCode=$process.ExitCode;instrumentationPassed=($raw -match 'OK \(1 test\)' -and $raw -notmatch 'FAILURES!!!|INSTRUMENTATION_FAILED');head=(& git -C $root rev-parse HEAD)} | ConvertTo-Json | Set-Content -LiteralPath $result -Encoding utf8
