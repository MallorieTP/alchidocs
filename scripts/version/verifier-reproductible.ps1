# Depuis la racine du dépôt, avec PowerShell 7 et les modules Go en cache.
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/commun.ps1"

Invoke-ControleGo 'dist' {
    # Lire les valeurs sans exécuter build.ps1. Si la recette change, exiger une relecture.
    $source = Get-Content -LiteralPath build.ps1 -Raw -Encoding UTF8
    if ($source -notmatch '(?m)^\$version = ''([0-9A-Za-z.+-]+)''\r?$') {
        throw 'La version de build.ps1 est introuvable.'
    }
    $version = $Matches[1]
    if ($source -notmatch '(?m)^\$etiquettes = ''noasm purego''\r?$' -or
        $source -notmatch '(?m)^ +go build -buildvcs=false -tags \$etiquettes -trimpath -ldflags "([^"\r\n]+)" -o dist\\alchidocs\.exe \./cmd/alchidocs\r?$') {
        throw 'La commande Windows de build.ps1 a changé. Relisez ses options avant de comparer.'
    }
    $liaison = $Matches[1].Replace('$version', $version)
    $empreintes = foreach ($numero in 1, 2) {
        $dossier = New-Item -ItemType Directory -Path (Join-Path $travail $numero)
        $exe = Join-Path $dossier.FullName 'alchidocs.exe'
        # Chaque compilation repart sans objets compilés par la précédente.
        $env:GOCACHE = Join-Path $dossier.FullName 'cache'
        go build -buildvcs=false -tags 'noasm purego' -trimpath -ldflags $liaison -o $exe ./cmd/alchidocs
        if ($LASTEXITCODE -ne 0) { throw "La compilation $numero a échoué (code $LASTEXITCODE)." }
        $empreinte = Get-Empreinte $exe
        Write-Host "Compilation $numero, SHA-256 = $empreinte"
        $empreinte
    }
    if ($empreintes[0] -ne $empreintes[1]) {
        throw 'Les empreintes des deux compilations diffèrent.'
    }
    Write-Host 'Le résultat des deux compilations est identique.'
}
