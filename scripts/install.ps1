$ErrorActionPreference = 'Stop'

$architecture = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture) {
    'X64' { 'x86_64' }
    default { throw "Unsupported architecture: $([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture)" }
}

$prefix = if ($env:CFX_INSTALL_PREFIX) {
    $env:CFX_INSTALL_PREFIX
} else {
    Join-Path $env:LOCALAPPDATA 'CFX'
}
$asset = "cfx-windows-$architecture.zip"
$url = "https://github.com/nathansandev/cfx/releases/latest/download/$asset"
$temporary = Join-Path ([System.IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString())
$archive = Join-Path $temporary $asset
$staging = Join-Path $temporary 'package'

try {
    New-Item -ItemType Directory -Path $staging -Force | Out-Null
    Invoke-WebRequest -Uri $url -OutFile $archive
    Expand-Archive -Path $archive -DestinationPath $staging
    New-Item -ItemType Directory -Path $prefix -Force | Out-Null
    Copy-Item -Path (Join-Path $staging '*') -Destination $prefix -Recurse -Force

    $bin = Join-Path $prefix 'bin'
    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $entries = @($userPath -split ';' | Where-Object { $_ })
    if ($entries -notcontains $bin) {
        [Environment]::SetEnvironmentVariable('Path', (($entries + $bin) -join ';'), 'User')
    }
    Write-Output "Installed CFX into $prefix"
    Write-Output 'Open a new terminal to use cfxq.'
} finally {
    Remove-Item -Path $temporary -Recurse -Force -ErrorAction SilentlyContinue
}
