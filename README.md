# Alchidocs

Alchidocs transforme des photos et des scans en PDF sur votre ordinateur, hors connexion. Il reprend aussi le texte d’un PDF en DOCX ou ODT et ses tableaux quadrillés en XLSX ou ODS. Il crée des présentations PowerPoint et, sous Windows, des images PNG ou JPEG.
Il sert quand des documents arrivent en photo (notes de réunion, fiche d'intervention, plan, courrier) et qu'un logiciel n'accepte que des PDF.

**État au 2 janvier 2027 : logiciel en développement, sans certification.** Cette page dit ce qui a été essayé, comment, et ce qui ne l'a pas été. Voir aussi la [politique de sécurité](SECURITY.md).

[Alchidocs Bureautique](docs/BUREAUTIQUE.md) est un second programme expérimental pour les images et les documents Word (.docx et .docm). Sa diffusion reste bloquée.

## Si vous aviez ToutEnPDF

Depuis la version 0.3.0, `toutenpdf.exe` devient `alchidocs.exe`. Sous Linux, utilisez `alchidocs-linux-amd64`. Mettez à jour vos raccourcis, vos tâches planifiées, vos flux Power Automate et les règles AppLocker fondées sur le chemin du programme.

Au double-clic, Alchidocs cherche `alchidocs.ini` à côté du programme, puis dans `%LOCALAPPDATA%\Alchidocs\`. À chaque emplacement où ce fichier manque, il lit encore `toutenpdf.ini` à côté du programme ou dans l’ancien dossier personnel `ToutEnPDF`. Quand vous changez vos dossiers, il reprend les réglages personnels et leurs commentaires dans le nouveau fichier. Les anciens fichiers restent intacts.

Arrêtez l’ancienne surveillance avant de lancer la nouvelle. Alchidocs reconnaît les anciennes marques de surveillance, les demandes d’arrêt et les notes de reprise.

## Chercher et copier du texte dans une image

Sous Windows, cochez **Rendre le texte cherchable (OCR)** ou ajoutez `--ocr`. Cette option est désactivée au départ. Elle utilise la reconnaissance en français déjà présente sur le poste. L’image reste visible et les mots sont ajoutés dessous. **Texte cherchable, à vérifier sur l’image.**

Microsoft réserve la prise en charge officielle de Windows.Media.Ocr aux applications de bureau ayant une identité de paquet. Alchidocs portable ne possède pas cette identité. La reconnaissance peut fonctionner sur votre poste, sans bénéficier de cette prise en charge officielle. Dans le dossier du programme, lancez `.\alchidocs.exe --diagnostic` avant d’activer l’option. Si le français ou le moteur manque, le programme avertit et fabrique les PDF sans texte. Si la lecture échoue en cours de conversion, le programme conserve l’image et signale le problème dans le bilan.

Sur [dix pages fictives](scripts/banc-ocr/), le numéro de dossier, le numéro de facture et le montant ont été retrouvés ensemble sur 10/10 scans à 150 et à 300 points par pouce, 10/10 photos simulées nettes de 12 mégapixels, 9/10 photos inclinées de 5° et 0/10 photos très floues. Même sur les scans à 300 points par pouce, il reste 8 erreurs sur 5 694 caractères après remise en lignes. Voir le [guide](docs/UTILISATION.md) pour les compteurs et les limites.

Mesure privée du 31 décembre 2026, non rejouable par un tiers, faite sur un état du code antérieur aux dernières corrections de la version 0.4.0 (révision `8303b25` du dépôt de développement ; le départage des orientations a été retouché depuis) et non refaite depuis : sur 40 factures réelles, non publiées, transformées en images, le programme a retrouvé 163 montants sur 185 et 133 références sur 150 en scan, 165 montants sur 185 et 122 références sur 150 en photo penchée simulée. Un montant ou une référence compte comme retrouvé quand il figure tel quel, espaces mis à part, dans le texte extrait du PDF. Le banc de pages fictives, lui, est rejouable.

Sur les scans, environ neuf références sur dix sont retrouvées. Une recherche qui ne trouve rien ne prouve pas l'absence.

## PDF → Word, Excel, ODT, ODS, PowerPoint ou images

Déposez uniquement des PDF. Si le programme reconnaît un tableau quadrillé dans les dix premières pages du premier PDF en deux secondes, il propose Excel. Sinon, il propose Word. Vous pouvez changer ce choix dans la fenêtre. Un dossier ou un dépôt mixte garde le mode images. Aucun de ces modes ne mémorise vos réglages.

**PDF → Word (modifiable)** crée un fichier `.docx` par PDF dont au moins une page est reprise. Objectif : même page, même ligne, même texte. Le document utilise Times New Roman. Les signes absents de cette police (☐, →, emoji) prennent une police de symboles de Windows. Les liens internes et les signets ne sont pas repris. La présentation peut changer. Le bilan signale les omissions. Voir les [essais et leurs limites](docs/UTILISATION.md#reprendre-le-texte-dans-word).

**PDF → Excel (tableaux)** demande du vrai texte et un quadrillage. Les scans ne conviennent pas. Le mode crée un classeur `.xlsx` par PDF dont au moins un tableau est repris. Les originaux restent en place. **Comparez les chiffres, les lignes et les colonnes au PDF avant usage.** Chaque tableau reconnu donne une feuille. Les parties d’un même tableau sur plusieurs pages sont réunies quand leur première rangée est répétée et que les colonnes concordent. Ce titre répété n’est retiré que si sa police le distingue des données, sinon il reste dans la feuille. Le 02/01/2027, les essais ont porté sur 18 PDF quadrillés fictifs produits avec LibreOffice, Microsoft Edge et ReportLab, plus six PDF quadrillés produits avec Microsoft Excel. Toutes les cases ont été comparées à la source, sans écart sur ces exemples. Les PDF produits sur Mac n’ont pas été essayés. Voir les [essais et leurs limites](docs/UTILISATION.md#reprendre-un-tableau-dans-excel).

Choisissez **PDF → ODT (LibreOffice)** pour modifier le texte ou **PDF → ODS (LibreOffice)** pour les tableaux quadrillés. En ligne de commande, utilisez `--odt` ou `--ods`. Comparez les pages et les cases au PDF. Voir les [essais OpenDocument et leurs limites](docs/UTILISATION.md#choisir-un-format-ouvert-pour-libreoffice).

**PDF → PowerPoint (modifiable)** produit une diapositive par page avec `--pptx`.

En DOCX, ODT et PPTX, un scan repris reste une image. Son texte n’est pas lu. Si le programme ne peut pas reprendre directement un scan sans texte, seul Windows permet de tenter un rendu de la page à 200 ppp. Les plafonds sont de 40 millions de pixels par rendu et de 500 millions de pixels cumulés pour les images du document. Le bilan indique les pages non reprises.

Sous Windows, **PDF → images (PNG)** et **PDF → images (JPEG)** créent une image par page à 150 ppp. Avec `--png` ou `--jpeg`, précisez au besoin `--dpi` et `--pages`. Voir les [exemples et le bilan](docs/UTILISATION.md#créer-une-présentation-ou-des-images).

## Images → PDF en trois gestes

1. Mettez vos photos dans un dossier à elles.
2. Double-cliquez sur `alchidocs.exe`, puis vérifiez les quatre dossiers affichés.
3. Cliquez sur **Convertir**.

![La fenêtre de lancement : les quatre dossiers et le bouton Convertir](docs/images/ecran-lancement.png)

Pendant la conversion, une petite fenêtre montre l'avancement et se ferme toute seule :

![La fenêtre d'avancement : Conversion en cours, 3 sur 6](docs/images/ecran-avancement.png)

À la fin, une fenêtre donne le bilan :

![Le bilan : quatre PDF créés, dont un de trois pages, avec pour chacun le nombre de pages lues](docs/images/ecran-bilan.png)

Captures du 31 décembre 2026, sous Windows 11, version 0.4.0, case de reconnaissance cochée, avec six fichiers fictifs. Les trois images `Compte rendu 4512` ont donné un seul PDF de trois pages. Le plan ne contient pas de texte : il a été converti sans texte ajouté.

Quand un fichier n'a pas pu être converti, le bilan le dit, avec la raison :

![Le bilan avec trois fichiers laissés de côté : un document Word, un fichier texte et une photo illisible](docs/images/ecran-bilan-attention.png)

## Ce que deviennent vos fichiers en mode images

- **Les PDF** arrivent dans le dossier « PDF créés ».
- **Au double-clic, les images converties sont déplacées** dans le dossier « Originaux convertis » (`Traités`). Elles ne sont pas modifiées. Le dossier de départ se vide : c'est normal.
- **Ce qui ne peut pas être converti est déplacé** dans le dossier « Fichiers en erreur » (`Erreurs`). Ne laissez donc dans le dossier de départ que ce qui est à convertir.
- **Les PDF déjà reçus restent en place.** Pour en reprendre les tableaux, choisissez le mode Excel ou ODS.
- **Pour réunir plusieurs photos en un seul PDF**, donnez-leur le même nom avec un numéro : `Compte rendu 4512.jpg`, `Compte rendu 4512 (2).jpg`, `Compte rendu 4512 (3).jpg`. La case « Regrouper » permet de couper ce regroupement.
- **Aucun PDF n'est écrasé** : si le nom est pris, le nouveau s'appelle `… (2).pdf`.
- **En ligne de commande**, sans les options `--done` et `--errors`, les originaux restent où ils sont.

Formats lus : JPEG, PNG, HEIC et HEIF (photos d'iPhone), TIFF, BMP, GIF et WebP.

La liste « Conversion » de la fenêtre montre aussi d'autres conversions (Word vers PDF, PDF vers texte…). Elles sont marquées « indisponible » : elles ne sont pas reliées au programme et ne font rien.

Le déplacement d'un original se fait par renommage. Entre deux disques, le programme copie le fichier, relit la copie et la compare à l'original, puis seulement retire l'original. Au moindre doute, il garde les deux, arrête le lot et demande de vérifier à la main : voir le [guide d'utilisation](docs/UTILISATION.md).

## Pour un service informatique

Votre organisation peut [fabriquer et signer son paquet Windows MSIX](docs/VERSION-INSTALLEE.md) à partir du fichier simple compatible.

Le détail, avec les fichiers et les fonctions du code pour chaque point, est dans [docs/SERVICE-INFORMATIQUE.md](docs/SERVICE-INFORMATIQUE.md). En résumé :

| Point | Ce qui est établi | Comment |
|---|---|---|
| Installation | Un seul fichier d'environ 15 Mo, pour Windows 11 en 64 bits. Pas d'installateur, pas de service, pas de demande d'élévation de droits. | Lecture du code ; lancé le 31/12/2026 sous Windows 11. |
| Réseau | Aucune connexion vue pendant une conversion. Le code du programme n'importe aucune bibliothèque réseau ; celles de ses composants sont présentes mais non appelées. | Lecture du code, et deux mesures du 31/12/2026 sur les mêmes 41 images, converties en ligne de commande. Version 0.3.0 : 41 secondes, 84 relevés des connexions TCP et des ports UDP du processus, aucun. Version 0.4.0, reconnaissance activée : 50 secondes, 34 relevés du processus et de ses auxiliaires de lecture en vie à ce moment-là (6 vus), aucun. Un auxiliaire vit moins longtemps que l’intervalle entre deux relevés : la mesure peut en manquer. Elle ne couvre ni le double-clic, ni le serveur MCP, ni les recherches de noms. |
| Autres programmes | Avec l’OCR, Alchidocs se relance pour lire chaque image avec Windows. | [Fonctionnement de l’auxiliaire](docs/SERVICE-INFORMATIQUE.md). |
| Registre de Windows | Il n'y écrit rien et n'y garde aucun réglage. | Lecture du code. |
| Mémoire | Il demande un plafond de 4 Gio par processus. L’auxiliaire a son propre plafond. Windows peut refuser ce plafond. | `cmd/alchidocs/memory_windows.go`. |
| Bibliothèques Windows | Au démarrage, il demande à Windows de ne chercher les DLL que dans le dossier du système, pas dans le sien ni dans le dossier courant. | `cmd/alchidocs/dll_windows.go`. |
| Ce qu'il écrit | Les dossiers choisis, des fichiers temporaires à côté des PDF et des copies, et ses réglages dans `%LOCALAPPDATA%\Alchidocs\alchidocs.ini`. Un fichier `alchidocs.ini` posé à côté du programme donne des réglages communs. Les images illisibles vont dans `Erreurs`. Les PDF reçus restent en place au double-clic. | Lecture du code ; réglages communs et rangement essayés le 31/12/2026. |
| Quatre usages, un seul fichier | Double-clic, ligne de commande, serveur pour un assistant (`mcp --root`), surveillance d'un dossier (`--watch`). L'empreinte du fichier ne les distingue pas. | `alchidocs.exe --help`. |
| Fabrication | Go 1.27.5, sans code C, sans assembleur dans les décodeurs. Les mêmes sources redonnent le même fichier à l'octet près. | Vérifié le 02/01/2027 sur la version 0.6.0 : deux compilations sur le poste de développement, même fichier. Pour la version 0.4.3, les machines Windows et Linux de GitHub ont retrouvé l'empreinte publiée. Le contrôle du dépôt public refait cette comparaison à chaque envoi.|
| Composants | 19 bibliothèques, toutes en Go, listées avec leur version dans `go.mod`. Aucune faille connue atteinte. | `govulncheck` du 02/01/2027 sur la version 0.6.0 : « No vulnerabilities found ». Un contrôle sans alerte ne garantit pas l'absence de faille. |
| Essais | 1 606 réussis, 7 ignorés, 0 échec sous Windows 11, y compris les essais qui ouvrent de vraies fenêtres et ceux qui lisent du texte avec le moteur de Windows. Sous Linux, dans un conteneur limité à 4 Go, tous les paquets passent. Sur la forge de développement, une demande de fusion ou un lancement manuel déclenche les essais Linux, les analyses Go pour Linux et Windows et la compilation croisée pour Windows. Sur le dépôt public GitHub, le workflow prévoit des essais Linux et Windows à chaque envoi et pour les demandes de fusion vers main. Dix séances d'essais par fichiers aléatoires de 30 secondes, sur la version 0.2.0 : aucun arrêt du programme. | `go test -count=1 -p 1 -tags "noasm purego" ./...` le 02/01/2027 sur la version 0.6.0, avec `ALCHIDOCS_ESSAI_FENETRES=1`, `ALCHIDOCS_ESSAI_OCR=1` et un second disque NTFS dans `ALCHIDOCS_ESSAI_AUTRE_DISQUE`, sur un poste où le français de Windows est installé. Ces essais couvrent les fenêtres, le moteur français, le diagnostic, le plafond de mémoire et l’arrêt de l’auxiliaire. Sans ces deux variables, les essais correspondants sont ignorés et la liste en est affichée. |
| Signature | **Le programme n'est pas signé.** Windows peut afficher un avertissement au premier lancement. | Autoriser par empreinte SHA-256 (AppLocker, WDAC), reçue par un autre canal que le fichier. |

Empreinte SHA-256 d'`alchidocs.exe` en version 0.6.0, compilé par `build.ps1` à partir de ces sources :

```
729848bf3fa982cdf8242472bf2d35d698c4ac7af9b0d5347b60c23e7908feba
```

Un changement du code change cette empreinte : elle est alors mise à jour ici et dans le [journal](CHANGELOG.md).

## Les limites à connaître

- **Pas de certification, pas de signature.** Windows 10 n'a pas été essayé.
- **Les PDF reçus ne sont pas nettoyés** : avec l'option `--allow-pdf`, un PDF dangereux ressort dangereux.
- **Les formats HEIC, TIFF et PDF sont complexes** : un fichier abîmé ou malveillant peut faire échouer la conversion ou épuiser la mémoire permise. Contrôlez les pages obtenues.
- **Le format HEIC repose sur HEVC, couvert par des brevets.** La bibliothèque utilisée ne donne aucun droit sur eux : voir [licences et distribution](docs/LICENCES-ET-DISTRIBUTION.md).
- 1 000 entrées au plus par lancement (fichiers écartés compris), 512 Mo par fichier, 200 millions de pixels par image, cinq minutes pour assembler un PDF. Avec l’OCR, prévoir en plus un délai de 30 secondes par page et une tentative d’assemblage avec texte de cinq minutes. Le [détail des délais](docs/SERVICE-INFORMATIQUE.md) précise les limites de l’arrêt pendant le décodage.
- La reconnaissance est réservée aux images sous Windows. Elle ne s’applique pas aux PDF reçus.
- Les fichiers Word, Excel et PowerPoint ne sont pas acceptés en entrée. Les sous-dossiers ne sont pas lus.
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
