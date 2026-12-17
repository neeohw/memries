# Starts Memries: the server, and Caddy in front of it for the web interface.
# Ctrl+C stops both. ASCII only: Windows PowerShell 5.1 misreads UTF-8 here.
$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath $PSScriptRoot

if (-not (Get-Command caddy -ErrorAction SilentlyContinue)) {
    Write-Host 'Caddy is missing. Install what Memries needs, then open a new window:'
    Write-Host '  winget install CaddyServer.Caddy'
    Write-Host '  winget install Gyan.FFmpeg'
    Write-Host '  winget install OliverBetz.ExifTool'
    exit 1
}

$config = Join-Path $PSScriptRoot 'memries.yaml'
if (-not (Test-Path -LiteralPath $config)) {
    $bytes = New-Object byte[] 32
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    $rng.GetBytes($bytes)
    $rng.Dispose()
    # Forward slashes: a backslash is an escape in a quoted YAML string.
    $pictures = [Environment]::GetFolderPath('MyPictures').Replace('\', '/')
    $text = [IO.File]::ReadAllText((Join-Path $PSScriptRoot 'memries.example.yaml'))
    $text = $text.Replace('replace-with-32-byte-random-base64', [Convert]::ToBase64String($bytes))
    $text = $text.Replace('replace-with-your-pictures-folder', $pictures)
    # WriteAllText writes UTF-8 with no byte order mark.
    [IO.File]::WriteAllText($config, $text)
    Write-Host "Created memries.yaml. Photos can be added from $pictures."
}

$caddy = Start-Process caddy -ArgumentList 'run', '--config', 'Caddyfile', '--adapter', 'caddyfile' -NoNewWindow -PassThru
try {
    Write-Host 'Memries: http://localhost:5988'
    & (Join-Path $PSScriptRoot 'bin\memries-server.exe') --config memries.yaml
    $code = $LASTEXITCODE
} finally {
    if (-not $caddy.HasExited) { Stop-Process -Id $caddy.Id -Force }
}
exit $code
