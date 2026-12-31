# Les deux contrôles portent sur le programme Windows de build.ps1.
function Invoke-ControleGo([string]$Dossier, [scriptblock]$Action) {
    $avant = @{}
    $travail = $null
    $encodage = [Console]::OutputEncoding
    $PSNativeCommandUseErrorActionPreference = $false
    Push-Location -LiteralPath (Join-Path $PSScriptRoot '../..')
    try {
        if (-not (Get-Command go -CommandType Application -ErrorAction SilentlyContinue)) {
            throw 'Go est introuvable dans le PATH.'
        }
        foreach ($chemin in 'dist', $Dossier) {
            if ((Test-Path -LiteralPath $chemin) -and
                ((Get-Item -LiteralPath $chemin).Attributes -band [IO.FileAttributes]::ReparsePoint)) {
                throw "Le dossier $chemin est un lien. Utilisez un dossier local."
            }
        }
        $parent = [IO.Path]::GetFullPath((Join-Path $PWD.Path $Dossier))
        # Le chemin d'une prise locale Windows doit rester court (essai TestPrise).
        $nouveau = Join-Path $parent ('.' + [IO.Path]::GetRandomFileName().Substring(0, 7))
        $travail = (New-Item -ItemType Directory -Path $nouveau -ErrorAction Stop).FullName
        $options = @{
            GOOS = 'windows'; GOARCH = 'amd64'; CGO_ENABLED = '0'
            GOFLAGS = '-mod=readonly'; GOTOOLCHAIN = 'local'; GOWORK = 'off'
            GOPROXY = 'off'; GONOPROXY = 'none'; GOTELEMETRY = 'off'
            GOCACHE = (Join-Path $travail 'cache')
            TMP = $travail; TEMP = $travail; GOTMPDIR = $travail
        }
        foreach ($nom in $options.Keys) {
            $avant[$nom] = [Environment]::GetEnvironmentVariable($nom)
            [Environment]::SetEnvironmentVariable($nom, $options[$nom])
        }
        [Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
        & $Action
    }
    finally {
        [Console]::OutputEncoding = $encodage
        foreach ($nom in $avant.Keys) {
            [Environment]::SetEnvironmentVariable($nom, $avant[$nom])
        }
        Pop-Location
        if ($travail -and (Test-Path -LiteralPath $travail)) {
            Remove-Item -LiteralPath $travail -Recurse -Force
        }
    }
}

function Get-Empreinte([string]$Fichier) {
    (Get-FileHash -LiteralPath $Fichier -Algorithm SHA256).Hash.ToLowerInvariant()
}
