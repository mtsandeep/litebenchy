# Copy the shared fixture landing page into every app.
# Edit bench/home.html, then run: .\scripts\sync-home.ps1
$root = $PSScriptRoot
$src = Join-Path $root "..\bench\home.html"
$targets = @(
    "..\bench\apps\go\home.html",
    "..\bench\apps\node\home.html",
    "..\bench\apps\python\home.html",
    "..\bench\apps\php\home.html",
    "..\bench\apps\rust\src\home.html"
)
foreach ($target in $targets) {
    Copy-Item $src (Join-Path $root $target) -Force
    Write-Host "synced $target"
}
