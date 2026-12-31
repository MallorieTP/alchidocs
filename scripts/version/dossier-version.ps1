param(
    [ValidatePattern('^[a-zA-Z0-9_-][a-zA-Z0-9._-]*\.exe$')]
    [string]$Programme = 'alchidocs.exe'
)

$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/commun.ps1"

function Write-Document([string]$Nom, [string[]]$Lignes) {
    $chemin = Join-Path $parent $Nom
    if ((Test-Path -LiteralPath $chemin) -and
        ((Get-Item -LiteralPath $chemin).Attributes -band [IO.FileAttributes]::ReparsePoint)) {
        throw "Le fichier $Nom est un lien."
    }
    [IO.File]::WriteAllText($chemin, ($Lignes -join "`n") + "`n", [Text.UTF8Encoding]::new($false))
}

function Get-TextePublic([string]$Texte) {
    # Les erreurs de Windows peuvent inclure le dossier personnel ou temporaire.
    $Texte.Replace($travail, '[temp]').Replace($PWD.Path, '[projet]') -replace '(?i)[a-z]:[\\/]Users[\\/][^\\/\s]+', '[profil]'
}

function Write-Composants([string]$Exe, [string[]]$Infos) {
    $raison = 'cyclonedx-gomod est absent'
    if (Get-Command cyclonedx-gomod -CommandType Application -ErrorAction SilentlyContinue) {
        $env:GOFLAGS = '-mod=readonly -tags=noasm,purego'
        try {
            foreach ($mode in 'app', 'bin') {
                $fichier = Join-Path $travail "$mode.json"
                $cible = @(if ($mode -eq 'app') { '-main', './cmd/alchidocs' } else { $Exe })
                # L'outil peut émettre des avertissements même en cas de succès.
                $messages = & {
                    $ErrorActionPreference = 'Continue'
                    cyclonedx-gomod $mode -json -licenses -output $fichier @cible 2>&1
                }
                if ($LASTEXITCODE -eq 0 -and (Test-Path -LiteralPath $fichier)) {
                    $json = [IO.File]::ReadAllText($fichier)
                    try { $liste = $json | ConvertFrom-Json }
                    catch { $liste = $null }
                    if ($liste.bomFormat -eq 'CycloneDX' -and $liste.components.Count -gt 0) {
                        Write-Document 'composants.cdx.json' $json
                        $origine = if ($mode -eq 'app') { 'des sources Windows' } else { 'du programme Windows, car le mode app a échoué' }
                        return "La liste composants.cdx.json provient $origine (CycloneDX, mode $mode). Les licences détectées restent à confirmer. Consultez aussi LICENCES-TIERCES.md."
                    }
                }
                Write-Warning "Le mode $mode de cyclonedx-gomod a échoué. $($messages | Select-Object -Last 1)"
            }
            $raison = 'les deux modes de cyclonedx-gomod ont échoué'
        }
        finally { $env:GOFLAGS = '-mod=readonly' }
    }
    $avis = "Attention, $raison. Le fichier composants.txt reprend les modules de go version -m, sans CycloneDX ni analyse des licences."
    Write-Warning $avis
    Write-Document 'composants.txt' (@($avis) + @($Infos -match '^\s*(mod|dep|=>)\s'))
    return $avis
}

function Write-Essais {
    $comptes = @{ pass = 0; skip = 0; fail = 0 }
    $traces = [Collections.Generic.Dictionary[string,string]]::new()
    $ignores = [Collections.Generic.List[string]]::new()
    $echecs = [Collections.Generic.List[string]]::new()
    go test -json -count=1 -p 1 -tags 'noasm purego' ./... | ForEach-Object {
        $e = $_ | ConvertFrom-Json
        $cle = "$($e.Package) $($e.Test)"
        if ($e.Test) {
            if ($e.Action -eq 'output' -and $e.Output -notmatch '^\s*(=== |--- (PASS|SKIP|FAIL))') {
                $traces[$cle] += $e.Output
            }
            elseif ($comptes.ContainsKey($e.Action)) {
                $comptes[$e.Action]++
                if ($e.Action -eq 'skip') {
                    $motif = "$($traces[$cle])".Trim()
                    if (-not $motif) { $motif = 'Go ne donne pas de raison.' }
                    $ignores.Add((Get-TextePublic "$cle — $motif"))
                }
                if ($e.Action -eq 'fail') {
                    $echecs.Add($cle)
                    Write-Host "$cle $($traces[$cle])"
                }
                [void]$traces.Remove($cle)
            }
        }
        elseif ($e.Action -eq 'fail') { $echecs.Add("Paquet en échec : $($e.Package)") }
    }
    $code = $LASTEXITCODE
    $bilan = "Essais Windows, sous-essais compris. Réussis : $($comptes.pass). Ignorés : $($comptes.skip). Échoués : $($comptes.fail)."
    Write-Host $bilan
    Write-Document 'essais.txt' (@($bilan, "Code de sortie de go test : $code.", 'Essais ignorés et raisons :') + $ignores + $echecs)
    if ($code -ne 0 -or $echecs.Count -or !$comptes.pass) {
        throw "Les essais ont échoué ou sont incomplets (code $code). Consultez essais.txt."
    }
}

function Write-ControleFailles {
    $date = [DateTimeOffset]::UtcNow.ToString('u')
    $etat = 'Contrôle non lancé. govulncheck est absent.'
    $texte = ''
    $code = $null
    if (Get-Command govulncheck -CommandType Application -ErrorAction SilentlyContinue) {
        $sortie = & {
            $ErrorActionPreference = 'Continue'
            govulncheck -tags 'noasm purego' ./... 2>&1
        }
        $code = $LASTEXITCODE
        $texte = Get-TextePublic ($sortie -join "`n")
        if ($code -eq 3) { $etat = 'govulncheck signale une faille atteinte.' }
        elseif ($code -eq 0 -and $texte.Trim()) { $etat = 'govulncheck a terminé son analyse des sources Windows.' }
        else {
            $etat = "Contrôle non lancé ou inachevé. govulncheck ne fournit pas de résultat exploitable (code $code)."
            if ($texte -match 'dial tcp|lookup |timeout|connection|fetching|database|vuln\.go\.dev') {
                $etat += ' La base semble inaccessible.'
            }
            elseif ($texte -match 'loading packages|go list|module lookup') {
                $etat += ' Le chargement des paquets a échoué.'
            }
            else { $etat += ' La cause reste inconnue.' }
            $texte = '' # Les erreurs réseau peuvent contenir des adresses locales.
        }
    }
    Write-Document 'failles.txt' @($date, $etat, $texte)
    Write-Host $etat
    if ($code -eq 3) { throw 'Livraison bloquée. Consultez failles.txt.' }
}

Invoke-ControleGo 'dist/version' {
    $exe = "dist/$Programme"
    if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) {
        throw "Le programme $exe est absent. Lancez build.ps1 avant ce contrôle."
    }
    $linux = 'alchidocs-linux-amd64'
    $fichiers = @($Programme)
    if (Test-Path -LiteralPath "dist/$linux" -PathType Leaf) { $fichiers += $linux }
    $empreintes = foreach ($nom in $fichiers) { "$(Get-Empreinte "dist/$nom")  $nom" }
    $infos = go version -m $exe
    if ($LASTEXITCODE -ne 0 -or !($infos -match '^\s*path\s+alchidocs/cmd/alchidocs$') -or
        !($infos -match 'GOOS=windows$')) { throw "Le fichier $Programme ne correspond pas au programme Windows attendu." }

    # Un ancien bilan ne doit pas accompagner des résultats partiels ou une liste de secours.
    foreach ($nom in 'LISEZ-MOI-VERSION.txt', 'composants.cdx.json', 'composants.txt', 'failles.txt', 'essais.txt') {
        $ancien = Join-Path $parent $nom
        if (Test-Path -LiteralPath $ancien -PathType Leaf) { Remove-Item -LiteralPath $ancien }
    }
    Write-Document 'SHA256SUMS' $empreintes
    Write-Host ($empreintes -join "`n")
    Write-Document 'go-version.txt' $infos
    $origine = Write-Composants $exe $infos
    Write-Host $origine
    Write-ControleFailles
    Write-Essais
    foreach ($ligne in $empreintes) {
        $somme, $nom = $ligne -split '  ', 2
        if ((Get-Empreinte "dist/$nom") -ne $somme) { throw "Le fichier $nom a changé pendant les contrôles." }
    }
    Write-Document 'LISEZ-MOI-VERSION.txt' @"
Depuis dist, lancez Get-FileHash -Algorithm SHA256 .\$Programme
Comparez les 64 caractères avec SHA256SUMS et avec l'empreinte obtenue par un autre canal fiable.
Pour Linux, utilisez sha256sum sur le fichier indiqué, s'il est fourni.

go-version.txt décrit le programme Windows et sa compilation. $origine
essais.txt et failles.txt portent sur les sources locales. Un contrôle non lancé ne conclut rien.
Pour comparer, reprenez les mêmes sources, modules, version de Go et options sur Windows 64 bits.
À la racine des sources, lancez pwsh -NoProfile -File ./build.ps1 dans un dossier distinct du programme reçu.
Comparez l'empreinte de dist/alchidocs.exe à celle du fichier reçu. Voir docs/VERSION.md.
"@
    Write-Host 'Le dossier dist/version est prêt.'
}
