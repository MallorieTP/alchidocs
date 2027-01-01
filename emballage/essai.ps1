#Requires -Version 5.1

[CmdletBinding()]
param([string]$Executable, [string]$DossierSdk, [switch]$Complet, [switch]$MachineJetable, [switch]$SansOcr)
$ErrorActionPreference = 'Stop'
if ($Complet -and $env:GITHUB_ACTIONS -cne 'true' -and !$MachineJetable) {
    throw "L'essai complet exige une machine jetable. Confirmez avec -MachineJetable."
}
if ($Complet -and $PSVersionTable.PSVersion.Major -ge 7) {
    # Les commandes Appx et l'automatisation de la fenêtre utilisent Windows PowerShell.
    $arguments = @('-NoProfile','-NonInteractive','-File',$PSCommandPath,'-Complet')
    if ($MachineJetable) { $arguments += '-MachineJetable' }
    if ($SansOcr) { $arguments += '-SansOcr' }
    if ($Executable) { $arguments += @('-Executable',(Get-Item -LiteralPath $Executable).FullName) }
    if ($DossierSdk) { $arguments += @('-DossierSdk',(Get-Item -LiteralPath $DossierSdk).FullName) }
    & "$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe" @arguments
    if ($LASTEXITCODE -ne 0) { throw "L'essai complet sous Windows PowerShell a échoué." }
    return
}
. "$PSScriptRoot\outils.ps1"
$emballer = Join-Path $PSScriptRoot 'emballer.ps1'
$racine = Split-Path $PSScriptRoot -Parent
$makeappx = Trouver-OutilSdk 'makeappx.exe' $DossierSdk

function Compiler-Essai {
    # Reprendre la version et la commande Windows de build.ps1, sans lancer ses autres étapes.
    $ligne = Select-String -LiteralPath "$racine\build.ps1" -Pattern "^\`$version\s*=\s*'([^']+)'" -Encoding UTF8
    if (!$ligne) { throw "Version du programme introuvable dans build.ps1." }
    $numero = $ligne.Matches[0].Groups[1].Value
    $variables = @{
        CGO_ENABLED='0'; GOOS='windows'; GOARCH='amd64'; GOFLAGS='-mod=readonly'
        GOTOOLCHAIN='local'; GOPROXY='off'; GOSUMDB='off'; GOTMPDIR=$travail
    }
    if (!$env:GOCACHE) { $variables.GOCACHE = Join-Path $travail 'cache' }
    $avant = @{}
    Push-Location -LiteralPath $racine
    try {
        foreach ($nom in $variables.Keys) {
            $avant[$nom] = [Environment]::GetEnvironmentVariable($nom)
            [Environment]::SetEnvironmentVariable($nom, $variables[$nom])
        }
        go build -p 1 -buildvcs=false -tags 'noasm purego' -trimpath -ldflags "-s -w -buildid= -H=windowsgui -X alchidocs/internal/cli.Version=$numero" -o $Executable ./cmd/alchidocs
        if ($LASTEXITCODE -ne 0) { throw "Compilation impossible. Vérifier Go et son cache de dépendances hors ligne." }
        go build -C bureau -p 1 -buildvcs=false -tags 'noasm purego' -trimpath -ldflags '-s -w' -o $renomme .
        if ($LASTEXITCODE -ne 0) { throw "La compilation du programme expérimental a échoué." }
    } finally {
        foreach ($nom in $avant.Keys) { [Environment]::SetEnvironmentVariable($nom, $avant[$nom]) }
        Pop-Location
    }
}

function Verifier-Refus([hashtable]$Options, [string]$Motif) {
    $message = $null
    try { & $emballer @Options }
    catch { $message = $_.Exception.Message }
    if ($message -notlike "*$Motif*") { throw "Refus attendu « $Motif », message obtenu « $message »." }
    if (Test-Path -LiteralPath $inattendu) { throw "Un paquet a été laissé malgré le refus." }
    Verifier-Nettoyage
    Write-Host "Refus confirmé : $Motif"
}

function Verifier-Liste([string[]]$Noms, [bool]$Signe) {
    $attendus = 'AppxManifest.xml','AppxBlockMap.xml','[Content_Types].xml','alchidocs.exe',
        'LICENSE','LICENCES-TIERCES.md','Images/Logo44.png','Images/Logo50.png','Images/Logo150.png'
    if ($Signe) { $attendus += 'AppxSignature.p7x','AppxMetadata/CodeIntegrity.cat' }
    $ecarts = foreach ($ecart in Compare-Object $attendus ($Noms -replace '\\','/') -CaseSensitive) {
        if ($ecart.SideIndicator -eq '=>') { "Fichier en trop : $($ecart.InputObject)." }
        else { "Fichier manquant : $($ecart.InputObject)." }
    }
    if ($ecarts) { throw ($ecarts -join ' ') }
}

function Verifier-Relecture([string]$Texte) {
    $bilan = ConvertFrom-Json -InputObject $Texte
    if ($bilan -is [array]) { throw "Le bilan de relecture doit être un objet JSON." }
    if ($bilan.made -isnot [array] -or $bilan.made.Count -ne 1 -or $bilan.made[0].pages -ne 1 -or
        $bilan.skipped -isnot [array] -or $bilan.skipped.Count -or
        $bilan.warnings -isnot [array] -or $bilan.warnings.Count) {
        throw "La relecture doit produire un seul document d'une page sans refus ni avertissement. Bilan reçu : $Texte"
    }
}

# La page doit porter le logo de 150 pixels de côté, et lui seul.
function Verifier-Image([byte[]]$Pdf) {
    $texte = [Text.Encoding]::GetEncoding(28591).GetString($Pdf)
    if ([regex]::Matches($texte, '/Subtype ?/Image\b').Count -ne 1 -or
        $texte -cnotmatch '/Width 150\b' -or $texte -cnotmatch '/Height 150\b') {
        throw "Le PDF ne contient pas l'image attendue."
    }
}

function Nettoyer-Documents([string]$Entree, [string]$Nom) {
    if (!(Test-Path -LiteralPath $Entree)) { return }
    if ((Get-Item -LiteralPath $Entree -Force).Attributes -band [IO.FileAttributes]::ReparsePoint) {
        throw "Le dossier d'entrée est un lien. Il est conservé : $Entree."
    }
    $inattendus = @()
    foreach ($sous in 'Traités','Erreurs','PDF','') {
        $dir = if ($sous) { Join-Path $Entree $sous } else { $Entree }
        if (!(Test-Path -LiteralPath $dir)) { continue }
        $item = Get-Item -LiteralPath $dir -Force
        if (!$item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            $inattendus += $dir
            continue
        }
        $attendu = if ($sous -eq 'PDF') { "$Nom.pdf" } else { "$Nom.png" }
        foreach ($f in Get-ChildItem -LiteralPath $dir -Force) {
            if ($Nom -and $f.Name -ceq $attendu -and !$f.PSIsContainer -and
                !($f.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
                [IO.File]::Delete($f.FullName)
            } else {
                $inattendus += $f.FullName
            }
        }
        if (!(Get-ChildItem -LiteralPath $dir -Force)) { [IO.Directory]::Delete($dir) }
    }
    if ($inattendus) { throw "Éléments inattendus conservés : $($inattendus -join ', ')." }
}

function Verifier-Paquet([string]$Chemin, [string]$Sujet, [bool]$Signe) {
    Write-Host "Vérification de la liste des fichiers de $Chemin."
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [IO.Compression.ZipFile]::OpenRead($Chemin)
    try {
        Verifier-Liste @($archive.Entries | ForEach-Object { $_.FullName }) $Signe
        if ($Signe -and $archive.GetEntry('AppxSignature.p7x').Length -le 4) {
            throw "La signature du paquet est trop courte."
        }
    } finally { $archive.Dispose() }
    Write-Host "Déballage et comparaison du programme, des licences et du manifeste."
    $deplie = Join-Path $travail ([IO.Path]::GetFileNameWithoutExtension($Chemin))
    & $makeappx unpack /no /p $Chemin /d $deplie | Out-Host
    if ($LASTEXITCODE -ne 0) { throw "MakeAppx a échoué au déballage (code $LASTEXITCODE)." }
    & "$env:SystemRoot\System32\fc.exe" /b $Executable "$deplie\alchidocs.exe" | Out-Null
    if ($LASTEXITCODE -eq 1) { throw "Le programme déballé diffère du fichier de départ." }
    if ($LASTEXITCODE -ne 0) { throw "La comparaison a échoué (code $LASTEXITCODE)." }
    $xml = [xml](Get-Content -LiteralPath "$deplie\AppxManifest.xml" -Raw -Encoding UTF8)
    $id = $xml.Package.Identity
    if ($id.Publisher -cne $Sujet -or $id.Version -ne $version -or
        $id.Name -cne 'Alchidocs' -or $id.ProcessorArchitecture -ne 'x64') {
        throw "Identité du paquet incorrecte."
    }
    $app = $xml.Package.Applications.Application
    $capacites = $xml.Package.Capabilities
    if ($capacites.ChildNodes.Count -ne 1 -or $capacites.Capability.Name -cne 'runFullTrust' -or
        $xml.Package.Applications.ChildNodes.Count -ne 1 -or $xml.Package.Extensions -or
        $app.Extensions.ChildNodes.Count -ne 1 -or $app.Extensions.Extension.Category -cne 'windows.appExecutionAlias' -or
        $app.Extensions.Extension.AppExecutionAlias.ChildNodes.Count -ne 1) {
        throw "Les capacités ou les extensions du paquet sont incorrectes."
    }
    foreach ($nom in 'LICENSE','LICENCES-TIERCES.md') {
        if ((Get-FileHash -LiteralPath "$deplie\$nom").Hash -ne (Get-FileHash -LiteralPath "$racine\$nom").Hash) {
            throw "La licence $nom a changé."
        }
    }
    if ($app.Extensions.Extension.AppExecutionAlias.ExecutionAlias.Alias -cne 'alchidocs.exe' -or
        $app.Extensions.Extension.Executable -cne 'alchidocs.exe' -or
        $app.Extensions.Extension.EntryPoint -cne 'Windows.FullTrustApplication' -or
        $app.Executable -cne 'alchidocs.exe' -or $app.EntryPoint -cne 'Windows.FullTrustApplication') {
        throw "Exécutable, type d'application ou alias incorrect."
    }
    Write-Host "Conforme : exécutable identique octet par octet, identité, alias, signature présente = $Signe."
}

function Verifier-Nettoyage {
    if (Get-ChildItem -LiteralPath $travail -Directory -Filter 'alchidocs-*' -Force) {
        throw "Un dossier temporaire de fabrication subsiste."
    }
}
$travail = Nouveau-DossierPrive $PSScriptRoot
try {
    Write-Host "Contrôle des cas limites sans installation."
    & "$PSScriptRoot\essais-controles.ps1"
    $renomme = $null
    if (!$Executable) {
        Write-Host "Compilation des deux programmes pour les essais."
        $Executable = Join-Path $travail 'alchidocs.exe'
        $renomme = Join-Path $travail 'autre\alchidocs.exe'
        Compiler-Essai
    } else {
        $Executable = (Get-Item -LiteralPath $Executable).FullName
    }
    $version = '1.0.3.0'
    $nonSigne = Join-Path $travail 'sans signature.msix'
    $externe = Join-Path $travail 'à signer.msix'
    $inattendu = Join-Path $travail 'inattendu.msix'
    $commun = @{ Executable=$Executable; Version=$version; DossierSdk=$DossierSdk }
    Write-Host "Fabrication du paquet sans signature."
    & $emballer @commun -Sortie $nonSigne -SansSignature
    Verifier-Paquet $nonSigne 'CN=Alchidocs, OID.2.25.311729368913984317654407730594956997722=1' $false

    Verifier-Nettoyage
    $sujet = 'CN=École & Atelier'
    Write-Host "Fabrication du paquet à signer séparément."
    & $emballer @commun -Sortie $externe -Editeur $sujet
    Verifier-Paquet $externe $sujet $false
    Verifier-Nettoyage

    Write-Host "Vérification des refus et de la conservation des sorties existantes."
    $initial = (Get-FileHash -LiteralPath $nonSigne).Hash
    $options = $commun.Clone()
    $options.SansSignature = $true
    $options.Sortie = $nonSigne
    Verifier-Refus $options 'existe déjà'
    if ((Get-FileHash -LiteralPath $nonSigne).Hash -ne $initial) { throw "Sortie existante modifiée." }
    $options.Sortie = $inattendu
    foreach ($mauvaise in '1.2.3','1.2.x.4','1.65536.0.0','0.1.0.0') {
        $options.Version = $mauvaise
        Verifier-Refus $options 'quatre nombres'
    }
    $options.Version = $version
    $options.DossierSdk = $travail
    Verifier-Refus $options 'makeappx.exe'

    $options = $commun.Clone()
    $options.Sortie = $inattendu
    $options.Editeur = '   '
    Verifier-Refus $options 'sujet'
    $options.Editeur = 'CN=Essai, OID.2.25.311729368913984317654407730594956997722=1'
    Verifier-Refus $options 'sujet'
    $options.Editeur = $sujet
    $options.Executable = "$travail\absent.exe"
    Verifier-Refus $options 'introuvable'
    $options.Executable = "$racine\LICENSE"
    Verifier-Refus $options 'exécutable Windows x64'
    foreach ($autre in @($renomme, "$env:SystemRoot\System32\fc.exe")) {
        if ($autre) {
            Write-Host "Contrôle du refus de $autre."
            $options.Executable = $autre
            Verifier-Refus $options 'programme Alchidocs'
        }
    }
    $options = $commun.Clone()
    $options.Sortie = $inattendu
    $options.Empreinte = '123'
    Verifier-Refus $options 'Empreinte de certificat incorrecte'
    $options.Horodatage = 'relatif'
    Verifier-Refus $options 'adresse HTTP'
    if ($Complet) {
        . "$PSScriptRoot\complet.ps1"
        Tester-Installation
    }
} finally {
    Write-Host "Suppression du dossier privé de fabrication."
    Effacer-DossierPrive $travail $PSScriptRoot
    if (Test-Path -LiteralPath $travail) { throw "Le dossier d'essai subsiste." }
}
Write-Host "L'essai et le nettoyage ont réussi."
