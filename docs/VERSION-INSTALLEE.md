# Fabriquer le paquet Windows d’Alchidocs

Depuis la racine des sources, renseignez `$empreinte` avec les 40 chiffres hexadécimaux du certificat de signature de code de votre organisation. Pour signer depuis le magasin Personnel du compte courant, lancez cette commande.

```powershell
.\emballage\emballer.ps1 -Executable .\dist\alchidocs.exe -Version 1.0.4.2 -Empreinte $empreinte
```

Le script `build.ps1` produit le fichier simple x64 dans `dist\alchidocs.exe`. Conservez ses licences. Le script d’emballage vérifie dans la copie la ligne de compilation Go qui désigne `alchidocs/cmd/alchidocs`. Cela évite de choisir par erreur un autre programme, même renommé. Ce contrôle ne remplace pas la comparaison du SHA-256 du fichier avec l’empreinte publiée obtenue par un canal indépendant. **Emballer l’ancien exécutable 0.4.1 ne lui ajoute pas les dossiers personnels.** Le projet ne signe rien.

Prévoyez PowerShell 5.1 ou 7, un dossier privé sur NTFS et le SDK Windows x64 avec MakeAppx et SignTool. Le compte doit pouvoir signer avec le certificat choisi. Le script reprend son sujet exact dans `Publisher` sans manipuler la clé privée.

- Pour le magasin Personnel de la machine, ajoutez `-Machine`.
- Pour signer avec un autre outil, remplacez `-Empreinte $empreinte` par `-Editeur "CN=Atelier"` en indiquant le **sujet exact** de votre certificat. Faites ensuite signer le paquet par cet outil.
- L’horodatage est désactivé. Ajoutez `-Horodatage $adresse` pour que SignTool contacte votre serveur RFC 3161.

Le script produit `Alchidocs-1.0.4.2-x64.msix` sans écraser un fichier existant. Pour les mises à jour, augmentez la version du paquet et gardez le même éditeur.

## Vérifier avant le déploiement

Lancez `.\emballage\essai.ps1 -Executable .\dist\alchidocs.exe` pour contrôler l’emballage de votre fichier. Sans argument, le script compile les deux programmes avec Go 1.27.5 et les modules des deux projets en cache. Il vérifie alors aussi le refus du programme expérimental de conversion Word renommé. Il n’installe rien et ne touche à aucun magasin. Le 1er janvier 2027, sous Windows PowerShell 5.1 avec le SDK 10.0.28000.0, les deux paquets non signés ont été déballés et contrôlés. L’exécutable était identique à l’octet près. Les licences, le manifeste, les refus et le nettoyage ont été vérifiés.

Aucun fichier de signature n’est admis dans ces deux paquets. Pour le paquet signé, le contrôle exige deux fichiers supplémentaires, `AppxSignature.p7x` et `AppxMetadata\CodeIntegrity.cat`. Il indique les noms manquants ou en trop.

Réservez `-SansSignature` aux essais avec `Add-AppxPackage -AllowUnsigned`. Cette option ajoute `OID.2.25.311729368913984317654407730594956997722=1` à l’éditeur. Ne diffusez pas ce paquet.

**Sur une machine jetable uniquement**, dans une session graphique administrateur avec un profil vierge, Windows 11 x64 et l’OCR français, lancez `.\emballage\essai.ps1 -Complet -MachineJetable`. La confirmation est facultative si `GITHUB_ACTIONS` vaut `true`. Sur une machine sans l’OCR français, ajoutez `-SansOcr`. Tout le reste est contrôlé, mais la lecture de texte ne l’est pas. PowerShell 7 confie cet essai à Windows PowerShell 5.1. Il crée un certificat temporaire, signe, accorde la confiance à ce seul certificat, installe, lance le diagnostic par l’alias et convertit une image. Il demande à Alchidocs de relire le PDF par l’alias avec `--allow-pdf --json` dans un dossier temporaire. Le bilan doit indiquer un seul document d’une page, sans refus ni avertissement, et le PDF doit contenir une seule image, aux dimensions de l’original.

L’essai contrôle les dossiers et les réglages, puis retire le paquet et le certificat des deux magasins. Dans les dossiers de documents, il retire seulement les fichiers portant le nom unique prévu pour l’essai. Un fichier portant un autre nom est conservé et fait échouer l’essai.

**Essai complet réussi le 1er janvier 2027** sur deux machines jetables Windows Server de GitHub, avec `-SansOcr`. Un paquet signé par un certificat temporaire a été installé. Le programme a ouvert sa fenêtre, converti une image, rangé l’original et écrit ses réglages dans l’espace privé du paquet. Le PDF a été relu. Après la désinstallation, il ne restait ni paquet, ni alias, ni réglage, ni certificat, et les documents étaient toujours là.

**Pas encore essayé** : la lecture de texte (OCR) depuis le paquet installé, Windows 10 et Windows 11, la signature par un outil externe, l’horodatage, l’installation pour tous les comptes d’une machine et les mises à jour.

## Installer et retirer

Vérifiez la signature et l’éditeur avant de lancer `Add-AppxPackage -Path $paquet` dans la session cible. L’application fonctionne en confiance totale. Le manifeste ne demande aucune capacité réseau et ne prévoit ni association de fichiers ni démarrage automatique. L’identité de paquet est nécessaire à la prise en charge de `Windows.Media.Ocr`.

Depuis Démarrer, Alchidocs crée l’entrée `%USERPROFILE%\Alchidocs` au premier lancement. Les sous-dossiers proposés sont `PDF`, `Traités` et `Erreurs`. Les chemins relatifs des réglages partent de cette entrée par défaut. Pour une conversion ponctuelle en ligne de commande, donnez l’entrée directement ou avec `--in`, puis indiquez la sortie avec `--out`. Cette conversion ignore les réglages.

Windows redirige les nouvelles écritures de `%LOCALAPPDATA%\Alchidocs\alchidocs.ini` vers `%LOCALAPPDATA%\Packages\<famille>\LocalCache\Local\Alchidocs\alchidocs.ini`. Vérifiez séparément les réglages préexistants lors d’une migration.

Arrêtez les conversions et préservez les réglages utiles. Vérifiez le nom complet et l’éditeur avec `Get-AppxPackage -Name Alchidocs | Select-Object PackageFullName,Publisher`. Exécutez `Remove-AppxPackage -Package $nomComplet`. La désinstallation supprime l’espace privé du paquet. **Les dossiers de documents restent.**
