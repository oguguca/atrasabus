# Compila o servidor, envia para a maquina e instala. Serve para a primeira
# vez e para cada versao nova:
#
#   powershell -ExecutionPolicy Bypass -File implantar\enviar.ps1 -Maquina IP -Chave caminho\da\chave.key
#
# (Sem acentos: o PowerShell 5.1 le este arquivo fora de UTF-8.)
param(
    [Parameter(Mandatory = $true)][string]$Maquina,
    [Parameter(Mandatory = $true)][string]$Chave,
    [string]$Usuario = 'ubuntu'
)
$ErrorActionPreference = 'Stop'
$raiz = Split-Path -Parent $PSScriptRoot
$alvo = "$Usuario@$Maquina"
$pacote = Join-Path $env:TEMP 'atrasabus-pacote'

function Assert-Comando([string]$oque) {
    if ($LASTEXITCODE -ne 0) { throw "Falhou: $oque" }
}

$gtfs = Join-Path $raiz 'dados\gtfs\gtfs.zip'
if (-not (Test-Path $gtfs)) { throw "Falta o GTFS em $gtfs" }
if (-not (Test-Path $Chave)) { throw "Nao achei a chave SSH em $Chave" }

$segredos = @()
foreach ($nome in 'SPTRANS_TOKEN', 'GEMINI_API_KEY') {
    $valor = [Environment]::GetEnvironmentVariable($nome)
    if (-not $valor) { $valor = [Environment]::GetEnvironmentVariable($nome, 'User') }
    if ($valor) { $segredos += "$nome=$valor" }
    elseif ($nome -eq 'SPTRANS_TOKEN') { throw 'SPTRANS_TOKEN nao definida' }
}

Write-Host '== Conectando'
$arquitetura = ssh -i $Chave -o StrictHostKeyChecking=accept-new $alvo 'uname -m'
Assert-Comando 'conectar por SSH'
switch ("$arquitetura".Trim()) {
    'aarch64' { $goarch = 'arm64' }
    'x86_64' { $goarch = 'amd64' }
    default { throw "Processador desconhecido: $arquitetura" }
}

Write-Host "== Compilando para linux/$goarch"
if (Test-Path $pacote) { Remove-Item -Recurse -Force $pacote }
New-Item -ItemType Directory $pacote | Out-Null
$antes = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
Push-Location $raiz
try {
    $env:GOOS = 'linux'; $env:GOARCH = $goarch; $env:CGO_ENABLED = '0'
    go build -trimpath -o (Join-Path $pacote 'servidor') ./cmd/servidor
    Assert-Comando 'compilar'
}
finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $antes
    Pop-Location
}
Copy-Item $gtfs $pacote
Copy-Item -Recurse (Join-Path $raiz 'web') $pacote
Copy-Item (Join-Path $PSScriptRoot 'instalar.sh') $pacote

Write-Host '== Enviando'
ssh -i $Chave $alvo 'rm -rf ~/atrasabus-pacote'
Assert-Comando 'limpar o envio anterior'
scp -q -r -i $Chave $pacote "${alvo}:"
Assert-Comando 'enviar os arquivos'

Write-Host '== Instalando'
$OutputEncoding = New-Object System.Text.ASCIIEncoding
$segredos | ssh -i $Chave $alvo 'sudo bash ~/atrasabus-pacote/instalar.sh'
Assert-Comando 'instalar na maquina'
Remove-Item -Recurse -Force $pacote
Write-Host '== Pronto. O endereco https do site esta logo acima.'
