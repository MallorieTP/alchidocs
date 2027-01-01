#Requires -Version 5.1
# Dessin au pixel, sans police, ressource externe ou mise à l'échelle par Windows.
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
$dossier = Join-Path $PSScriptRoot 'Images'
[void][IO.Directory]::CreateDirectory($dossier)
$fond = [Drawing.Color]::FromArgb(26, 54, 75)
$pli = [Drawing.Color]::FromArgb(129, 210, 199)
foreach ($taille in 44, 50, 150) {
    $image = [Drawing.Bitmap]::new($taille, $taille)
    try {
        for ($y = 0; $y -lt $taille; $y++) {
            for ($x = 0; $x -lt $taille; $x++) {
                $u = ($x + 0.5) * 44 / $taille
                $v = ($y + 0.5) * 44 / $taille
                $couleur = $fond
                if ($u -ge 11 -and $u -lt 33 -and $v -ge 6 -and $v -lt 38 -and $u - $v -lt 19) {
                    $couleur = [Drawing.Color]::White
                    if ($u -ge 25 -and $v -lt 14) { $couleur = $pli }
                    if ($u -ge 15 -and $u -lt 29 -and $v -ge 19 -and $v -lt 32 -and ($v - 19) % 5 -lt 2) {
                        $couleur = $fond
                    }
                }
                $image.SetPixel($x, $y, $couleur)
            }
        }
        $image.Save((Join-Path $dossier "Logo$taille.png"), [Drawing.Imaging.ImageFormat]::Png)
    } finally { $image.Dispose() }
}
