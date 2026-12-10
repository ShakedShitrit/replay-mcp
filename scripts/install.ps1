<#
.SYNOPSIS
  Builds and installs replay-mcp: the MCP server, the ReplayBridge BakkesMod plugin and the rl-montage skill.

.DESCRIPTION
  1. Builds bin\replay-mcp.exe and bin\bridgectl.exe with Go.
  2. Builds ReplayBridge.dll with CMake + MSVC against your BakkesMod SDK and copies it into BakkesMod's plugins folder.
  3. Adds "plugin load replaybridge" to BakkesMod's plugins.cfg.
  4. Registers the MCP server with Claude Code (claude mcp add).
  5. Copies the skills (rl-montage, rl-effects) into your Claude skills folder.

  Nothing personal is assumed: paths come from %APPDATA%, the repo location and the tools on PATH.
  Run with -DryRun first to see what it would do. Every step has a switch to skip it.

.PARAMETER BakkesModDir   BakkesMod data folder (default: %APPDATA%\bakkesmod\bakkesmod).
.PARAMETER McpScope       Claude Code scope for the MCP server: user (default), local or project.
.PARAMETER SkillsDir      Claude skills folder to install into (default: $env:CLAUDE_CONFIG_DIR or ~\.claude, then skills).
.PARAMETER DryRun         Print the actions without changing anything.
#>
[CmdletBinding()]
param(
  [string]$BakkesModDir = (Join-Path $env:APPDATA 'bakkesmod\bakkesmod'),
  [ValidateSet('user', 'local', 'project')][string]$McpScope = 'user',
  [string]$SkillsDir,
  [switch]$SkipServer,
  [switch]$SkipPlugin,
  [switch]$SkipMcp,
  [switch]$SkipSkill,
  [switch]$DryRun
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot

function Step($msg) { Write-Host "==> $msg" -ForegroundColor Cyan }
function Run($what, [scriptblock]$action) {
  if ($DryRun) { Write-Host "    [dry run] $what"; return }
  & $action
}
function Need($cmd, $hint) {
  if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) { throw "'$cmd' not found on PATH. $hint" }
}

# --- 1. server ---------------------------------------------------------------
$server = Join-Path $root 'bin\replay-mcp.exe'
if (-not $SkipServer) {
  Step 'Building the MCP server (Go)'
  Need go 'Install Go from https://go.dev/dl/.'
  Run 'go build bin\replay-mcp.exe and bin\bridgectl.exe' {
    Push-Location $root
    try {
      go build -o bin\replay-mcp.exe .\cmd\replay-mcp
      if ($LASTEXITCODE) { throw 'go build replay-mcp failed' }
      go build -o bin\bridgectl.exe .\cmd\bridgectl
      if ($LASTEXITCODE) { throw 'go build bridgectl failed' }
    } finally { Pop-Location }
  }
}

# --- 2/3. plugin -------------------------------------------------------------
if (-not $SkipPlugin) {
  Step 'Building the ReplayBridge plugin (CMake + MSVC)'
  $sdk = Join-Path $BakkesModDir 'bakkesmodsdk'
  if (-not (Test-Path (Join-Path $sdk 'include\bakkesmod\plugin\bakkesmodplugin.h'))) {
    throw "BakkesMod SDK not found at $sdk. Install BakkesMod first, or pass -BakkesModDir."
  }
  Need cmake 'Install CMake and Visual Studio Build Tools (C++ workload).'
  $src = Join-Path $root 'plugin\ReplayBridge'
  $build = Join-Path $src 'build'
  Run "cmake configure and build Release (SDK: $sdk)" {
    cmake -S $src -B $build "-DBAKKESMOD_SDK=$sdk"
    if ($LASTEXITCODE) { throw 'cmake configure failed (is the Visual Studio C++ toolchain installed?)' }
    cmake --build $build --config Release
    if ($LASTEXITCODE) { throw 'plugin build failed' }
  }

  Step 'Installing the plugin into BakkesMod'
  $dll = Join-Path $build 'Release\ReplayBridge.dll'
  $plugins = Join-Path $BakkesModDir 'plugins'
  Run "copy ReplayBridge.dll to $plugins" {
    try { Copy-Item $dll $plugins -Force }
    catch { throw "Could not copy the DLL (is it loaded?). In Rocket League's F6 console run 'plugin unload replaybridge', then re-run this script. $_" }
  }

  $cfg = Join-Path $BakkesModDir 'cfg\plugins.cfg'
  $line = 'plugin load replaybridge'
  if ((Test-Path $cfg) -and (Select-String -Path $cfg -SimpleMatch $line -Quiet)) {
    Write-Host '    plugins.cfg already loads replaybridge'
  } else {
    Run "append '$line' to $cfg" { Add-Content -Path $cfg -Value $line }
  }
}

# --- 4. MCP registration -----------------------------------------------------
if (-not $SkipMcp) {
  Step "Registering the MCP server with Claude Code (scope: $McpScope)"
  if (-not (Get-Command claude -ErrorAction SilentlyContinue)) {
    Write-Warning "The 'claude' CLI is not on PATH. Register it yourself:  claude mcp add --scope $McpScope replay-mcp -- `"$server`""
  } else {
    Run "claude mcp add --scope $McpScope replay-mcp -- $server" {
      claude mcp add --scope $McpScope replay-mcp -- $server
      if ($LASTEXITCODE) { Write-Warning 'claude mcp add failed (already registered? try: claude mcp remove replay-mcp)' }
    }
  }
}

# --- 5. skills ---------------------------------------------------------------
if (-not $SkipSkill) {
  Step 'Installing the skills'
  if (-not $SkillsDir) {
    $claudeHome = if ($env:CLAUDE_CONFIG_DIR) { $env:CLAUDE_CONFIG_DIR } else { Join-Path $HOME '.claude' }
    $SkillsDir = Join-Path $claudeHome 'skills'
  }
  foreach ($skill in Get-ChildItem (Join-Path $root 'skills') -Directory) {
    $dest = Join-Path $SkillsDir $skill.Name
    Run "copy skills\$($skill.Name) to $dest" {
      New-Item -ItemType Directory -Force -Path $dest | Out-Null
      Copy-Item (Join-Path $skill.FullName '*') $dest -Recurse -Force
    }
  }
}

Write-Host ''
Write-Host 'Done. Next:' -ForegroundColor Green
Write-Host '  1. Start Rocket League (BakkesMod injected). If it was already running: F6 console, "plugin load replaybridge".'
Write-Host '  2. Start OBS and turn on Tools > WebSocket Server Settings > Enable WebSocket server (default port 4455).'
Write-Host '  3. In Claude Code, restart or run /mcp, then ask it to run bridge_status and obs_status (setup: true).'
Write-Host '  Optional config (replay file folder, workspace, OBS password, your player names): %APPDATA%\replay-mcp\config.json'
