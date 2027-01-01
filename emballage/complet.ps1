#Requires -Version 5.1
using namespace System.Windows.Automation

# Fonctions chargées seulement par l'essai complet, sous Windows PowerShell.
function Alias-Present {
    # Lire le nom de l'alias sans ouvrir la cible de ce point d'analyse.
    $dossier = [IO.Path]::GetDirectoryName($aliasExe)
    return [IO.Directory]::Exists($dossier) -and
        [IO.Directory]::GetFiles($dossier, 'alchidocs.exe').Length -gt 0
}

function Lire-Message($Fenetre) {
    $texte = [PropertyCondition]::new([AutomationElement]::ControlTypeProperty, [ControlType]::Text)
    return ($Fenetre.FindAll([TreeScope]::Descendants, $texte) | ForEach-Object { $_.Current.Name }) -join ' '
}

function Attendre-Fenetre($Processus, [string]$Classe) {
    Write-Host "Attente de la fenêtre $Classe du processus $($Processus.Id)."
    $fin = [DateTime]::UtcNow.AddSeconds(60)
    $condition = [PropertyCondition]::new([AutomationElement]::ProcessIdProperty, $Processus.Id)
    do {
        if ($Processus.HasExited) { throw "Le programme a quitté avant la fenêtre $Classe (code $($Processus.ExitCode))." }
        foreach ($fenetre in [AutomationElement]::RootElement.FindAll([TreeScope]::Children, $condition)) {
            try {
                $etat = $fenetre.Current
                if ($etat.IsOffscreen) { continue }
                if ($etat.ClassName -eq $Classe) { return $fenetre }
                if ($etat.ClassName -eq '#32770') { throw "Message inattendu : $(Lire-Message $fenetre)" }
            } catch [ElementNotAvailableException] {
                # La fenêtre de progression peut se fermer pendant la lecture.
                continue
            }
        }
        Start-Sleep -Milliseconds 200
    } while ([DateTime]::UtcNow -lt $fin)
    throw "La fenêtre $Classe n'est pas apparue."
}

# Plusieurs numéros : le bouton OK d'un message porte 1 ou 2 selon Windows.
function Trouver-Controle($Fenetre, [string[]]$Numeros) {
    $fin = [DateTime]::UtcNow.AddSeconds(10)
    do {
        foreach ($numero in $Numeros) {
            $condition = [PropertyCondition]::new([AutomationElement]::AutomationIdProperty, $numero)
            $controle = $Fenetre.FindFirst([TreeScope]::Descendants, $condition)
            if ($controle) { return $controle }
        }
        Start-Sleep -Milliseconds 100
    } while ([DateTime]::UtcNow -lt $fin)
    throw "Le contrôle $($Numeros -join ' ou ') est introuvable dans la fenêtre $($Fenetre.Current.ClassName)."
}

function Lancer-Alias([string]$Arguments, [switch]$PremiereOuverture, [switch]$OcrAbsent) {
    # Sans l'OCR français de Windows, le diagnostic et la conversion avertissent par le code 1.
    Write-Host "Lancement de l'alias $aliasExe $Arguments."
    # Utiliser CreateProcess avec le chemin absolu de l'alias et deux flux redirigés.
    $info = [Diagnostics.ProcessStartInfo]::new($aliasExe, $Arguments)
    $info.UseShellExecute = $false
    $info.WorkingDirectory = $travail
    $info.RedirectStandardOutput = $info.RedirectStandardError = $true
    $info.StandardOutputEncoding = $info.StandardErrorEncoding = [Text.Encoding]::UTF8
    $message = ''
    $processus = [Diagnostics.Process]::Start($info)
    try {
        $sortie = $processus.StandardOutput.ReadToEndAsync()
        $erreur = $processus.StandardError.ReadToEndAsync()
        if ($PremiereOuverture) {
            $formulaire = Attendre-Fenetre $processus 'AlchidocsLancement'
            Write-Host "Contrôle du dossier vide et fermeture du formulaire."
            if ((Trouver-Controle $formulaire '1').Current.IsEnabled -or
                !(Test-Path -LiteralPath $documents -PathType Container) -or
                (Get-ChildItem -LiteralPath $documents -Force)) {
                throw "La première ouverture ne présente pas un dossier vide."
            }
            $fermer = Trouver-Controle $formulaire '2'
            $fermer.GetCurrentPattern([InvokePattern]::Pattern).Invoke()
        } elseif (!$Arguments) {
            $formulaire = Attendre-Fenetre $processus 'AlchidocsLancement'
            $bouton = Trouver-Controle $formulaire '1'
            if ($bouton.Current.Name -ne 'Convertir' -or !$bouton.Current.IsEnabled) {
                throw "La fenêtre ne permet pas de convertir l'image."
            }
            # Un choix doit changer pour que Save écrive réellement le fichier personnel.
            Write-Host "Activation de l'OCR et conversion de l'image."
            $ocr = Trouver-Controle $formulaire '12'
            $ocr.GetCurrentPattern([TogglePattern]::Pattern).Toggle()
            $bouton.GetCurrentPattern([InvokePattern]::Pattern).Invoke()
            $bilan = Attendre-Fenetre $processus '#32770'
            $ok = Trouver-Controle $bilan '1','2'
            $message = Lire-Message $bilan
            $ok.GetCurrentPattern([InvokePattern]::Pattern).Invoke()
        }
        if (!$processus.WaitForExit(30000)) { throw "Le programme ne s'arrête pas." }
        if (!$sortie.Wait(5000) -or !$erreur.Wait(5000)) { throw "Les flux de l'alias restent ouverts." }
        if ($processus.ExitCode -ne 0 -and !($OcrAbsent -and $processus.ExitCode -eq 1)) {
            throw "L'alias a renvoyé le code $($processus.ExitCode). $message $($sortie.Result) $($erreur.Result)"
        }
        if ($message) { Write-Host "Bilan affiché : $message" }
        # Le code 1 n'est admis que pour l'absence du français, pas pour une panne de l'OCR.
        if ($processus.ExitCode -eq 1 -and $message -and $message -notmatch 'français indisponible') {
            throw "La conversion avertit pour une autre raison que l'absence de l'OCR français. $message"
        }
        if ($Arguments -and [string]::IsNullOrWhiteSpace($sortie.Result)) {
            throw "La sortie JSON de l'alias est vide. $($erreur.Result)"
        }
        return $sortie.Result
    } finally {
        if (!$processus.HasExited) { $processus.Kill(); [void]$processus.WaitForExit(5000) }
        $processus.Dispose()
    }
}

function Tester-Installation {
    if (!$Complet -or ($env:GITHUB_ACTIONS -cne 'true' -and !$MachineJetable)) {
        throw "Cet essai est réservé à une machine jetable."
    }
    Write-Host "Vérification des droits et du profil de la machine jetable."
    $compte = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
    if (!$compte.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        throw "Ouvrez une session PowerShell en administrateur sur la machine jetable."
    }
    Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
    $aliasExe = Join-Path $env:LOCALAPPDATA 'Microsoft\WindowsApps\alchidocs.exe'
    $documents = Join-Path $env:USERPROFILE 'Alchidocs'
    $classique = Join-Path $env:LOCALAPPDATA 'Alchidocs'
    $ancien = Join-Path $env:LOCALAPPDATA 'ToutEnPDF'
    Write-Host "Recherche d'une installation pour tous les comptes."
    if (Get-AppxPackage -AllUsers -Name Alchidocs -ErrorAction Stop) { throw "Alchidocs est déjà installé." }
    if (Alias-Present) { throw "L'alias existe déjà dans $aliasExe." }
    foreach ($chemin in $documents, $classique, $ancien) {
        if (Test-Path -LiteralPath $chemin) { throw "Le profil contient déjà $chemin." }
    }

    $sujet = 'CN=Essai Alchidocs ' + [guid]::NewGuid().ToString('N')
    $signe = Join-Path $travail 'signé.msix'
    $personnel = 'Cert:\CurrentUser\My'
    $confiance = 'Cert:\LocalMachine\TrustedPeople'
    $certificat = $null
    $espace = $null
    $lancement = $false
    $nomCree = ''
    $conversion = $false
    $id = $null
    $problemes = [Collections.Generic.List[string]]::new()
    try {
        Write-Host "Création du certificat temporaire."
        $certificat = New-SelfSignedCertificate -Subject $sujet -Type CodeSigningCert -KeyAlgorithm RSA -KeyLength 2048 -HashAlgorithm SHA256 -KeyExportPolicy NonExportable -NotAfter (Get-Date).AddDays(1) -CertStoreLocation $personnel
        if (!$certificat -or $certificat.Subject -cne $sujet) { throw "La création du certificat a échoué." }
        $id = $certificat.Thumbprint
        Write-Host "Fabrication et signature du paquet."
        & $emballer @commun -Sortie $signe -Empreinte $id
        Verifier-Paquet $signe $sujet $true
        Verifier-Nettoyage

        # Seule la partie publique de ce certificat rejoint TrustedPeople.
        Write-Host "Ajout du certificat public aux personnes de confiance."
        $public = [Security.Cryptography.X509Certificates.X509Certificate2]::new($certificat.RawData)
        $magasin = [Security.Cryptography.X509Certificates.X509Store]::new('TrustedPeople','LocalMachine')
        try {
            $magasin.Open('ReadWrite')
            $magasin.Add($public)
        } finally { $magasin.Dispose(); $public.Dispose() }
        if (!(Test-Path -LiteralPath "$confiance\$id")) { throw "Le certificat de confiance est absent." }
        Write-Host "Vérification de la signature par SignTool."
        $outil = Trouver-OutilSdk 'signtool.exe' $DossierSdk
        & $outil verify /pa $signe | Out-Host
        if ($LASTEXITCODE -ne 0) { throw "SignTool a refusé la signature (code $LASTEXITCODE)." }

        Write-Host "Installation du paquet pour le compte courant."
        Add-AppxPackage -Path $signe
        Write-Host "Vérification de l'éditeur et de la version installée."
        $paquet = Get-AppxPackage -Name Alchidocs
        if (!$paquet) { throw "Le paquet est absent du compte courant." }
        if ($paquet.Publisher -cne $sujet) { throw "L'éditeur du paquet installé diffère du sujet du certificat." }
        if ($paquet.Version -ne $version) { throw "Version installée $($paquet.Version), version attendue $version." }
        $espace = Join-Path $env:LOCALAPPDATA "Packages\$($paquet.PackageFamilyName)"
        $ini = Join-Path $espace 'LocalCache\Local\Alchidocs\alchidocs.ini'
        Write-Host "Attente de l'alias $aliasExe."
        $fin = [DateTime]::UtcNow.AddSeconds(30)
        while (!(Alias-Present)) {
            if ([DateTime]::UtcNow -ge $fin) { throw "L'alias $aliasExe est absent après 30 secondes." }
            Start-Sleep -Milliseconds 250
        }
        $lancement = $true
        Write-Host "Diagnostic du programme installé."
        $diagnostic = Lancer-Alias '--diagnostic --json' -OcrAbsent:$SansOcr | ConvertFrom-Json
        if (!$diagnostic.memory_capped -or $diagnostic.ocr_available -eq [bool]$SansOcr -or $diagnostic.system -ne 'windows/amd64') {
            throw "Diagnostic incorrect. Système $($diagnostic.system), mémoire $($diagnostic.memory_capped), OCR $($diagnostic.ocr_available). $($diagnostic.reason)"
        }
        if ($SansOcr -and $diagnostic.reason -notmatch 'langue française') {
            throw "L'OCR échoue pour une autre raison que l'absence du français. $($diagnostic.reason)"
        }
        if ((Test-Path -LiteralPath $documents) -or (Test-Path -LiteralPath $ini)) {
            throw "Le diagnostic a créé des documents ou des réglages."
        }
        Write-Host "Première ouverture sans document."
        Lancer-Alias '' -PremiereOuverture
        Write-Host "Préparation d'une image au nom unique."
        $nom = 'plan-école-' + [guid]::NewGuid().ToString('N')
        $image = Join-Path $documents "$nom.png"
        $modele = Join-Path $PSScriptRoot 'Images\Logo150.png'
        [IO.File]::Copy($modele, $image)
        $nomCree = $nom
        $pdf = Join-Path $documents "PDF\$nom.pdf"
        $traite = Join-Path $documents "Traités\$nom.png"
        Write-Host "Deuxième ouverture avec l'image."
        Lancer-Alias '' -OcrAbsent:$SansOcr
        Write-Host "Contrôle du rangement de l'image et du PDF."
        if (Test-Path -LiteralPath $image) { throw "L'image reste dans le dossier d'entrée." }
        if (!(Test-Path -LiteralPath $pdf -PathType Leaf)) { throw "Le PDF est absent de $pdf." }
        if (!(Test-Path -LiteralPath "$documents\Erreurs" -PathType Container)) { throw "Le dossier Erreurs est absent." }
        if ((Get-FileHash -LiteralPath $traite).Hash -ne (Get-FileHash -LiteralPath $modele).Hash) {
            throw "L'image rangée dans Traités diffère de l'original."
        }
        Verifier-Image ([IO.File]::ReadAllBytes($pdf))
        Write-Host "Relecture du PDF par l'alias."
        $destination = Join-Path $travail 'Relecture école'
        $resultat = Lancer-Alias ('--allow-pdf --json --in "{0}" --out "{1}"' -f $pdf, $destination)
        Verifier-Relecture $resultat
        if (!(Test-Path -LiteralPath "$destination\$nom.pdf" -PathType Leaf)) {
            throw "La relecture n'a pas produit le PDF attendu dans $destination."
        }
        Write-Host "Contrôle des réglages privés."
        if (Test-Path -LiteralPath $classique) { throw "Des réglages existent hors du paquet." }
        if (!(Select-String -LiteralPath $ini -Pattern '^ocr = oui$' -Quiet -Encoding UTF8)) {
            throw "Le choix OCR ne se trouve pas dans $ini."
        }
        $conversion = $true
        if ($SansOcr) { Write-Host "L'OCR français est absent de cette machine : la lecture de texte installée n'a pas été vérifiée." }
    } catch {
        $problemes.Add("$($_.Exception.Message) $($_.ErrorDetails.Message) $($_.InvocationInfo.PositionMessage)")
        Write-Warning -Message $problemes[0] -WarningAction Continue
    } finally {
        # Continuer chaque retrait même si un autre échoue.
        try {
            Write-Host "Retrait du paquet signé pour l'essai."
            foreach ($installe in Get-AppxPackage -Name Alchidocs | Where-Object Publisher -CEQ $sujet) {
                $espace = Join-Path $env:LOCALAPPDATA "Packages\$($installe.PackageFamilyName)"
                Remove-AppxPackage -Package $installe.PackageFullName
            }
        } catch { $problemes.Add("$($_.Exception.Message) $($_.ErrorDetails.Message) $($_.InvocationInfo.PositionMessage)") }
        if ($certificat) { $certificat.Dispose() }
        foreach ($lieu in $confiance, $personnel) {
            try {
                Write-Host "Retrait du certificat temporaire dans $lieu."
                foreach ($reste in Get-ChildItem -LiteralPath $lieu | Where-Object Subject -CEQ $sujet) {
                    if ($id -and $reste.Thumbprint -ne $id) { throw "L'empreinte du certificat a changé." }
                    $chemin = Join-Path $lieu $reste.Thumbprint
                    if ($lieu -eq $personnel) { Remove-Item -LiteralPath $chemin -DeleteKey }
                    else { Remove-Item -LiteralPath $chemin }
                }
                if (Get-ChildItem -LiteralPath $lieu | Where-Object Subject -CEQ $sujet) {
                    throw "Un certificat d'essai subsiste dans $lieu."
                }
            } catch { $problemes.Add("$($_.Exception.Message) $($_.ErrorDetails.Message) $($_.InvocationInfo.PositionMessage)") }
        }
        try {
            Write-Host "Attente du retrait du paquet, de l'alias et du dossier privé."
            $fin = [DateTime]::UtcNow.AddSeconds(90)
            do {
                $restes = @()
                if (Get-AppxPackage -AllUsers -Name Alchidocs) { $restes += 'paquet enregistré' }
                if (Alias-Present) { $restes += $aliasExe }
                if ($espace -and (Test-Path -LiteralPath $espace)) { $restes += $espace }
                if (!$restes.Count) { break }
                if ([DateTime]::UtcNow -ge $fin) { throw "Après 90 secondes, il reste : $($restes -join ', ')." }
                Start-Sleep -Seconds 1
            } while ($true)
            Write-Host "Contrôle des documents après désinstallation."
            if (Test-Path -LiteralPath $classique) { throw "Les réglages hors du paquet subsistent." }
            if ($conversion -and (!(Test-Path -LiteralPath $pdf) -or !(Test-Path -LiteralPath $traite))) {
                throw "Les documents sont absents après le retrait."
            }
        } catch { $problemes.Add("$($_.Exception.Message) $($_.ErrorDetails.Message) $($_.InvocationInfo.PositionMessage)") }
        if ($lancement) {
            Write-Host "Nettoyage des seuls documents de l'essai."
            try { Nettoyer-Documents $documents $nomCree }
            catch { $problemes.Add("$($_.Exception.Message) $($_.ErrorDetails.Message) $($_.InvocationInfo.PositionMessage)") }
        }
    }
    if ($problemes.Count) { throw ($problemes -join [Environment]::NewLine) }
}
