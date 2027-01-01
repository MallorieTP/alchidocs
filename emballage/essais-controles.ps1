#Requires -Version 5.1
# Ces essais portent sur des listes, des bilans et un dossier privé. Ils n'installent rien.
function Attendre-Refus([scriptblock]$Action, [string[]]$Motifs) {
    try { & $Action }
    catch {
        foreach ($motif in $Motifs) {
            if (!$_.Exception.Message.Contains($motif)) { throw }
        }
        return
    }
    throw "Le contrôle aurait dû échouer pour le motif suivant : $Motifs."
}

$base = 'AppxManifest.xml','AppxBlockMap.xml','[Content_Types].xml','alchidocs.exe',
    'LICENSE','LICENCES-TIERCES.md','Images/Logo44.png','Images/Logo50.png','Images/Logo150.png'
$ajouts = 'AppxSignature.p7x','AppxMetadata\CodeIntegrity.cat'
Verifier-Liste ($base + $ajouts) $true
Attendre-Refus { Verifier-Liste ($base + $ajouts) $false } 'en trop','AppxSignature.p7x','CodeIntegrity.cat'
Attendre-Refus { Verifier-Liste ($base + $ajouts[0]) $true } 'manquant','CodeIntegrity.cat'
Attendre-Refus { Verifier-Liste ($base + $ajouts + 'autre.txt') $true } 'en trop','autre.txt'
Attendre-Refus { Verifier-Liste ($base + 'autre.txt') $true } 'manquant','AppxSignature.p7x','CodeIntegrity.cat','en trop','autre.txt'
Attendre-Refus { Verifier-Liste ($base + 'LICENSE') $false } 'en trop','LICENSE'

$bon = '{"made":[{"pages":1}],"skipped":[],"warnings":[]}'
Verifier-Relecture $bon
foreach ($mauvais in $bon.Replace(':1',':2'), $bon.Replace('"warnings":[]','"warnings":["avis"]'),
    $bon.Replace('"skipped":[]','"skipped":[{}]'), $bon.Replace('[]','null'),
    $bon.Replace('{"pages":1}',''), $bon.Replace('{"pages":1}','{"pages":1},{"pages":1}')) {
    Attendre-Refus { Verifier-Relecture $mauvais } 'relecture'
}

$page = '<</Type/XObject/Subtype/Image/Width 150/Height 150>>'
Verifier-Image ([Text.Encoding]::ASCII.GetBytes($page))
foreach ($mauvais in '<</Type/Page>>', $page.Replace('Width 150','Width 15'), ($page + $page)) {
    Attendre-Refus { Verifier-Image ([Text.Encoding]::ASCII.GetBytes($mauvais)) } "l'image attendue"
}

$entree = Join-Path $travail 'Essai école'
foreach ($dossier in 'Traités','Erreurs','PDF') {
    [void][IO.Directory]::CreateDirectory("$entree\$dossier")
}
foreach ($nom in 'plan.png','Traités\plan.png','Erreurs\plan.png','PDF\plan.pdf','PDF\plan-suite.pdf') {
    [IO.File]::WriteAllText("$entree\$nom", 'essai')
}
Attendre-Refus { Nettoyer-Documents $entree 'plan' } 'plan-suite.pdf'
$reste = @(Get-ChildItem -LiteralPath $entree -File -Force -Recurse)
if ($reste.Count -ne 1 -or $reste[0].Name -cne 'plan-suite.pdf') { throw "Le nettoyage a touché les mauvais fichiers." }
[IO.File]::Delete("$entree\PDF\plan-suite.pdf")
Nettoyer-Documents $entree 'plan'
if (Test-Path -LiteralPath $entree) { throw "Le dossier vide subsiste." }
Write-Host "Les contrôles de la liste, de la relecture et du nettoyage ont réussi."
