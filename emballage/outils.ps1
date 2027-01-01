#Requires -Version 5.1
# Fonctions communes à l'emballage et à l'essai.
function Trouver-OutilSdk([string]$Nom, [string]$DossierSdk) {
    if ($DossierSdk) {
        $chemins = @(Join-Path $DossierSdk $Nom)
    } else {
        $bin = Join-Path ${env:ProgramFiles(x86)} 'Windows Kits\10\bin'
        $chemins = Get-ChildItem -LiteralPath $bin -Directory -ErrorAction SilentlyContinue |
            Where-Object { $_.Name -as [version] } |
            Sort-Object { [version]$_.Name } -Descending |
            ForEach-Object { Join-Path $_.FullName "x64\$Nom" }
    }
    foreach ($chemin in $chemins) {
        if (Test-Path -LiteralPath $chemin -PathType Leaf) { return (Get-Item -LiteralPath $chemin).FullName }
    }
    throw "Outil introuvable : $Nom. Installer le SDK Windows ou préciser -DossierSdk (dossier x64)."
}

function Nouveau-DossierPrive([string]$Parent) {
    # Poser les droits dès la création, avant de préparer le contenu.
    $chemin = Join-Path $Parent ("alchidocs-" + [guid]::NewGuid().ToString('N'))
    $droits = [Security.AccessControl.DirectorySecurity]::new()
    $droits.SetAccessRuleProtection($true, $false)
    $compte = [Security.Principal.WindowsIdentity]::GetCurrent().User
    $droits.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new(
        $compte, 'FullControl', 'ContainerInherit,ObjectInherit', 'None', 'Allow'))
    $dossier = [IO.DirectoryInfo]::new($chemin)
    if ($PSVersionTable.PSVersion.Major -ge 7) {
        [IO.FileSystemAclExtensions]::Create($dossier, $droits)
    } else {
        $dossier.Create($droits)
    }
    try {
        $acl = Get-Acl -LiteralPath $chemin
        $regles = $acl.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier])
        if (!$acl.AreAccessRulesProtected -or $regles.Count -ne 1 -or $regles[0].IdentityReference -ne $compte) {
            throw "Dossier temporaire non privé. Utiliser un dossier local sur NTFS."
        }
    } catch {
        [IO.Directory]::Delete($chemin)
        throw
    }
    return $chemin
}

function Effacer-DossierPrive([string]$Chemin, [string]$Parent) {
    $reel = (Get-Item -LiteralPath $Chemin).FullName
    if ([IO.Path]::GetDirectoryName($reel) -ne $Parent -or
        [IO.Path]::GetFileName($reel) -notmatch '^alchidocs-[a-f0-9]{32}$') {
        throw "Nettoyage refusé hors du dossier temporaire attendu : $reel"
    }
    Remove-Item -LiteralPath $reel -Recurse -Force -ErrorAction Stop
}
