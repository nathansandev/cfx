<#
.SYNOPSIS
    Install CFX on Windows (x64).
.DESCRIPTION
    Downloads the latest CFX release, installs the package, and optionally
    configures the user environment and .cfx file icon. Uninstall removes CFX
    files and managed settings. DryRun previews changes without applying them.
.EXAMPLE
    .\install.ps1 -DryRun -Yes
.EXAMPLE
    .\install.ps1 -Prefix 'C:\Tools\CFX' -Yes
.EXAMPLE
    .\install.ps1 -Uninstall -DryRun -Yes
#>
[CmdletBinding()]
param(
    [ValidateNotNullOrEmpty()][string]$Prefix,
    [Alias('WhatIf', 'n')][switch]$DryRun,
    [switch]$Uninstall,
    [Alias('y')][switch]$Yes,
    [switch]$NoEnvironment,
    [switch]$NoFileIcons,
    [switch]$NoColor,
    [Alias('h', '?')][switch]$Help
)

$ErrorActionPreference = 'Stop'

if ($Help) {
    Write-Output @'
CFX / Installer for Windows

Usage: .\install.ps1 [options]

  -Prefix DIR       Install directory (CFX_INSTALL_PREFIX or %LOCALAPPDATA%\CFX)
  -DryRun, -WhatIf  Preview only; no downloads or system changes
  -Uninstall        Remove CFX from the selected install directory
  -Yes, -y          Accept defaults without prompting
  -NoEnvironment    Skip user PATH and CMAKE_PREFIX_PATH updates
  -NoFileIcons      Skip .cfx file icon registration
  -NoColor          Disable terminal colors (also honors NO_COLOR)
  -Help, -h         Show this help

Examples:
  .\install.ps1 -DryRun -Yes
  .\install.ps1 -Prefix 'C:\Tools\CFX' -Yes
  .\install.ps1 -Uninstall -DryRun -Yes
'@
    return
}

$consoleAvailable = $false
try {
    $consoleAvailable = -not [Console]::IsInputRedirected -and
        -not [Console]::IsOutputRedirected -and
        [Environment]::UserInteractive -and $Host.Name -eq 'ConsoleHost'
} catch { }
# A host started with -NonInteractive can still have a console attached.
$nonInteractive = @(
    [Environment]::GetCommandLineArgs() |
        Where-Object { $_ -match '(?i)^[-/]noninteractive$' }
).Count -gt 0
$interactive = $consoleAvailable -and -not $Yes -and -not $nonInteractive
$useColor = $consoleAvailable -and -not $NoColor -and
    -not (Test-Path Env:NO_COLOR) -and $env:TERM -ne 'dumb'

function Write-Cfx {
    param([string]$Message = '', [ConsoleColor]$Color = 'Gray', [switch]$NoNewline)
    if ($useColor) { Write-Host $Message -ForegroundColor $Color -NoNewline:$NoNewline }
    else { Write-Host $Message -NoNewline:$NoNewline }
}
function Write-Rule {
    Write-Cfx '  ----------------------------------------------------' DarkGray
}
function Write-Section([string]$Name) {
    Write-Cfx
    Write-Cfx "  $Name" Cyan
    Write-Rule
}
function Write-Field([string]$Name, [string]$Value) {
    Write-Cfx ('  {0,-17} {1}' -f $Name, $Value)
}
function Write-Info([string]$Message) {
    Write-Cfx "  [INFO] $Message" Cyan
}
function Write-Ok([string]$Message) {
    Write-Cfx "  [ OK ] $Message" Green
}
function Write-CfxWarning([string]$Message) {
    Write-Cfx "  [WARN] $Message" Yellow
}
function Write-Step([int]$Number, [string]$Message) {
    Write-Cfx
    Write-Cfx "  [$Number/6] $Message" Cyan
}
function Write-Plan([string]$Message) {
    Write-Cfx "        $Message" Yellow
}

function Read-CfxInput([string]$Question, [string]$Default) {
    if (-not $interactive) { return $Default }
    Write-Cfx "  ? $Question [$Default]: " Cyan -NoNewline
    try {
        $answer = Read-Host
    } catch {
        return $Default
    }
    if ([string]::IsNullOrWhiteSpace($answer)) { return $Default }
    return $answer.Trim()
}
function Read-CfxConfirmation([string]$Question, [bool]$Default) {
    if (-not $interactive) { return $Default }
    $hint = if ($Default) { 'Y/n' } else { 'y/N' }
    while ($true) {
        Write-Cfx "  ? $Question [$hint]: " Cyan -NoNewline
        try {
            $answer = Read-Host
        } catch {
            return $Default
        }
        if ([string]::IsNullOrWhiteSpace($answer)) { return $Default }
        switch ($answer.Trim().ToLowerInvariant()) {
            { $_ -in 'y', 'yes' } {
                return $true
            }
            { $_ -in 'n', 'no' } {
                return $false
            }
            default {
                Write-CfxWarning 'Please enter yes, no, or press Enter for the default.'
            }
        }
    }
}
function Add-CfxPathEntry([string]$Name, [string]$Value, [string]$Scope, [bool]$Prepend) {
    $current = [Environment]::GetEnvironmentVariable($Name, $Scope)
    $entries = @($current -split ';' | Where-Object { -not [string]::IsNullOrWhiteSpace($_) })
    if ($entries -contains $Value) {
        return
    }
    if ($Prepend) {
        $updated = (@($Value) + $entries) -join ';'
    } else {
        $updated = ($entries + @($Value)) -join ';'
    }
    [Environment]::SetEnvironmentVariable($Name, $updated, $Scope)
}
function Remove-CfxPathEntry([string]$Name, [string]$Value, [string]$Scope) {
    $current = [Environment]::GetEnvironmentVariable($Name, $Scope)
    $entries = @($current -split ';' | Where-Object {
        -not [string]::IsNullOrWhiteSpace($_) -and $_.TrimEnd('\') -ne $Value.TrimEnd('\')
    })
    $updated = if ($entries.Count -eq 0) { $null } else { $entries -join ';' }
    [Environment]::SetEnvironmentVariable($Name, $updated, $Scope)
}
function Remove-CfxInstallation(
    [string]$InstallPrefix,
    [string]$BinaryPath,
    [string]$IconPath,
    [bool]$RemoveEnvironment,
    [bool]$RemoveIcons
) {
    foreach ($file in @(
        (Join-Path $InstallPrefix 'bin\cfxq.exe'),
        (Join-Path $InstallPrefix 'include\cfx.h'),
        (Join-Path $InstallPrefix 'include\cfx_version.h'),
        (Join-Path $InstallPrefix 'include\cfx_version_generated.h'),
        (Join-Path $InstallPrefix 'lib\cfx.lib'),
        (Join-Path $InstallPrefix 'lib\cfx_cpp.lib'),
        (Join-Path $InstallPrefix 'lib\pkgconfig\cfx.pc'),
        (Join-Path $InstallPrefix 'lib\pkgconfig\cfx-cpp.pc')
    )) {
        if (Test-Path -LiteralPath $file -PathType Leaf) {
            Remove-Item -LiteralPath $file -Force
        }
    }
    foreach ($directory in @(
        (Join-Path $InstallPrefix 'include\cfx'),
        (Join-Path $InstallPrefix 'lib\cmake\CFXC'),
        (Join-Path $InstallPrefix 'lib\cmake\CFXCpp'),
        (Join-Path $InstallPrefix 'share\cfx')
    )) {
        if (Test-Path -LiteralPath $directory -PathType Container) {
            Remove-Item -LiteralPath $directory -Recurse -Force
        }
    }
    foreach ($directory in @(
        (Join-Path $InstallPrefix 'include'),
        (Join-Path $InstallPrefix 'lib\pkgconfig'),
        (Join-Path $InstallPrefix 'lib\cmake'),
        (Join-Path $InstallPrefix 'lib'),
        (Join-Path $InstallPrefix 'bin'),
        (Join-Path $InstallPrefix 'share')
    )) {
        if (Test-Path -LiteralPath $directory -PathType Container) {
            $items = @(Get-ChildItem -LiteralPath $directory -Force)
            if ($items.Count -eq 0) { Remove-Item -LiteralPath $directory -Force }
        }
    }

    if ($RemoveEnvironment) {
        Remove-CfxPathEntry 'Path' $BinaryPath 'User'
        Remove-CfxPathEntry 'CMAKE_PREFIX_PATH' $InstallPrefix 'User'
    }

    if ($RemoveIcons) {
        $registryIconPath = 'Software\Classes\.cfx\DefaultIcon'
        $iconKey = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey($registryIconPath)
        if ($null -ne $iconKey) {
            try { $registeredIcon = [string]$iconKey.GetValue('') }
            finally { $iconKey.Close() }
            if ($registeredIcon.Trim('"') -ieq $IconPath) {
                Remove-Item -LiteralPath 'HKCU:\Software\Classes\.cfx\DefaultIcon' -Recurse -Force
            }
        }
    }
    if (-not ('CfxShell' -as [type])) {
        Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class CfxShell {
    [DllImport("Shell32.dll")]
    public static extern void SHChangeNotify(uint eventId, uint flags, IntPtr item1, IntPtr item2);
}
'@
    }
    if ($RemoveIcons) {
        [CfxShell]::SHChangeNotify(0x08000000, 0, [IntPtr]::Zero, [IntPtr]::Zero)
    }
}

$temporary = $null
$installationStarted = $false
try {
    Write-Cfx
    Write-Cfx '   +------------------------------------------------+' Cyan
    Write-Cfx '   |                 CFX Installer                  |' Cyan
    Write-Cfx '   +------------------------------------------------+' Cyan
    if ($DryRun) { Write-CfxWarning 'DRY RUN / Preview only. No changes will be made.' }

    if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) {
        throw 'This installer requires Windows. Use install.sh on Linux or macOS.'
    }
    $architecture = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture) {
        'X64' { 'x86_64' }
        default {
            $runtimeArchitecture = (
                [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture
            )
            throw "Unsupported architecture: $runtimeArchitecture"
        }
    }

    Write-Section '01 / Configuration'
    if (-not $interactive) { Write-Info 'Using defaults and explicit options (no prompts).' }
    if (-not $PSBoundParameters.ContainsKey('Prefix')) {
        if ($env:CFX_INSTALL_PREFIX) { $Prefix = $env:CFX_INSTALL_PREFIX }
        else {
            $directoryPrompt = if ($Uninstall) { 'Uninstall directory' } else { 'Install directory' }
            $Prefix = Read-CfxInput $directoryPrompt (Join-Path $env:LOCALAPPDATA 'CFX')
        }
    }
    # PowerShell resolves relative paths against its own current location.
    $Prefix = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Prefix)
    $Prefix = [IO.Path]::GetFullPath($Prefix)
    if ($Prefix -match '[;\r\n]') {
        throw 'Install directory must not contain semicolons or newlines.'
    }
    if ($Uninstall) {
        $configureEnvironment = -not $NoEnvironment
        $configureIcons = -not $NoFileIcons
    } else {
        $configureEnvironment = -not $NoEnvironment -and (
            Read-CfxConfirmation 'Configure user PATH and CMAKE_PREFIX_PATH?' $true
        )
        $configureIcons = -not $NoFileIcons -and (
            Read-CfxConfirmation 'Register the .cfx file icon?' $true
        )
    }
    $asset = "cfx-windows-$architecture.zip"
    $url = "https://github.com/nathansandev/cfx/releases/latest/download/$asset"
    $bin = Join-Path $Prefix 'bin'
    $icon = Join-Path $Prefix 'share\cfx\icons\cfx-file.ico'
    $extensionKey = 'HKCU:\Software\Classes\.cfx'
    $iconKey = Join-Path $extensionKey 'DefaultIcon'

    Write-Section '02 / Installation summary'
    Write-Field 'Platform' "windows / $architecture"
    if ($Uninstall) {
        Write-Field 'Operation' 'Uninstall CFX'
    } else {
        Write-Field 'Release' 'Latest available on GitHub'
        Write-Field 'Package' $asset
    }
    Write-Field 'Destination' $Prefix
        $environmentState = if ($configureEnvironment) { 'Enabled' } else { 'Unchanged' }
        $iconState = if ($configureIcons) { 'Enabled' } else { 'Skipped' }
        Write-Field 'User environment' $environmentState
        Write-Field 'File icons' $iconState
    $confirmation = if ($Uninstall) { 'Uninstall CFX with these settings?' } else { 'Install CFX with these settings?' }
    if ($Uninstall -and -not $DryRun -and -not $interactive -and -not $Yes) {
        throw 'Noninteractive uninstall requires -Yes. Use -DryRun to preview.'
    }
    if (-not (Read-CfxConfirmation $confirmation $true)) {
        Write-Info 'Operation cancelled. No changes made.'
        return
    }

    # All mutating operations are below this return, including temp directories.
    if ($DryRun) {
        if ($Uninstall) {
            Write-Section '03 / Dry-run uninstallation plan'
            Write-Plan "Remove CFX binaries and SDK files from $Prefix"
            if ($configureEnvironment) { Write-Plan 'Remove CFX entries from user PATH and CMAKE_PREFIX_PATH' }
            if ($configureIcons) { Write-Plan 'Remove the CFX .cfx file icon registration' }
            Write-Section 'Dry run complete'
            Write-Ok 'No files, environment variables or registry keys were changed.'
            return
        }
        Write-Section '03 / Dry-run execution plan'
        Write-Step 1 'Prepare and download'
        Write-Plan "Download $url to a temporary directory"
        Write-Step 2 'Extract package'
        Write-Plan "Extract $asset into temporary staging"
        Write-Step 3 'Install files'
        Write-Plan "Create $Prefix and copy package contents (overwrite matching files)"
        Write-Step 4 'Configure environment'
        if ($configureEnvironment) {
            Write-Plan "Add $bin to user PATH"
            Write-Plan "Add $Prefix to user and current process CMAKE_PREFIX_PATH"
            Write-Plan 'Add the binary directory to current process PATH'
        } else {
            Write-Plan 'Leave environment variables unchanged'
        }
        Write-Step 5 'Register file icons'
        if ($configureIcons) {
            Write-Plan "Set $iconKey to $icon if the icon is included"
            Write-Plan 'Notify Windows Explorer of the association change'
        } else {
            Write-Plan 'Skip registry and Explorer changes'
        }
        Write-Step 6 'Finish'
        Write-Plan 'Remove temporary staging and print next steps'
        Write-Section 'Dry run complete'
        Write-Ok 'No downloads, files, environment variables or registry keys were changed.'
        return
    }

    if ($Uninstall) {
        Write-Section '03 / Uninstallation'
        Remove-CfxInstallation $Prefix $bin $icon $configureEnvironment $configureIcons
        Write-Ok "CFX files removed from $Prefix."
        Write-Section 'CFX uninstallation complete'
        return
    }

    Write-Section '03 / Installation'
    Write-Step 1 'Prepare and download'
    $temporary = Join-Path ([IO.Path]::GetTempPath()) ('cfx-' + [guid]::NewGuid().ToString('N'))
    $archive = Join-Path $temporary $asset
    $staging = Join-Path $temporary 'package'
    New-Item -ItemType Directory -Path $staging -Force | Out-Null
    Invoke-WebRequest -Uri $url -OutFile $archive -UseBasicParsing
    Write-Ok 'Release downloaded.'

    Write-Step 2 'Extract package'
    Expand-Archive -LiteralPath $archive -DestinationPath $staging
    Write-Ok 'Package extracted.'

    Write-Step 3 'Install files'
    New-Item -ItemType Directory -Path $Prefix -Force | Out-Null
    $installationStarted = $true
    Get-ChildItem -LiteralPath $staging -Force | ForEach-Object {
        Copy-Item -LiteralPath $_.FullName -Destination $Prefix -Recurse -Force
    }
    Write-Ok "Files installed in $Prefix."

    Write-Step 4 'Configure environment'
    if ($configureEnvironment) {
        Add-CfxPathEntry 'Path' $bin 'User' $false
        Add-CfxPathEntry 'CMAKE_PREFIX_PATH' $Prefix 'User' $true
        Add-CfxPathEntry 'Path' $bin 'Process' $false
        Add-CfxPathEntry 'CMAKE_PREFIX_PATH' $Prefix 'Process' $true
        Write-Ok 'User and current process PATH and CMAKE_PREFIX_PATH configured.'
    } else {
        Write-Info 'Environment variables left unchanged.'
    }

    Write-Step 5 'Register file icons'
    if (-not $configureIcons) {
        Write-Info 'File icon registration skipped.'
    } elseif (-not (Test-Path -LiteralPath $icon -PathType Leaf)) {
        Write-CfxWarning "Icon not found: $icon. Registry left unchanged."
    } else {
        try {
            if (-not (Test-Path -LiteralPath $extensionKey)) {
                New-Item -Path $extensionKey -Force | Out-Null
            }
            if (-not (Test-Path -LiteralPath $iconKey)) {
                New-Item -Path $iconKey -Force | Out-Null
            }
            Set-Item -Path $iconKey -Value ('"' + $icon + '"')
            if (-not ('CfxShell' -as [type])) {
                Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class CfxShell {
    [DllImport("Shell32.dll")]
    public static extern void SHChangeNotify(uint eventId, uint flags, IntPtr item1, IntPtr item2);
}
'@
            }
            [CfxShell]::SHChangeNotify(0x08000000, 0, [IntPtr]::Zero, [IntPtr]::Zero)
            Write-Ok '.cfx file icon registered.'
        } catch {
            Write-CfxWarning "File icon setup was incomplete: $($_.Exception.Message)"
        }
    }

    Write-Step 6 'Finish'
    Remove-Item -LiteralPath $temporary -Recurse -Force
    $temporary = $null
    Write-Ok 'Temporary files cleaned up.'
    Write-Section 'CFX installation complete'
    Write-Field 'Installed to' $Prefix
    if ($configureEnvironment) {
        Write-Info 'Open a new terminal to pick up your user environment.'
    } else {
        Write-Info "Add $bin to PATH and $Prefix to CMAKE_PREFIX_PATH manually."
    }
    Write-Info 'Then try: cfxq --help'
    Write-Cfx
} catch {
    Write-Cfx "  [FAIL] $($_.Exception.Message)" Red
    if ($installationStarted) {
        Write-CfxWarning 'Installation may be incomplete; changes were not rolled back.'
    }
    throw
} finally {
    if ($null -ne $temporary) {
        Remove-Item -LiteralPath $temporary -Recurse -Force -ErrorAction SilentlyContinue
    }
}
