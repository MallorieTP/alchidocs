#Requires -Version 7
# Compile Alchidocs pour Windows 64 bits : vérification, tests, compilation,
# puis empreinte SHA-256. Compile ensuite le programme pour Linux 64 bits, sans
# pouvoir l'essayer ici. Résultat dans dist\.

$ErrorActionPreference = 'Stop'
$version = '0.3.0'
# Sans assembleur : ce qui est essayé est ce qui est livré.
$etiquettes = 'noasm purego'

# Arrête le script si la dernière commande a échoué.
function Test-Etape([string]$Nom) {
    if ($LASTEXITCODE -ne 0) {
        Write-Host "Échec : $Nom (code $LASTEXITCODE)." -ForegroundColor Red
        exit 1
    }
}

# Lance tous les essais, un paquet après l'autre : ensemble, ils demanderaient plusieurs
# Go de mémoire. Affiche la réponse de chaque paquet et le détail des échecs, et rend la
# liste des essais sautés avec leur raison : un essai sauté ne prouve rien.
function Invoke-Essais {
    $textes = @{}
    # -count=1 : tout est relancé, et Go ne relit pas la longue liste des fichiers touchés.
    go test -json -count=1 -p 1 -tags $etiquettes ./... | ForEach-Object {
        $e = $_ | ConvertFrom-Json
        $essai = "$($e.Package) $($e.Test)"
        if (-not $e.Test) {
            if ($e.Output -and $e.Output -ne "PASS`n") { Write-Host $e.Output -NoNewline }
            if ($e.Action -eq 'fail') {
                # Ce qui n'a pas réussi, même coupé par un arrêt brutal.
                $textes.Keys | Where-Object { $_ -like "$essai*" } | ForEach-Object { Write-Host $textes[$_] -ForegroundColor Red }
            }
        }
        elseif ($e.Action -eq 'output' -and $e.Output -notmatch '^\s*(=== |--- PASS|--- SKIP)') {
            $textes[$essai] += $e.Output
        }
        elseif ($e.Action -in 'pass', 'skip') {
            if ($e.Action -eq 'skip') { "$($e.Test) : $("$($textes[$essai])".Trim())" }
            $textes.Remove($essai)
        }
    }
    Test-Etape 'go test'
}

# Les variables modifiées ici sont remises en état à la fin, même après un échec.
$avant = @{}
foreach ($nom in 'PATH', 'CGO_ENABLED', 'GOOS', 'GOARCH', 'GOFLAGS', 'GOTOOLCHAIN') {
    $avant[$nom] = [Environment]::GetEnvironmentVariable($nom)
}
$accents = [Console]::OutputEncoding

Push-Location -LiteralPath $PSScriptRoot
try {
    # Une génération interrompue peut laisser un dossier incomplet.
    $images = @(
        'photo.jpg', 'petit.jpg', 'geant.jpg', 'tourne.jpg', 'scan.png',
        'png-deguise.jpg', 'image.bmp', 'image.gif', 'image.webp',
        'iphone.heic', 'iphone-debout.heic', 'gris.heic', 'heic-deguise.jpg',
        'tuiles-10bits-debut.heic', 'trois-pages.tiff', 'casse.jpg', 'vide.jpg'
    )
    $manquantes = $images | Where-Object { -not (Test-Path -LiteralPath "testdata/$_" -PathType Leaf) }
    if ($manquantes) {
        throw @"
Images de test manquantes dans testdata : $($manquantes -join ', ').
Depuis la racine du dépôt, avec Go 1.27.5 et FFmpeg (encodeur libwebp) dans le PATH,
générez les images dans un nouveau dossier. Si testdata existe, mettez-le d'abord de côté.
go run -tags 'noasm purego' ./scripts/fixtures --out testdata
"@
    }

    if (-not (Get-Command go -CommandType Application -ErrorAction SilentlyContinue)) {
        # Go absent du PATH : prendre la version la plus haute de %USERPROFILE%\.local.
        $bin = Get-ChildItem -Path "$env:USERPROFILE\.local\go-*\go\bin\go.exe" -ErrorAction SilentlyContinue |
            Sort-Object { $_.Directory.Parent.Parent.Name.Substring(3) -as [version] } |
            Select-Object -Last 1 -ExpandProperty DirectoryName
        if (-not $bin) {
            Write-Host 'Go est introuvable. Installez Go 1.27.5 ou plus récent depuis go.dev.' -ForegroundColor Red
            exit 1
        }
        $env:PATH = "$bin;$env:PATH"
    }

    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:GOFLAGS = '-mod=readonly' # go.mod n'est jamais modifié en route
    $env:GOTOOLCHAIN = 'local'     # pas d'autre version de Go téléchargée
    [Console]::OutputEncoding = [Text.Encoding]::UTF8 # celui des réponses de Go

    Write-Host 'Vérification des bibliothèques…'
    go mod verify
    Test-Etape 'go mod verify'

    Write-Host 'Vérification du code…'
    go vet -tags $etiquettes ./...
    Test-Etape 'go vet'

    Write-Host 'Tests…'
    $sautes = @(Invoke-Essais)

    # -buildvcs=false : sans le numéro du commit, les mêmes sources donnent le même
    # fichier, dans un dépôt git ou non.
    Write-Host 'Compilation…'
    go build -buildvcs=false -tags $etiquettes -trimpath -ldflags "-s -w -buildid= -H=windowsgui -X alchidocs/internal/cli.Version=$version" -o dist\alchidocs.exe ./cmd/alchidocs
    Test-Etape 'go build'

    $empreinte = (Get-FileHash -LiteralPath dist\alchidocs.exe -Algorithm SHA256).Hash.ToLowerInvariant()
    # Une fin de ligne Windows gênerait « sha256sum -c » sous Linux.
    Set-Content -LiteralPath dist\alchidocs.exe.sha256 -Value "$empreinte  alchidocs.exe`n" -NoNewline

    Write-Host 'Compilation pour Linux…'
    $env:GOOS = 'linux'
    go vet -tags $etiquettes ./...
    Test-Etape 'go vet (Linux)'
    go build -buildvcs=false -tags $etiquettes -trimpath -ldflags "-s -w -buildid= -X alchidocs/internal/cli.Version=$version" -o dist\alchidocs-linux-amd64 ./cmd/alchidocs
    Test-Etape 'go build (Linux)'

    $empreinteLinux = (Get-FileHash -LiteralPath dist\alchidocs-linux-amd64 -Algorithm SHA256).Hash.ToLowerInvariant()
    Set-Content -LiteralPath dist\alchidocs-linux-amd64.sha256 -Value "$empreinteLinux  alchidocs-linux-amd64`n" -NoNewline

    Copy-Item -LiteralPath LICENSE, LICENCES-TIERCES.md -Destination dist\

    Write-Host "Terminé : $PSScriptRoot\dist\alchidocs.exe (version $version)"
    Write-Host "SHA-256 : $empreinte"
    Write-Host "Linux : $PSScriptRoot\dist\alchidocs-linux-amd64 (compilé ; essais sous Linux : voir le Dockerfile)"
    Write-Host "SHA-256 : $empreinteLinux"
    Write-Host "Essais sautés sur ce PC, donc non exécutés : $($sautes.Count)"
    $sautes | ForEach-Object { Write-Host "  $_" }
}
finally {
    [Console]::OutputEncoding = $accents
    foreach ($nom in $avant.Keys) {
        # Une variable absente avant le script est retirée, pas laissée vide.
        if ($null -eq $avant[$nom]) {
            Remove-Item "Env:$nom" -ErrorAction SilentlyContinue
        }
        else {
            [Environment]::SetEnvironmentVariable($nom, $avant[$nom])
        }
    }
    Pop-Location
}
