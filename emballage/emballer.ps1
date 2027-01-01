#Requires -Version 5.1
using namespace System.Security.Cryptography.X509Certificates

[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Executable,
    [Parameter(Mandatory)][string]$Version,
    [Parameter(Mandatory, ParameterSetName='Essai')][switch]$SansSignature,
    [Parameter(Mandatory, ParameterSetName='Magasin')][string]$Empreinte,
    [Parameter(ParameterSetName='Magasin')][switch]$Machine,
    [Parameter(Mandatory, ParameterSetName='Externe')][string]$Editeur,
    [Parameter(ParameterSetName='Magasin')][uri]$Horodatage,
    [string]$Sortie,
    [string]$DossierSdk
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\outils.ps1"

function Lire-CertificatMagasin {
    $id = $Empreinte -replace '\s', ''
    if ($id -notmatch '^[0-9a-f]{40}$') { throw "Empreinte de certificat incorrecte (40 chiffres hexadécimaux attendus)." }
    $lieu = if ($Machine) { 'LocalMachine' } else { 'CurrentUser' }
    $magasin = [X509Store]::new('My', [StoreLocation]$lieu)
    try {
        $magasin.Open([OpenFlags]'ReadOnly,OpenExistingOnly')
        $trouves = $magasin.Certificates.Find([X509FindType]::FindByThumbprint, $id, $false)
        if ($trouves.Count -ne 1) { throw "Il faut un seul certificat correspondant dans $lieu\My." }
        return $trouves[0]
    } finally { $magasin.Dispose() }
}

function Verifier-Contenu([string]$Paquet, [bool]$Signe) {
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [IO.Compression.ZipFile]::OpenRead($Paquet)
    try {
        $manifest = $archive.GetEntry('AppxManifest.xml').Open()
        $identite = [xml]::new()
        try { $identite.Load($manifest) } finally { $manifest.Dispose() }
        if ($identite.Package.Identity.Publisher -cne $Editeur) { throw "Le champ Publisher a changé pendant l'emballage." }
        $signature = $archive.GetEntry('AppxSignature.p7x')
        if (($null -ne $signature -and $signature.Length -gt 4) -ne $Signe) { throw "Signature MSIX absente ou inattendue." }
        $flux = $archive.GetEntry('alchidocs.exe').Open()
        try { return (Get-FileHash -InputStream $flux -Algorithm SHA256).Hash }
        finally { $flux.Dispose() }
    } finally { $archive.Dispose() }
}

if ($Version -cnotmatch '^[1-9][0-9]{0,4}(\.(0|[1-9][0-9]{0,4})){3}\z' -or
    ($Version.Split('.') | Where-Object { [int]$_ -gt 65535 })) {
    throw "Version incorrecte. Donner quatre nombres de 0 à 65535 sans zéro superflu, le premier supérieur à zéro (exemple 1.0.3.0)."
}
if ($Horodatage -and (!$Horodatage.IsAbsoluteUri -or $Horodatage.Scheme -notin 'http','https' -or $Horodatage.UserInfo)) {
    throw "Donner une adresse HTTP ou HTTPS d'horodatage sans identifiants."
}
if (!$Sortie) { $Sortie = "Alchidocs-$Version-x64.msix" }
$destination = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Sortie)
$parent = [IO.Path]::GetDirectoryName($destination)
if ([IO.Path]::GetExtension($destination) -ne '.msix' -or ![IO.Directory]::Exists($parent)) {
    throw "Indiquer un fichier .msix dans un dossier existant."
}
if (Test-Path -LiteralPath $destination) { throw "La sortie existe déjà : $destination" }
if (!(Test-Path -LiteralPath $Executable -PathType Leaf)) { throw "Exécutable introuvable : $Executable" }
$source = (Get-Item -LiteralPath $Executable).FullName
$makeappx = Trouver-OutilSdk 'makeappx.exe' $DossierSdk
$signer = $PSCmdlet.ParameterSetName -eq 'Magasin'
$certificat = $null
$temporaire = $null
try {
    if ($PSCmdlet.ParameterSetName -eq 'Essai') {
        if (!$SansSignature) { throw "Confirmez l'essai avec -SansSignature." }
        $Editeur = 'CN=Alchidocs, OID.2.25.311729368913984317654407730594956997722=1'
        $affichage = 'Essai sans signature'
    } else {
        if ($signer) {
            $certificat = Lire-CertificatMagasin
            $Editeur = $certificat.Subject
            $signtool = Trouver-OutilSdk 'signtool.exe' $DossierSdk
        }
        if ([string]::IsNullOrWhiteSpace($Editeur) -or $Editeur.Length -gt 8192 -or
            $Editeur -match '[\x00-\x1f]|2\.25\.311729368913984317654407730594956997722\s*=') {
            throw "Le sujet de l'éditeur est inutilisable pour le champ Publisher."
        }
        $affichage = $Editeur
        if ($signer) { $affichage = $certificat.GetNameInfo([X509NameType]::SimpleName, $false) }
        if (!$affichage) { $affichage = 'Alchidocs' }
    }

    $temporaire = Nouveau-DossierPrive $parent
    $contenu = Join-Path $temporaire 'contenu'
    $images = Join-Path $contenu 'Images'
    [void][IO.Directory]::CreateDirectory($images)
    $paquet = Join-Path $temporaire 'Alchidocs.msix'
    $attendu = (Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash
    $copie = Join-Path $contenu 'alchidocs.exe'
    [IO.File]::Copy($source, $copie)
    # Contrôler l'en-tête PE du fichier réellement placé dans le paquet.
    $pe = [IO.BinaryReader]::new([IO.File]::OpenRead($copie))
    try {
        $message = "Le fichier fourni doit être un exécutable Windows x64."
        if ($pe.BaseStream.Length -lt 64 -or $pe.ReadUInt16() -ne 0x5A4D) { throw $message }
        $pe.BaseStream.Position = 60
        $pe.BaseStream.Position = $pe.ReadUInt32()
        if ($pe.BaseStream.Position + 6 -gt $pe.BaseStream.Length -or
            $pe.ReadUInt32() -ne 0x4550 -or $pe.ReadUInt16() -ne 0x8664) { throw $message }

        # Go 1.27 place la première ligne juste après le marqueur de module.
        # Lire par blocs avec recouvrement, sans exécuter le fichier fourni.
        $octets = [Text.Encoding]::GetEncoding(28591)
        $marque = $octets.GetString([byte[]](
            0x30,0x77,0xaf,0x0c,0x92,0x74,0x08,0x02,0x41,0xe1,0xc1,0x07,0xe6,0xd6,0x18,0xe6))
        $ligne = $marque + "path`talchidocs/cmd/alchidocs`n"
        while (!$octets.GetString($pe.ReadBytes(65536)).Contains($ligne)) {
            if ($pe.BaseStream.Position -eq $pe.BaseStream.Length) {
                throw "Le fichier ne porte pas la ligne de compilation du programme Alchidocs (alchidocs/cmd/alchidocs)."
            }
            $pe.BaseStream.Position -= $ligne.Length - 1
        }
    } finally { $pe.Dispose() }
    foreach ($taille in 44, 50, 150) {
        [IO.File]::Copy("$PSScriptRoot\Images\Logo$taille.png", "$images\Logo$taille.png")
    }
    foreach ($nom in 'LICENSE','LICENCES-TIERCES.md') {
        [IO.File]::Copy("$PSScriptRoot\..\$nom", "$contenu\$nom")
    }
    $xml = [xml](Get-Content -LiteralPath "$PSScriptRoot\AppxManifest.modele.xml" -Raw -Encoding UTF8)
    $xml.Package.Identity.SetAttribute('Publisher', $Editeur)
    $xml.Package.Identity.SetAttribute('Version', $Version)
    $xml.Package.Properties.PublisherDisplayName = $affichage
    $xml.Save("$contenu\AppxManifest.xml")
    & $makeappx pack /no /h SHA256 /d $contenu /p $paquet | Out-Host
    if ($LASTEXITCODE -ne 0) { throw "Échec de MakeAppx. Vérifier le manifeste, notamment le sujet du certificat (Publisher), et les fichiers." }

    if ($signer) {
        if ((Verifier-Contenu $paquet $false) -ne $attendu) { throw "L'exécutable à signer diffère de la source." }
        Write-Host "Avant signature, Publisher et exécutable conformes."
        $options = @('sign','/fd','SHA256')
        if ($Horodatage) { $options += @('/tr',$Horodatage.AbsoluteUri,'/td','SHA256') }
        if ($Machine) { $options += '/sm' }
        $options += @('/s','My','/sha1',$certificat.Thumbprint)
        & $signtool @options $paquet | Out-Host
        if ($LASTEXITCODE -ne 0) {
            throw "SignTool a échoué (code $LASTEXITCODE). Vérifiez la validité, l'usage et les droits du certificat."
        }
    }

    $interne = Verifier-Contenu $paquet $signer
    if ($interne -ne $attendu) { throw "L'exécutable du paquet diffère de la source." }
    $empreintePaquet = (Get-FileHash -LiteralPath $paquet -Algorithm SHA256).Hash
    # Même volume, publication seulement après succès, sans remplacement même en cas de concurrence.
    try { [IO.File]::Move($paquet, $destination) }
    catch {
        if (Test-Path -LiteralPath $destination) { throw "La sortie existe déjà : $destination" }
        throw
    }
    Write-Host "SHA-256 alchidocs.exe : $interne"
    Write-Host "SHA-256 MSIX : $empreintePaquet"
    if ($signer) { Write-Host "Le paquet a été signé." }
    elseif ($SansSignature) { Write-Host "Ce paquet non signé est réservé aux essais." }
    else { Write-Host "Votre outil doit encore signer ce paquet." }
    Write-Host "Paquet créé : $destination"
} finally {
    if ($certificat) { $certificat.Dispose() }
    if ($temporaire) { Effacer-DossierPrive $temporaire $parent }
}
