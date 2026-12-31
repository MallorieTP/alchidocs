#Requires -Version 7
# Recette hors ligne. À exécuter dans le dossier dédié, sans autre compilation en cours.
$ErrorActionPreference = 'Stop'
$dist = Join-Path $PSScriptRoot 'dist'
$build = Join-Path $PSScriptRoot 'build.ps1'

function Get-PackageInventory {
    if (Test-Path -LiteralPath $dist) {
        foreach ($dir in Get-ChildItem -LiteralPath $dist -Directory -Force | Sort-Object Name) {
            if ($dir.Name -notmatch '^[a-f0-9]{64}$') { continue }
            foreach ($file in Get-ChildItem -LiteralPath $dir.FullName -Force | Sort-Object Name) {
                if ($file.PSIsContainer) { throw 'Sous-dossier inattendu dans un paquet.' }
                "$($dir.Name)/$($file.Name) $((Get-FileHash -LiteralPath $file.FullName).Hash)"
            }
        }
    }
}

# Après les essais du vrai binaire, simuler un échec au moment de joindre
# les licences. La fonction de test ne survit pas à cet appel.
function Test-InterruptedPackage {
    function Copy-Item { throw 'Interruption simulée avant les licences' }
    try { & $build }
    catch {
        if ($_.Exception.Message -ne 'Interruption simulée avant les licences') { throw }
        return
    }
    throw "L'interruption prévue n'a pas eu lieu."
}

if (Get-ChildItem -LiteralPath $PSScriptRoot -Filter '.qualification-*' -Force) {
    throw 'Préparation déjà en cours ou résiduelle.'
}
$before = @(Get-PackageInventory)
if (!$before.Count) { throw 'Un paquet antérieur est nécessaire pour cet essai.' }
Test-InterruptedPackage
if ((Compare-Object $before @(Get-PackageInventory)) -or
    (Get-ChildItem -LiteralPath $PSScriptRoot -Filter '.qualification-*' -Force)) {
    throw 'Ancien paquet modifié ou préparation résiduelle après interruption.'
}
Write-Host 'Interruption vérifiée. Tous les paquets antérieurs sont intacts.'
& $build
$after = @(Get-PackageInventory)
if (Compare-Object $before $after | Where-Object SideIndicator -eq '<=') {
    throw 'Un fichier antérieur a changé.'
}
Write-Host 'Paquets antérieurs conservés après qualification.'
