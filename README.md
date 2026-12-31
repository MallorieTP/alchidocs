# Alchidocs

Alchidocs transforme des photos et des scans en fichiers PDF, sur votre ordinateur, sans connexion à Internet.
Il sert quand des documents arrivent en photo (notes de réunion, fiche d'intervention, plan, courrier) et qu'un logiciel n'accepte que des PDF.

**État au 31 décembre 2026 : logiciel en développement, sans certification.** Cette page dit ce qui a été essayé, comment, et ce qui ne l'a pas été. Voir aussi la [politique de sécurité](SECURITY.md).

## Si vous aviez ToutEnPDF

Depuis la version 0.3.0, `toutenpdf.exe` devient `alchidocs.exe`. Sous Linux, utilisez `alchidocs-linux-amd64`. Mettez à jour vos raccourcis, vos tâches planifiées, vos flux Power Automate et les règles AppLocker fondées sur le chemin du programme.

Au double-clic, Alchidocs cherche `alchidocs.ini` à côté du programme, puis dans `%LOCALAPPDATA%\Alchidocs\`. À chaque emplacement où ce fichier manque, il lit encore `toutenpdf.ini` à côté du programme ou dans l’ancien dossier personnel `ToutEnPDF`. Quand vous changez vos dossiers, il reprend les réglages personnels et leurs commentaires dans le nouveau fichier. Les anciens fichiers restent intacts.

Arrêtez l’ancienne surveillance avant de lancer la nouvelle. Alchidocs reconnaît les anciennes marques de surveillance, les demandes d’arrêt et les notes de reprise.

## En trois gestes

1. Mettez vos photos dans un dossier à elles.
2. Double-cliquez sur `alchidocs.exe`, puis vérifiez les quatre dossiers affichés.
3. Cliquez sur **Convertir**.

![La fenêtre de lancement : les quatre dossiers et le bouton Convertir](docs/images/ecran-lancement.png)

Pendant la conversion, une petite fenêtre montre l'avancement et se ferme toute seule :

![La fenêtre d'avancement : Conversion en cours, 4 sur 4](docs/images/ecran-avancement.png)

À la fin, une fenêtre donne le bilan :

![Le bilan : quatre PDF créés, dont un de trois pages](docs/images/ecran-bilan.png)

Captures du 31 décembre 2026, sous Windows 11, avec six fichiers fictifs. Les trois images `Compte rendu 4512` ont donné un seul PDF de trois pages.

Quand un fichier n'a pas pu être converti, le bilan le dit, avec la raison :

![Le bilan avec trois fichiers laissés de côté : un document Word, un fichier texte et une photo illisible](docs/images/ecran-bilan-attention.png)

## Ce que deviennent vos fichiers

- **Les PDF** arrivent dans le dossier « PDF créés ».
- **Au double-clic, les images converties sont déplacées** dans le dossier « Originaux convertis » (`Traités`). Elles ne sont pas modifiées. Le dossier de départ se vide : c'est normal.
- **Ce qui ne peut pas être converti est déplacé** dans le dossier « Fichiers en erreur » (`Erreurs`). Ne laissez donc dans le dossier de départ que ce qui est à convertir.
- **Les PDF déjà reçus restent en place.** Seules les images sont converties.
- **Pour réunir plusieurs photos en un seul PDF**, donnez-leur le même nom avec un numéro : `Compte rendu 4512.jpg`, `Compte rendu 4512 (2).jpg`, `Compte rendu 4512 (3).jpg`. La case « Regrouper » permet de couper ce regroupement.
- **Aucun PDF n'est écrasé** : si le nom est pris, le nouveau s'appelle `… (2).pdf`.
- **En ligne de commande**, sans les options `--done` et `--errors`, les originaux restent où ils sont.

Formats lus : JPEG, PNG, HEIC et HEIF (photos d'iPhone), TIFF, BMP, GIF et WebP.

La liste « Conversion » de la fenêtre montre aussi d'autres conversions (Word vers PDF, PDF vers Word, texte…). Elles sont marquées « indisponible » : elles ne sont pas reliées au programme et ne font rien.

Le déplacement d'un original se fait par renommage. Entre deux disques, le programme copie le fichier, relit la copie et la compare à l'original, puis seulement retire l'original. Au moindre doute, il garde les deux, arrête le lot et demande de vérifier à la main : voir le [guide d'utilisation](docs/UTILISATION.md).

## Pour un service informatique

Le détail, avec les fichiers et les fonctions du code pour chaque point, est dans [docs/SERVICE-INFORMATIQUE.md](docs/SERVICE-INFORMATIQUE.md). En résumé :

| Point | Ce qui est établi | Comment |
|---|---|---|
| Installation | Un seul fichier d'environ 15 Mo, pour Windows 11 en 64 bits. Pas d'installateur, pas de service, pas de demande d'élévation de droits. | Lecture du code ; lancé le 31/12/2026 sous Windows 11. |
| Réseau | Aucune connexion vue pendant une conversion. Le code du programme n'importe aucune bibliothèque réseau ; celles de ses composants sont présentes mais non appelées. | Lecture du code, et mesure du 31/12/2026 sur la version 0.3.0 : 41 images converties en ligne de commande, 41 secondes, 84 relevés des connexions TCP et des ports UDP du processus, aucun. La mesure ne couvre ni le double-clic, ni le serveur MCP, ni les recherches de noms. |
| Autres programmes | Il n'en lance aucun. | Lecture du code. |
| Registre de Windows | Il n'y écrit rien et n'y garde aucun réglage. | Lecture du code. |
| Mémoire | Il se plafonne à 4 Go : au-delà, c'est lui qui s'arrête, pas le poste. Windows peut refuser ce plafond. | `cmd/alchidocs/memory_windows.go`. |
| Bibliothèques Windows | Au démarrage, il demande à Windows de ne chercher les DLL que dans le dossier du système, pas dans le sien ni dans le dossier courant. | `cmd/alchidocs/dll_windows.go`. |
| Ce qu'il écrit | Les dossiers choisis, des fichiers temporaires à côté des PDF et des copies, et ses réglages dans `%LOCALAPPDATA%\Alchidocs\alchidocs.ini`. Un fichier `alchidocs.ini` posé à côté du programme donne des réglages communs. Les images illisibles vont dans `Erreurs`. Les PDF reçus restent en place au double-clic. | Lecture du code ; réglages communs et rangement essayés le 31/12/2026. |
| Quatre usages, un seul fichier | Double-clic, ligne de commande, serveur pour un assistant (`mcp --root`), surveillance d'un dossier (`--watch`). L'empreinte du fichier ne les distingue pas. | `alchidocs.exe --help`. |
| Fabrication | Go 1.27.5, sans code C, sans assembleur dans les décodeurs. Les mêmes sources redonnent le même fichier à l'octet près. | Vérifié le 31/12/2026 sur le même poste, version 0.3.0 : quatre compilations dans quatre dossiers, dont celle de `build.ps1` et les deux de `scripts/version/verifier-reproductible.ps1`. Même constat sur les versions 0.1.0 et 0.2.0. Non vérifié sur un autre poste. |
| Composants | 19 bibliothèques, toutes en Go, listées avec leur version dans `go.mod`. Aucune faille connue atteinte. | `govulncheck` du 31/12/2026 sur la version 0.3.0 : « No vulnerabilities found ». Un contrôle sans alerte ne garantit pas l'absence de faille. |
| Essais | 896 réussis, 5 ignorés, 0 échec sous Windows 11, y compris les essais qui ouvrent de vraies fenêtres. Sous Linux, dans un conteneur limité à 4 Go, tous les paquets passent. Les essais tournent aussi sous Windows et Linux à chaque envoi sur ce dépôt. Dix séances d'essais par fichiers aléatoires de 30 secondes, sur la version 0.2.0 : aucun arrêt du programme. | `go test -count=1 -p 1 -tags "noasm purego" ./...` le 31/12/2026 sur la version 0.3.0, avec `ALCHIDOCS_ESSAI_FENETRES=1`. Le script `build.ps1` liste les essais ignorés et leurs raisons. |
| Signature | **Le programme n'est pas signé.** Windows peut afficher un avertissement au premier lancement. | Autoriser par empreinte SHA-256 (AppLocker, WDAC), reçue par un autre canal que le fichier. |

Empreinte SHA-256 d'`alchidocs.exe` en version 0.3.0, compilé par `build.ps1` à partir de ces sources :

```
b02fde4887cff834b33f5e47bea4ad3f7db082c129bf431096f313bcdcc5f0ce
```

Un changement du code change cette empreinte : elle est alors mise à jour ici et dans le [journal](CHANGELOG.md).

## Les limites à connaître

- **Pas de certification, pas de signature.** Windows 10 n'a pas été essayé.
- **Les PDF reçus ne sont pas nettoyés** : avec l'option `--allow-pdf`, un PDF dangereux ressort dangereux.
- **Les formats HEIC, TIFF et PDF sont complexes** : un fichier abîmé ou malveillant peut faire échouer la conversion ou épuiser la mémoire permise. Contrôlez les pages obtenues.
- **Le format HEIC repose sur HEVC, couvert par des brevets.** La bibliothèque utilisée ne donne aucun droit sur eux : voir [licences et distribution](docs/LICENCES-ET-DISTRIBUTION.md).
- 1 000 entrées au plus par lancement (fichiers écartés compris), 512 Mo par fichier, 200 millions de pixels par image, cinq minutes pour fabriquer un PDF.
- Pas de reconnaissance de texte (OCR) : le texte des images ne peut pas être recherché dans le PDF.
- Word, Excel et PowerPoint ne sont pas convertis. Les sous-dossiers ne sont pas lus.
- Les messages sont en français.

## Obtenir le programme

Compilez-le à partir de ces sources, avec Go 1.27.5 et PowerShell 7. Si le dossier `testdata` contient déjà les 17 fichiers d’essai, passez directement à la seconde commande. Sinon, générez les images dans un dossier neuf avec Go et FFmpeg.

```powershell
go run -tags 'noasm purego' ./scripts/fixtures --out testdata
pwsh -NoProfile -File ./build.ps1
```

Le script vérifie les bibliothèques, lance les essais, puis écrit `dist\alchidocs.exe`, son empreinte, et la version pour Linux. Après publication, comparez l’empreinte obtenue avec celle de cette page. Voir [Vérifier une version](docs/VERSION.md).

## En ligne de commande

```powershell
.\dist\alchidocs.exe --in entree --out sortie --json
```

`alchidocs.exe --help` donne toutes les options. Le [guide d'utilisation](docs/UTILISATION.md) explique un premier essai sur des fichiers fictifs et la conduite à tenir si un déplacement s'interrompt.

## Licence

MIT-0 pour le code d'origine. Les bibliothèques gardent leurs licences, reproduites dans [LICENCES-TIERCES.md](LICENCES-TIERCES.md) : voir [licences et distribution](docs/LICENCES-ET-DISTRIBUTION.md).

## Comprendre le code et contribuer

- [Architecture et points d'entrée](docs/ARCHITECTURE.md)
- [Journal des changements](CHANGELOG.md)
- [Recette et essais](docs/RECETTE.md)
- [Contribuer](CONTRIBUTING.md)
- [Signaler un défaut de sécurité](SECURITY.md)
