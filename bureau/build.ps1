#Requires -Version 5.1
# Compilation hors ligne du candidat. Une qualification absente bloque la livraison.
$ErrorActionPreference = 'Stop'
$before = @{}
foreach ($key in 'GOOS','GOARCH','CGO_ENABLED','GOPROXY','GOSUMDB','GOTOOLCHAIN','GOFLAGS','GOWORK','ALCHIDOCS_BUREAU_EXE') {
    $before[$key] = [Environment]::GetEnvironmentVariable($key)
}
function Assert-GoResult {
    if ($LASTEXITCODE -ne 0) { throw "Echec de Go ($LASTEXITCODE). Candidat non qualifie." }
}
function Assert-PackageContent([string]$Directory, [string]$Digest) {
    $expected = 'alchidocs-bureau.exe','alchidocs-bureau.exe.sha256','LICENSE','LICENCES-TIERCES.md'
    $items = @(Get-ChildItem -LiteralPath $Directory -Force)
    if ($items.Count -ne $expected.Count -or (Compare-Object $expected $items.Name -CaseSensitive)) {
        throw 'Contenu inattendu du paquet.'
    }
    foreach ($item in $items) {
        if ($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw 'Fichier ordinaire requis dans le paquet.'
        }
    }
    $program = Join-Path $Directory 'alchidocs-bureau.exe'
    if ((Get-FileHash -LiteralPath $program).Hash -ne $Digest -or
        [IO.File]::ReadAllText("$program.sha256") -cne "$Digest  alchidocs-bureau.exe`n") {
        throw 'Empreinte du paquet incorrecte.'
    }
    foreach ($source in '../LICENSE','LICENCES-TIERCES.md') {
        $copy = Join-Path $Directory (Split-Path -Leaf $source)
        if ((Get-FileHash -LiteralPath $source).Hash -ne (Get-FileHash -LiteralPath $copy).Hash) {
            throw 'Licence du paquet incorrecte.'
        }
    }
}
$stage=$null
Push-Location -LiteralPath $PSScriptRoot
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    $env:GOPROXY = 'off'
    $env:GOSUMDB = 'off'
    $env:GOTOOLCHAIN = 'local'
    $env:GOFLAGS = '-mod=readonly'
    $env:GOWORK = 'off'
    $tags = 'noasm purego'
    if ((go env GOVERSION) -ne 'go1.27.5') { throw 'Go 1.27.5 requis.' }
    $motor = Join-Path (go env GOMODCACHE) 'github.com/itsgiahung/topdf@v0.2.2/internal/docxpdf/docxide.wasm.gz'
    if ((Get-FileHash -LiteralPath $motor -Algorithm SHA256).Hash -ne '2dc14d3bf858b6b3dec0da33ad8dad67fcfec1ca18a07e99d0fb0686350c3cb1') {
        throw 'Empreinte du moteur inattendue.'
    }
    New-Item -ItemType Directory -Force -Path dist | Out-Null
    # Go 1.27.5 cherche un ziphash pour alchidocs v0.0.0 si le module
    # local n'est pas lui aussi une racine pendant la verification.
    $work = Join-Path $PSScriptRoot ('dist/' + [guid]::NewGuid().ToString() + '.work')
    try {
        [IO.File]::WriteAllText($work, "go 1.27.5`nuse (`n ../`n ../../`n)`n")
        $env:GOWORK = $work
        go mod verify
        Assert-GoResult
    } finally {
        $env:GOWORK = 'off'
        foreach ($file in $work,"$work.sum") {
            if (Test-Path -LiteralPath $file) { Remove-Item -LiteralPath $file }
        }
    }
    foreach ($system in 'linux','windows') {
        $env:GOOS = $system
        go vet -tags $tags ./...
        Assert-GoResult
    }
    # Le dossier temporaire reste hors de dist, sur le meme volume.
    $stage = (New-Item -ItemType Directory -Path (Join-Path $PSScriptRoot ('.qualification-' + [guid]::NewGuid()))).FullName
    $exe = Join-Path $stage 'alchidocs-bureau.exe'
    $first = $null
    foreach ($pass in 1,2) {
        go build -buildvcs=false -tags $tags -trimpath -ldflags '-s -w -buildid= -H=windowsgui -X alchidocs/internal/cli.Version=0.4.1-bureau-experimental' -o $exe .
        Assert-GoResult
        $hash = (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash.ToLowerInvariant()
        Write-Host "Compilation $pass SHA-256 $hash"
        if ($first -and $hash -ne $first) { throw 'Compilation non reproductible.' }
        $first = $hash
    }
    $env:ALCHIDOCS_BUREAU_EXE = $exe
    go test -count=1 -p 1 -tags $tags -json ./...
    Assert-GoResult
    [IO.File]::WriteAllText("$exe.sha256", "$hash  alchidocs-bureau.exe`n")
    Copy-Item -LiteralPath ../LICENSE, LICENCES-TIERCES.md -Destination $stage
    $package = Join-Path $PSScriptRoot ("dist/" + $hash)
    Assert-PackageContent $stage $hash
    if (!(Test-Path -LiteralPath $package)) {
        [IO.Directory]::Move($stage, $package)
        $stage = $null
    }
    Assert-PackageContent $package $hash
    Write-Host "Paquet experimental : $package"
} finally {
    if ($stage -and (Test-Path -LiteralPath $stage)) {
        foreach ($name in 'alchidocs-bureau.exe','alchidocs-bureau.exe.sha256','LICENSE','LICENCES-TIERCES.md') {
            $file = Join-Path $stage $name
            if (Test-Path -LiteralPath $file) { Remove-Item -LiteralPath $file }
        }
        [IO.Directory]::Delete($stage)
    }
    foreach ($key in $before.Keys) {
        [Environment]::SetEnvironmentVariable($key,$before[$key])
    }
    Pop-Location
}
