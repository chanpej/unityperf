# Run in an x64 Visual Studio 2022 developer PowerShell. The SDK headers
# and release ZIP are build inputs only, never copied into UnityPerf.
param(
    [Parameter(Mandatory)][string]$SourceRoot,
    [Parameter(Mandatory)][string]$ReleaseZip,
    [Parameter(Mandatory)][string]$JsonInclude
)
$ErrorActionPreference = 'Stop'
$SourceRoot = (Resolve-Path -LiteralPath $SourceRoot).Path
$ReleaseZip = (Resolve-Path -LiteralPath $ReleaseZip).Path
$JsonInclude = (Resolve-Path -LiteralPath $JsonInclude).Path
if ((Get-FileHash -LiteralPath $ReleaseZip).Hash -ne '6D4CBCCA8A9FB93AA6994A4561A4384F6572DC78DADAE1C775A780D806C0781E') {
    throw 'Expected official RenderDoc 1.34 Windows x64 release.'
}
if ((Get-FileHash -LiteralPath (Join-Path $JsonInclude 'nlohmann/json.hpp')).Hash -ne '9BEA4C8066EF4A1C206B2BE5A36302F8926F7FDC6087AF5D20B417D0CF103EA6') {
    throw 'Expected nlohmann/json 3.11.3 single header.'
}
Push-Location (Join-Path $PSScriptRoot '../..')
try {
    $work = Join-Path (Get-Location) '.tmp/rd-native'
    New-Item -ItemType Directory -Path $work -Force | Out-Null
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zip = [System.IO.Compression.ZipFile]::OpenRead($ReleaseZip)
    try {
        [System.IO.Compression.ZipFileExtensions]::ExtractToFile($zip.GetEntry('RenderDoc_1.34_64/renderdoc.dll'), "$work/renderdoc.dll", $true)
    } finally { $zip.Dispose() }
    $exports = @(dumpbin.exe /nologo /exports "$work/renderdoc.dll" | ForEach-Object {
        if ($_ -match '\s(RENDERDOC_\w+)$') { $matches[1] }
    })
    if (!$exports.Count) { throw 'No public symbols found.' }
    @('LIBRARY renderdoc.dll', 'EXPORTS') + $exports | Set-Content -Encoding ascii "$work/renderdoc.def"
    lib.exe /nologo /machine:x64 "/def:$work/renderdoc.def" "/out:$work/renderdoc.lib"
    if ($LASTEXITCODE) { throw 'Cannot construct import library.' }
    cl.exe /nologo /EHsc /O2 /MT /std:c++17 /utf-8 /DRENDERDOC_PLATFORM_WIN32 /DNOMINMAX /D_CRT_SECURE_NO_WARNINGS "/I$SourceRoot/renderdoc/api/replay" "/I$JsonInclude" "/Fo:$work/main.obj" "/Fe:$work/UnityPerfGPU.exe" build/renderdoc/native/main.cpp "$work/renderdoc.lib" /link /Brepro /NODEFAULTLIB:OLDNAMES.lib
    if ($LASTEXITCODE) { throw 'GPU helper compilation failed.' }
    go run ./build/renderdoc $ReleaseZip "$work/UnityPerfGPU.exe"
    if ($LASTEXITCODE) { throw 'Failed to package runtime.' }
} finally { Pop-Location }
