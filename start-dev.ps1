param(
  [switch]$Stop,
  [switch]$Build,
  [string]$BackendHost = "127.0.0.1",
  [int]$BackendPort = 3000,
  [string]$FrontendHost = "127.0.0.1"
)

$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $MyInvocation.MyCommand.Path
$PidFile = Join-Path $Root ".dev-pids.json"

function Resolve-Tool {
  param(
    [Parameter(Mandatory = $true)][string]$Name,
    [string[]]$Fallbacks = @()
  )

  $cmd = Get-Command $Name -ErrorAction SilentlyContinue
  if ($cmd) {
    return $cmd.Source
  }

  foreach ($fallback in $Fallbacks) {
    if (Test-Path -LiteralPath $fallback) {
      return $fallback
    }
  }

  throw "Cannot find '$Name'. Install it or add it to PATH."
}

function Escape-SingleQuoted {
  param([string]$Value)
  return $Value.Replace("'", "''")
}

function Import-DotEnv {
  param([string]$Path)

  if (-not (Test-Path -LiteralPath $Path)) {
    return
  }

  Get-Content -LiteralPath $Path | ForEach-Object {
    $line = $_.Trim()
    if ($line -eq "" -or $line.StartsWith("#") -or -not $line.Contains("=")) {
      return
    }

    $parts = $line.Split("=", 2)
    $key = $parts[0].Trim()
    $value = $parts[1].Trim()
    if ($value.Length -ge 2) {
      $first = $value.Substring(0, 1)
      $last = $value.Substring($value.Length - 1, 1)
      if (($first -eq '"' -and $last -eq '"') -or ($first -eq "'" -and $last -eq "'")) {
        $value = $value.Substring(1, $value.Length - 2)
      }
    }

    if ($key) {
      Set-Item -Path "Env:$key" -Value $value
    }
  }
}

function Stop-ProcessTree {
  param([int]$ProcessId)

  $children = Get-CimInstance Win32_Process -Filter "ParentProcessId = $ProcessId" -ErrorAction SilentlyContinue
  foreach ($child in $children) {
    Stop-ProcessTree -ProcessId ([int]$child.ProcessId)
  }

  Stop-Process -Id $ProcessId -Force -ErrorAction SilentlyContinue
}

function Stop-RecordedProcesses {
  if (-not (Test-Path -LiteralPath $PidFile)) {
    Write-Host "No recorded dev processes found."
    return
  }

  $record = Get-Content -LiteralPath $PidFile -Raw | ConvertFrom-Json
  foreach ($id in @($record.BackendPid, $record.FrontendPid)) {
    if ($id) {
      Stop-ProcessTree -ProcessId ([int]$id)
      Write-Host "Stopped process tree $id"
    }
  }

  Remove-Item -LiteralPath $PidFile -Force -ErrorAction SilentlyContinue
}

if ($Stop) {
  Stop-RecordedProcesses
  exit 0
}

Set-Location -LiteralPath $Root
Import-DotEnv -Path (Join-Path $Root ".env")

$goExe = Resolve-Tool -Name "go" -Fallbacks @(
  (Join-Path $env:USERPROFILE ".local\go\bin\go.exe"),
  "C:\Program Files\Go\bin\go.exe"
)
$bunExe = Resolve-Tool -Name "bun"
$psExe = (Get-Command pwsh -ErrorAction SilentlyContinue).Source
if (-not $psExe) {
  $psExe = (Get-Command powershell -ErrorAction Stop).Source
}

if (-not $env:GOPROXY) {
  $env:GOPROXY = "https://goproxy.cn,direct"
}
if (-not $env:GOSUMDB) {
  $env:GOSUMDB = "sum.golang.google.cn"
}

if (-not (Test-Path -LiteralPath (Join-Path $Root "web\node_modules"))) {
  Write-Host "Installing frontend dependencies..."
  & $bunExe install --cwd web
}

if ($Build -or -not (Test-Path -LiteralPath (Join-Path $Root "web\dist\index.html"))) {
  Write-Host "Building frontend..."
  Push-Location (Join-Path $Root "web")
  try {
    & $bunExe run build
  } finally {
    Pop-Location
  }
}

if ($Build) {
  Write-Host "Running Go tests..."
  & $goExe test ./...

  Write-Host "Building backend binary..."
  & $goExe build -o scenemint.exe ./cmd
}

$escapedRoot = Escape-SingleQuoted $Root
$escapedGo = Escape-SingleQuoted $goExe
$escapedBun = Escape-SingleQuoted $bunExe

$backendCommand = @"
Set-Location -LiteralPath '$escapedRoot'
`$env:HOST = '$BackendHost'
`$env:PORT = '$BackendPort'
if (-not `$env:GOPROXY) { `$env:GOPROXY = 'https://goproxy.cn,direct' }
if (-not `$env:GOSUMDB) { `$env:GOSUMDB = 'sum.golang.google.cn' }
Write-Host 'SceneMint backend: http://$BackendHost`:$BackendPort'
& '$escapedGo' run ./cmd
"@

$frontendCommand = @"
Set-Location -LiteralPath '$escapedRoot\web'
Write-Host 'SceneMint frontend: http://$FrontendHost`:4321'
& '$escapedBun' run dev --host '$FrontendHost'
"@

Write-Host "Starting backend and frontend in separate PowerShell windows..."
$backend = Start-Process -FilePath $psExe -ArgumentList @("-NoExit", "-ExecutionPolicy", "Bypass", "-Command", $backendCommand) -WorkingDirectory $Root -PassThru
$frontend = Start-Process -FilePath $psExe -ArgumentList @("-NoExit", "-ExecutionPolicy", "Bypass", "-Command", $frontendCommand) -WorkingDirectory (Join-Path $Root "web") -PassThru

@{
  BackendPid = $backend.Id
  FrontendPid = $frontend.Id
  BackendUrl = "http://$BackendHost`:$BackendPort"
  FrontendUrl = "http://$FrontendHost`:4321"
  StartedAt = (Get-Date).ToString("s")
} | ConvertTo-Json | Set-Content -LiteralPath $PidFile -Encoding UTF8

Write-Host "Backend:  http://$BackendHost`:$BackendPort"
Write-Host "Frontend: http://$FrontendHost`:4321"
Write-Host "PIDs saved to $PidFile"
Write-Host "Stop them later with: powershell -ExecutionPolicy Bypass -File .\start-dev.ps1 -Stop"
