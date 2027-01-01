#requires -Version 5.1
<#
.SYNOPSIS
  Typora 新版本安装包兼容性核查（typoratool）。

.DESCRIPTION
  在临时目录用 innoextract 解包 Typora 的 Inno Setup 安装包，再调用
  typoraGO/tools/releasecheck 做静态兼容性检查与隔离副本的激活/回滚演练，
  最后输出 Markdown 报告。

  安全边界：
  - 不运行安装器，不改真实安装目录（C:\Program Files\Typora）
  - 不启动 Typora，不写注册表，不清理 %APPDATA%\Typora（工具内强制 patcher.TestMode）
  - 全部临时文件位于 %TEMP%\typoratool-releasecheck\，默认结束即清理

.PARAMETER Installer
  Typora 安装包路径（例如 D:\Downloads\typora-setup-x64-1.14.18.exe）。

.PARAMETER Proxy
  可选：下载 innoextract 时使用的 HTTP 代理（例如 http://127.0.0.1:9909）。

.PARAMETER ReportPath
  可选：把最终 Markdown 报告另存到指定路径。

.PARAMETER InnoExtract
  可选：指定已有的 innoextract.exe 路径（不传则自动下载便携版到临时目录）。

.PARAMETER Keep
  保留临时工作目录（解包结果与 fixture），方便人工复查。

.EXAMPLE
  pwsh -File tools/check-release.ps1 -Installer D:\Downloads\typora-setup-x64-1.14.18.exe
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$Installer,
    [string]$Proxy = '',
    [string]$ReportPath = '',
    [string]$InnoExtract = '',
    [switch]$Keep
)

$ErrorActionPreference = 'Stop'

$repoRoot = Split-Path -Parent $PSScriptRoot
$typoraGO = Join-Path $repoRoot 'typoraGO'
$baseline = Join-Path $repoRoot 'docs\REVERSE-1.14.10\jsc-strings.txt'
$innoUrl = 'https://github.com/dscharrer/innoextract/releases/download/1.9/innoextract-1.9-windows.zip'

if (-not (Test-Path -LiteralPath $Installer)) { throw "安装包不存在: $Installer" }
$inst = Get-Item -LiteralPath $Installer
$sha = (Get-FileHash -LiteralPath $inst.FullName -Algorithm SHA256).Hash

$ver = $inst.VersionInfo.ProductVersion
if ([string]::IsNullOrWhiteSpace($ver)) { $ver = $inst.VersionInfo.FileVersion }
if ([string]::IsNullOrWhiteSpace($ver)) { $ver = 'unknown' }
$ver = ($ver.Trim() -replace '[^0-9A-Za-z._-]', '_')

$sigText = 'N/A'
try {
    $sig = Get-AuthenticodeSignature -LiteralPath $inst.FullName
    $subj = ''
    if ($sig.SignerCertificate) { $subj = $sig.SignerCertificate.Subject }
    $sigText = "$($sig.Status) ($subj)"
} catch {
    $sigText = "N/A ($($_.Exception.Message))"
}

Write-Host "安装包    : $($inst.FullName)"
Write-Host "大小      : $($inst.Length) 字节"
Write-Host "SHA256    : $sha"
Write-Host "版本      : ProductVersion=$($inst.VersionInfo.ProductVersion) FileVersion=$($inst.VersionInfo.FileVersion)"
Write-Host "签名      : $sigText"

$workRoot = Join-Path $env:TEMP 'typoratool-releasecheck'
$toolDir = Join-Path $workRoot 'bin'
$workDir = Join-Path $workRoot "typora-$ver"
if (Test-Path -LiteralPath $workDir) { Remove-Item -LiteralPath $workDir -Recurse -Force }
New-Item -ItemType Directory -Force -Path $workDir | Out-Null

# ---------- 1. innoextract ----------
$innoExe = $InnoExtract
if ([string]::IsNullOrWhiteSpace($innoExe)) {
    $innoExe = Join-Path $toolDir 'innoextract.exe'
    if (-not (Test-Path -LiteralPath $innoExe)) {
        Write-Host "准备 innoextract -> $innoExe"
        New-Item -ItemType Directory -Force -Path $toolDir | Out-Null
        $zip = Join-Path $toolDir 'innoextract-1.9-windows.zip'
        $curlArgs = @('-sS', '-L', '-m', '120', '-o', $zip)
        if ($Proxy) { $curlArgs += @('-x', $Proxy) }
        $curlArgs += $innoUrl
        & curl.exe @curlArgs
        if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $zip)) {
            throw "下载 innoextract 失败（curl exit=$LASTEXITCODE）。可手动下载放到 $toolDir，或用 -InnoExtract 指定路径。"
        }
        Expand-Archive -LiteralPath $zip -DestinationPath $toolDir -Force
        if (-not (Test-Path -LiteralPath $innoExe)) { throw "解压后未找到 $innoExe" }
    }
}
if (-not (Test-Path -LiteralPath $innoExe)) { throw "innoextract 不存在: $innoExe" }
$innoVer = (& $innoExe --version 2>&1 | Select-Object -First 1)
Write-Host "解包工具  : $innoVer"

# ---------- 2. 解包到临时目录 ----------
$extractDir = Join-Path $workDir 'extract'
$extractLog = Join-Path $workDir 'innoextract.log'
Write-Host "解包中    : $extractDir"
& $innoExe -e -d $extractDir $inst.FullName *> $extractLog
if ($LASTEXITCODE -ne 0) {
    $tail = (Get-Content -LiteralPath $extractLog -Tail 8 -ErrorAction SilentlyContinue) -join "`n"
    throw "innoextract 解包失败（exit=$LASTEXITCODE）。日志: $extractLog`n$tail"
}
$appDir = Join-Path $extractDir 'app'
if (-not (Test-Path -LiteralPath (Join-Path $appDir 'Typora.exe'))) {
    throw "解包后未找到 app\Typora.exe（安装包结构可能不是预期布局）。解包目录: $extractDir"
}
if (-not (Test-Path -LiteralPath (Join-Path $appDir 'resources\app.asar'))) {
    throw "解包后未找到 app\resources\app.asar。解包目录: $extractDir"
}

# ---------- 3. 运行 Go 核查工具 ----------
if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw '未找到 go 命令，请先安装 Go 工具链。' }
$reportFile = Join-Path $workDir 'report.md'
$fixtureWork = Join-Path $workDir 'fixture-work'

# 把 typoraGO 源码复制到临时目录再 go run：
# 1) 不在仓库目录产生任何构建产物；2) 规避部分机器上 go 命令在仓库路径内偶发卡住的问题。
$modCopy = Join-Path $workDir 'typoratool-src'
Copy-Item -LiteralPath $typoraGO -Destination $modCopy -Recurse

Write-Host "运行核查  : go run ./tools/releasecheck ..."
Push-Location -LiteralPath $modCopy
try {
    $goArgs = @(
        'run', './tools/releasecheck',
        '-root', $appDir,
        '-baseline', $baseline,
        '-report', $reportFile,
        '-work', $fixtureWork,
        '-installer', $inst.FullName,
        '-installer-sha', $sha,
        '-installer-sig', $sigText
    )
    & go @goArgs
    $rc = $LASTEXITCODE
} finally {
    Pop-Location
}

# ---------- 4. 报告与清理 ----------
$savedReport = ''
if ($ReportPath) {
    $fullReport = $ReportPath
    if (-not [IO.Path]::IsPathRooted($fullReport)) { $fullReport = Join-Path (Get-Location).Path $fullReport }
    $fullReport = [IO.Path]::GetFullPath($fullReport)
    $parent = Split-Path -Parent $fullReport
    if ($parent -and -not (Test-Path -LiteralPath $parent)) { New-Item -ItemType Directory -Force -Path $parent | Out-Null }
    if (Test-Path -LiteralPath $reportFile) {
        try {
            Copy-Item -LiteralPath $reportFile -Destination $fullReport -Force -ErrorAction Stop
            $savedReport = $fullReport
        } catch {
            Write-Warning "检查报告另存失败（不影响检查退出码）: $($_.Exception.Message)"
        }
    } else {
        Write-Warning "未生成检查报告，跳过另存: $fullReport"
    }
}

if (Test-Path -LiteralPath $reportFile) {
    Write-Host ''
    Write-Host '================ 报告 ================'
    Get-Content -LiteralPath $reportFile -Encoding UTF8
    Write-Host '======================================'
}

if ($Keep) {
    Write-Host "临时工作目录已保留: $workDir"
} else {
    if (Test-Path -LiteralPath $workDir) { Remove-Item -LiteralPath $workDir -Recurse -Force }
    Write-Host "临时工作目录已清理（innoextract 缓存保留在 $toolDir）"
}
if ($savedReport) { Write-Host "报告已另存: $savedReport" }
exit $rc
