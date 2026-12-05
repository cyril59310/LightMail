# LightMail — commandes de développement pour Windows (sans Docker).
#
# À lancer via dev.cmd à la racine du dépôt :   .\dev <commande> [arguments]
# Toutes les commandes chargent le fichier .env et utilisent le dossier data\.
# Voir docs/DEVELOPMENT.md.

param(
    [Parameter(Position = 0)][string]$Command = 'help',
    [Parameter(Position = 1, ValueFromRemainingArguments = $true)][string[]]$Rest = @()
)

$ErrorActionPreference = 'Stop'
$Root     = Split-Path -Parent $PSScriptRoot
$Backend  = Join-Path $Root 'backend'
$Frontend = Join-Path $Root 'frontend'
$Bin      = Join-Path $Root 'bin'
$DataDir  = Join-Path $Root 'data'
$KeyFile  = Join-Path $Root 'secrets\master_key'
$EnvFile  = Join-Path $Root '.env'
$WebDist  = Join-Path $Backend 'internal\web\dist'
$ViteUrl  = 'http://localhost:5173'

# ---------------------------------------------------------------- helpers

function Write-Step([string]$msg) { Write-Host "==> $msg" -ForegroundColor Cyan }
function Write-Warn([string]$msg) { Write-Host "/!\ $msg" -ForegroundColor Yellow }
function Stop-WithError([string]$msg) { Write-Host "ERREUR : $msg" -ForegroundColor Red; exit 1 }

# Runs a native program and stops on a non-zero exit code.
function Invoke-Native([string]$Dir, [string]$Exe, [string[]]$Arguments) {
    Push-Location $Dir
    try {
        & $Exe @Arguments
        if ($LASTEXITCODE -ne 0) { Stop-WithError "$Exe $($Arguments -join ' ') a échoué (code $LASTEXITCODE)" }
    } finally { Pop-Location }
}

function Assert-Tool([string]$Name, [string]$Hint) {
    if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) { Stop-WithError "$Name introuvable. $Hint" }
}

function Get-Version {
    (Get-Content (Join-Path $Frontend 'package.json') -Raw | ConvertFrom-Json).version
}

# Loads .env into the process environment. Variables already defined in the
# shell keep their value, so `$env:LIGHTMAIL_LOG_LEVEL='debug'; .\dev start`
# overrides the file for one run.
function Import-DotEnv {
    if (-not (Test-Path $EnvFile)) { Stop-WithError ".env introuvable : lancez d'abord .\dev setup" }
    foreach ($line in Get-Content $EnvFile -Encoding UTF8) {
        $t = $line.Trim()
        if ($t -eq '' -or $t.StartsWith('#')) { continue }
        if ($t.StartsWith('export ')) { $t = $t.Substring(7).Trim() }
        $i = $t.IndexOf('=')
        if ($i -lt 1) { continue }
        $name  = $t.Substring(0, $i).Trim()
        $value = $t.Substring($i + 1).Trim()
        if ($value.Length -ge 2 -and (($value[0] -eq '"' -and $value[-1] -eq '"') -or ($value[0] -eq "'" -and $value[-1] -eq "'"))) {
            $value = $value.Substring(1, $value.Length - 2)
        }
        if ($null -eq [Environment]::GetEnvironmentVariable($name, 'Process')) {
            [Environment]::SetEnvironmentVariable($name, $value, 'Process')
        }
    }
}

function Set-EnvDefault([string]$Name, [string]$Value) {
    if (-not [Environment]::GetEnvironmentVariable($Name, 'Process')) {
        [Environment]::SetEnvironmentVariable($Name, $Value, 'Process')
    }
}

# Environment of a local run: .env + data\ + secrets\master_key.
# -Vite: the interface is served by Vite on :5173, which becomes the public URL
# (the CSRF check compares the Origin header with LIGHTMAIL_PUBLIC_URL).
function Initialize-Env([switch]$Vite, [switch]$Quiet) {
    Import-DotEnv
    Set-EnvDefault 'LIGHTMAIL_DATA_DIR' $DataDir
    Set-EnvDefault 'LIGHTMAIL_LISTEN' '127.0.0.1:8080'
    if (-not $env:LIGHTMAIL_MASTER_KEY -and -not $env:LIGHTMAIL_MASTER_KEY_FILE) {
        if (-not (Test-Path $KeyFile)) { Stop-WithError "secrets\master_key introuvable : lancez d'abord .\dev setup" }
        $env:LIGHTMAIL_MASTER_KEY_FILE = $KeyFile
    }
    if ($Vite) {
        $url = $env:LIGHTMAIL_DEV_PUBLIC_URL
        if (-not $url) { $url = $ViteUrl }
        $env:LIGHTMAIL_PUBLIC_URL = $url
    }
    New-Item -ItemType Directory -Force $env:LIGHTMAIL_DATA_DIR | Out-Null
    if ($Quiet) { return }
    Write-Host "    .env       : $EnvFile"
    Write-Host "    données     : $env:LIGHTMAIL_DATA_DIR"
    Write-Host "    URL publique: $env:LIGHTMAIL_PUBLIC_URL"
}

function Build-Backend {
    Write-Step 'Compilation du backend (bin\lightmail.exe)'
    $env:CGO_ENABLED = '0'
    $ldflags = "-X lightmail/internal/api.Version=$(Get-Version)-dev"
    Invoke-Native $Backend 'go' @('build', '-ldflags', $ldflags, '-o', (Join-Path $Bin 'lightmail.exe'), './cmd/lightmail')
}

function Build-Frontend {
    Ensure-NodeModules
    Write-Step "Construction de l'interface (frontend\dist)"
    Invoke-Native $Frontend 'npm.cmd' @('run', 'build')
    Write-Step "Intégration dans le binaire (backend\internal\web\dist)"
    Get-ChildItem $WebDist -Force | Where-Object Name -ne '.keep' | Remove-Item -Recurse -Force
    Copy-Item (Join-Path $Frontend 'dist\*') $WebDist -Recurse -Force
}

function Ensure-NodeModules {
    if (-not (Test-Path (Join-Path $Frontend 'node_modules'))) {
        Write-Step 'Installation des dépendances npm'
        Invoke-Native $Frontend 'npm.cmd' @('ci', '--no-audit', '--no-fund')
    }
}

function Start-Vite {
    Ensure-NodeModules
    Write-Step "Interface (Vite, rechargement à chaud) sur $ViteUrl"
    # node + vite.js instead of npm.cmd: Ctrl+C stops cleanly, no batch prompt.
    Invoke-Native $Frontend 'node' @('node_modules/vite/bin/vite.js')
}

# ---------------------------------------------------------------- commands

function Invoke-Setup {
    Assert-Tool 'go'   'Installez Go : winget install GoLang.Go'
    Assert-Tool 'node' 'Installez Node.js : winget install OpenJS.NodeJS'
    Write-Host "    $(go version)"
    Write-Host "    node $(node --version)"

    if (Test-Path $EnvFile) {
        Write-Step '.env existe déjà : conservé'
    } else {
        Write-Step 'Création de .env depuis .env.example (réglé pour le local)'
        $content = (Get-Content (Join-Path $Root '.env.example') -Raw -Encoding UTF8) `
            -replace '(?m)^LIGHTMAIL_PUBLIC_URL=.*$', 'LIGHTMAIL_PUBLIC_URL=http://localhost:8080' `
            -replace '(?m)^LIGHTMAIL_DOMAIN=.*$', 'LIGHTMAIL_DOMAIN=localhost' `
            -replace '(?m)^LIGHTMAIL_LOG_FORMAT=.*$', 'LIGHTMAIL_LOG_FORMAT=text'
        [IO.File]::WriteAllText($EnvFile, $content)  # UTF-8 without BOM
        Write-Warn 'Renseignez LIGHTMAIL_ADMIN_PASSWORD dans .env avant le premier démarrage.'
    }

    Write-Step 'Dossier data\'
    New-Item -ItemType Directory -Force $DataDir | Out-Null

    if (Test-Path $KeyFile) {
        Write-Step 'secrets\master_key existe déjà : conservée'
    } else {
        Write-Step 'Génération de la clé de chiffrement secrets\master_key'
        New-Item -ItemType Directory -Force (Split-Path $KeyFile) | Out-Null
        Push-Location $Backend
        try { $key = (& go run ./cmd/lightmail gen-key) } finally { Pop-Location }
        if ($LASTEXITCODE -ne 0 -or -not $key) { Stop-WithError 'gen-key a échoué' }
        [IO.File]::WriteAllText($KeyFile, "$($key.Trim())`n")
        Write-Warn 'Sauvegardez secrets\master_key : sans elle, les identifiants stockés dans data\ sont perdus.'
    }

    Write-Step 'Dépendances npm'
    Invoke-Native $Frontend 'npm.cmd' @('ci', '--no-audit', '--no-fund')
    Write-Step 'Dépendances Go'
    Invoke-Native $Backend 'go' @('mod', 'download')
    Write-Host ''
    Write-Host 'Prêt. Lancez :  .\dev start' -ForegroundColor Green
}

function Invoke-Start {
    Initialize-Env -Vite
    Build-Backend
    Write-Step 'Backend sur http://127.0.0.1:8080 (API)'
    $proc = Start-Process -FilePath (Join-Path $Bin 'lightmail.exe') -ArgumentList 'serve' -NoNewWindow -PassThru
    try {
        Start-Vite
    } finally {
        if (-not $proc.HasExited) { Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue }
    }
}

function Invoke-Backend {
    Initialize-Env -Vite
    Build-Backend
    Write-Step 'Backend sur http://127.0.0.1:8080 (interface : .\dev frontend dans un autre terminal)'
    Invoke-Native $Root (Join-Path $Bin 'lightmail.exe') @('serve')
}

function Invoke-Serve {
    Initialize-Env
    Build-Frontend
    Build-Backend
    Write-Step "LightMail complet sur $env:LIGHTMAIL_PUBLIC_URL (écoute $env:LIGHTMAIL_LISTEN)"
    Invoke-Native $Root (Join-Path $Bin 'lightmail.exe') @('serve')
}

function Invoke-Mail {
    $messages = 2000
    if ($Rest.Count -ge 1) { $messages = [int]$Rest[0] }
    New-Item -ItemType Directory -Force $DataDir | Out-Null
    $ca = Join-Path $DataDir 'devmail-ca.pem'
    Write-Step 'Compilation de devmail'
    $env:CGO_ENABLED = '0'
    Invoke-Native $Backend 'go' @('build', '-o', (Join-Path $Bin 'devmail.exe'), './cmd/devmail')
    Write-Host ''
    Write-Host '  Comptes  : dev1@devmail.test, dev2@devmail.test  (mot de passe : devmail-pass-1)'
    Write-Host '  IMAPS    : 127.0.0.1:1993     SMTPS : 127.0.0.1:1465'
    Write-Host "  CA       : $ca  (à coller dans « Certificat CA » à l'ajout du compte)"
    Write-Host '  Un nouveau message arrive pour dev1 toutes les 60 s.'
    Write-Host ''
    Invoke-Native $Root (Join-Path $Bin 'devmail.exe') @('-messages', "$messages", '-accounts', '2', '-ca', $ca, '-live', '60s')
}

function Invoke-Cli {
    if ($Rest.Count -eq 0) { $script:Rest = @('help') }
    Initialize-Env -Quiet
    if (-not (Test-Path (Join-Path $Bin 'lightmail.exe'))) { Build-Backend }
    & (Join-Path $Bin 'lightmail.exe') @Rest
    exit $LASTEXITCODE
}

function Invoke-Test {
    Write-Step 'Backend : go vet + go test'
    Invoke-Native $Backend 'go' @('vet', './...')
    Invoke-Native $Backend 'go' @('test', './...')
    Ensure-NodeModules
    Write-Step 'Frontend : typecheck + vitest'
    Invoke-Native $Frontend 'npm.cmd' @('run', 'typecheck')
    Invoke-Native $Frontend 'npm.cmd' @('test')
    Write-Host 'Tous les tests passent.' -ForegroundColor Green
}

function Invoke-Build {
    Build-Frontend
    Build-Backend
    Write-Host "Binaire : $(Join-Path $Bin 'lightmail.exe')" -ForegroundColor Green
}

function Invoke-Clean {
    Write-Step 'Suppression de bin\, frontend\dist et de l''interface intégrée (data\ est conservé)'
    Remove-Item -Recurse -Force (Join-Path $Root 'bin'), (Join-Path $Frontend 'dist') -ErrorAction SilentlyContinue
    Get-ChildItem $WebDist -Force | Where-Object Name -ne '.keep' | Remove-Item -Recurse -Force
}

function Show-Help {
    @'
LightMail - développement sous Windows (sans Docker)

Usage : .\dev <commande>

  setup          Première installation : .env, data\, secrets\master_key, npm ci
  start          Backend + interface Vite (rechargement à chaud) -> http://localhost:5173
  backend        Backend seul (API sur :8080, pour l'interface Vite)
  frontend       Interface Vite seule -> http://localhost:5173
  serve          Construit l'interface, l'intègre et lance l'app complète (URL de .env)
  mail [N]       Serveurs IMAPS/SMTPS de test avec N messages par compte (défaut 2000)
  cli <args>     Commande lightmail avec l'env du projet (ex. : .\dev cli user list)
  test           Tests Go + TypeScript
  build          Construit bin\lightmail.exe avec l'interface intégrée
  clean          Supprime les fichiers construits (data\ est conservé)

Variables : lues dans .env ; une variable déjà définie dans le terminal est prioritaire.
Documentation : docs\DEVELOPMENT.md
'@ | Write-Host
}

switch ($Command.ToLower()) {
    'setup'    { Invoke-Setup }
    'start'    { Invoke-Start }
    'backend'  { Invoke-Backend }
    'frontend' { Start-Vite }
    'serve'    { Invoke-Serve }
    'mail'     { Invoke-Mail }
    'cli'      { Invoke-Cli }
    'test'     { Invoke-Test }
    'build'    { Invoke-Build }
    'clean'    { Invoke-Clean }
    { $_ -in 'help', '-h', '--help', '/?' } { Show-Help }
    default    { Write-Host "Commande inconnue : $Command`n" -ForegroundColor Red; Show-Help; exit 1 }
}
