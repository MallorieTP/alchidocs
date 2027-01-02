# Première utilisation locale (fichiers fictifs uniquement)

Ce dépôt public contient les sources d'un candidat expérimental. Aucune installation, image Docker ou version professionnelle n'est fournie. L'application historique convertit des images en PDF. Le catalogue peut décrire d'autres routes sans les rendre exécutables : ne pas confondre plan, laboratoire et conversion disponible.
[Alchidocs Bureautique](BUREAUTIQUE.md) est un second programme expérimental pour les images et les documents Word (.docx et .docm). Sa diffusion reste suspendue.

## Déposer les fichiers

Placez les images d’essai dans un dossier à part. Au double-clic, le mode images est sélectionné. Les PDF reçus restent en place. Les images converties sont déplacées dans `Traités` par défaut. Les commandes ci-dessous laissent aussi les images d’origine en place.

Si vous déposez uniquement des PDF, le programme propose Excel quand il reconnaît un tableau quadrillé dans les dix premières pages du premier PDF en deux secondes. Sinon, il propose Word. Vous pouvez changer dans la fenêtre. Un PDF inaccessible reste dans le bilan, les autres sont traités. Si la détection n’a pas libéré le fichier, le programme attend au plus deux secondes supplémentaires au lancement de la conversion, puis s’arrête sans convertir.

En cas d’arrêt, le bilan conserve les fichiers déjà créés, les omissions et les sorties à vérifier. Vérifiez les deux chemins indiqués en cas de publication incertaine avant de relancer.

## Reprendre le texte dans Word

Choisissez **PDF → Word (modifiable)** ou lancez cette commande pour un planning d’entretien.

```text
alchidocs --word --in entretien.pdf --out documents --json
```

Objectif : même page, même ligne, même texte. Le document utilise Times New Roman. Les signes absents de cette police (☐, →, emoji) prennent une police de symboles de Windows. Les liens internes et les signets ne sont pas repris. La présentation peut donc changer. Le bilan signale les omissions et les pages sans texte repris. Les scans ne sont pas lus. Sans texte repris, aucun document n’est créé. L’original reste en place.

Le 02/01/2027, 19 PDF fictifs produits avec Edge, LibreOffice et Microsoft Word ont été convertis en DOCX (57 pages). Microsoft Word pour Windows (version 16.0.14334) a ouvert ces documents sans réparation et les a réenregistrés en PDF. 1 908 lignes sur 1 909 ont gardé la même page, le même rang et le même texte. La dernière est un titre écrit avec une police Type3, remplacé par des □ et signalé dans le bilan. Ces résultats ne valent que pour ces exemples. Les PDF produits sur Mac n’ont pas été essayés.

## Reprendre un tableau dans Excel

Choisissez **PDF → Excel (tableaux)** sous Windows. Indiquez un dossier de sortie distinct. Les autres réglages de conversion ne servent pas. Pour essayer les pages 2 à 4 et 7 d’un relevé fictif, utilisez la commande suivante.

```text
alchidocs --excel --in temperatures.pdf --out classeurs --pages 2-4,7 --json
```

Le PDF doit contenir du vrai texte et un quadrillage. Un scan ne convient pas. Indiquez le vrai dossier d’entrée, les jonctions sont refusées. La conversion Excel ne mémorise aucun réglage. Vérifiez les valeurs et leur colonne dans le PDF, même si le bilan ne signale aucun refus. Le bilan JSON donne les nombres de tableaux et de lignes par PDF. Les motifs de refus figurent dans `files[].issues`. La page 0 désigne le document entier.

Si l’en-tête du tableau n’est pas répété à chaque page, chaque page donne une feuille.

Le 02/01/2027, les essais ont porté sur 18 PDF quadrillés fictifs produits avec LibreOffice, Microsoft Edge et ReportLab, plus six PDF quadrillés produits avec Microsoft Excel. Toutes les cases ont été comparées à la source, sans écart sur ces exemples. Les PDF produits sur Mac n’ont pas été essayés. Les exemples couvrent le stock d’atelier, les relevés de température, le planning d’entretien et les effectifs de bibliothèque, avec aussi des cellules fusionnées et de petits caractères.

## Essayer un PDF, sans ranger les originaux

Suivez les instructions du [README](../README.md) pour préparer `testdata` une seule fois et compiler le programme. Cette procédure ne doit jamais être lancée dans un dossier de données de travail. Utiliser une nouvelle copie de recette pour la répéter, ne pas effacer un dossier existant.

Windows (PowerShell), après compilation locale :

```powershell
New-Item -ItemType Directory -Path essai-entree,essai-sortie -ErrorAction Stop
Copy-Item -LiteralPath testdata/petit.jpg -Destination essai-entree/petit.jpg
$avant = (Get-FileHash essai-entree/petit.jpg -Algorithm SHA256).Hash
.\dist\alchidocs.exe --in essai-entree/petit.jpg --out essai-sortie --group no --quality original --json
if ($LASTEXITCODE -ne 0) { throw 'Lire le bilan avant toute nouvelle tentative.' }
if ((Get-FileHash essai-entree/petit.jpg -Algorithm SHA256).Hash -ne $avant) { throw 'Original différent.' }
Get-ChildItem essai-sortie -File
```

Linux 64 bits, après compilation locale avec `CGO_ENABLED=0 go build -buildvcs=false -tags "noasm purego" -trimpath -ldflags "-s -w -buildid= -X alchidocs/internal/cli.Version=0.5.0" -o dist/alchidocs-linux-amd64 ./cmd/alchidocs` :

```sh
set -e
mkdir essai-entree essai-sortie
cp testdata/petit.jpg essai-entree/petit.jpg
sha256sum essai-entree/petit.jpg > essai-entree.sha256
./dist/alchidocs-linux-amd64 --in essai-entree/petit.jpg --out essai-sortie --group no --quality original --json
sha256sum -c essai-entree.sha256
ls essai-sortie
```

Si la commande termine avec une erreur, **arrêter la recette** et lire le bilan avant de relancer. Le PDF neuf doit contenir une page du motif fictif. Sans `--done` ni `--errors`, la commande CLI ne demande pas le rangement des originaux. Ne pas utiliser le double-clic, le glisser-déposer, le MCP ou la surveillance comme substitut : leurs options et leur gestion des originaux diffèrent. Sous Windows, le double-clic et le glisser-déposer utilisent les réglages `alchidocs.ini` et peuvent déplacer des originaux même sans paramètres de ligne de commande.

## Chercher du texte dans le PDF sous Windows

Au double-clic, cochez **Rendre le texte cherchable (OCR)**. La case est décochée au départ. Le fichier personnel `alchidocs.ini` retient ce choix avec `ocr = oui` ou `ocr = non`. Les autres modes demandent une activation explicite. Ajoutez `--ocr` en ligne de commande ou en surveillance. Dans les deux outils MCP, passez `"ocr": true`.

Pour tester sur des images fictives contenant du texte, laissez les originaux en place et choisissez une sortie libre.

~~~powershell
.\dist\alchidocs.exe --in essai-entree --out essai-ocr --ocr --json
~~~

Microsoft réserve la prise en charge officielle de Windows.Media.Ocr aux applications de bureau ayant une identité de paquet. Alchidocs portable ne possède pas cette identité. La reconnaissance peut fonctionner sur votre poste, sans bénéficier de cette prise en charge officielle.

Sous Windows, ouvrez PowerShell dans le dossier du programme et lancez `.\alchidocs.exe --diagnostic` pour essayer la lecture de « PLAN 4512 ». La comparaison ignore les espaces. Si le français ou le moteur manque, le programme avertit et fabrique les PDF sans texte (code 1 pour une conversion ponctuelle réussie avec avertissement). Aucune autre langue ne prend le relais.

Sous Linux, une demande de reconnaissance donne également des PDF sans texte avec un avertissement. Au double-clic, le programme conserve votre réglage pour les utilisations suivantes.

**Texte cherchable, à vérifier sur l’image.** Ouvrez le PDF, cherchez une référence, puis copiez le montant et comparez-le au scan. Une photo floue, un tableau, les accents et les caractères absents de la police peuvent fausser le résultat. Dans un texte partiellement conservé, un caractère non représentable devient « ? ». Si aucun caractère visible ne peut être conservé, seule l’image est ajoutée. La sélection peut déborder des mots. Les PDF reçus ne passent pas par la reconnaissance.

Le bilan indique pour chaque PDF combien de pages ont reçu du texte (`made[].ocr.read`), combien n’ont donné aucun mot (`empty`), combien ont échoué (`failed`) et combien sont restées sans traitement (`skipped`). Parmi les pages avec texte, `preserved` compte celles dont tous les caractères ont été conservés et `partial` celles dont le texte a été en partie remplacé. Les pages où aucun caractère utile ne pouvait être conservé sont comptées à part dans `unsearchable`. Le compteur `replaced` indique le nombre de caractères non représentables, y compris sur ces pages et même après un repli sans texte. Parmi les pages en échec, `insert_failed` compte celles dont le texte utilisable n’a pas pu être ajouté au PDF. Elles ne sont pas comptées dans `read`. Un PDF reçu seul n’a pas de bilan OCR. Dans un document mixte, seules les pages issues d’images sont comptées.

La fenêtre résume les grands lots. Le suivi CSV conserve ses six colonnes et répète le bilan dans `raison` pour chaque original converti. La surveillance l’inscrit dans le journal. Même si la commande réussit, vérifiez les compteurs avant d’utiliser le texte.

En cas de panne pendant la lecture, l’image reste dans le PDF. Après trois échecs de suite ou si le français disparaît pendant la surveillance, la lecture est suspendue jusqu’à la prochaine série de documents, même si la surveillance découpe la série en plusieurs lots. Quand le document atteint sa limite de texte, les pages restantes sont conservées sans lecture. Chaque mot transmis à l’étape d’ajout du texte dans le PDF est limité à 4 096 octets en UTF-8. Si un seul mot dépasse cette limite ou si le programme ne peut pas placer le texte sur la page, le bilan en précise la cause. Si l’ajout du texte échoue, le programme avertit et refait le PDF entier sans reconnaissance, en conservant toutes les images. Le rangement prévu pour les images converties reste actif.

Pour photographier une page, cadrez-la de face, gardez la résolution d’origine et contrôlez la mise au point. Sur les [dix exemples simulés](../scripts/banc-ocr/), les trois champs sont retrouvés ensemble sur dix photos nettes, neuf photos inclinées de 5° et aucune photo très floue. La version réduite à deux mégapixels part d’une image nette et bien cadrée. Une petite photo reçue après plusieurs compressions peut donner un résultat différent.

## Que faire si un lot d’images s’interrompt ?

Le bilan `--json` contient `made` (PDF déclarés créés et leurs sources), `skipped` (fichiers laissés de côté) et `warnings` (avertissements). Un PDF peut avoir été créé alors que le rangement de son original a échoué. Un code de sortie du programme égal à 0 indique un lot sans avertissement ou fichier laissé de côté ; 1 indique au moins un problème. Un autre code non nul indique un échec ou une erreur d'usage selon le mode. Ce n'est pas une garantie de sécurité ni de fidélité.

En particulier, après un déplacement incomplet ou dont le résultat ne peut être confirmé :

- Le programme conserve les noms résiduels signalés dans l'avertissement au lieu de recommencer le déplacement ou de supprimer automatiquement une copie potentiellement utile. Les PDF précédemment créés restent à examiner.
- Le lot en cours s’arrête. Si la surveillance était active, elle s’arrête avec un résultat non nul. Un redémarrage immédiat est possible. Si une reprise reste en attente, la surveillance attend le retour du dossier `Erreurs`. Si la note annoncée manque ou si un nom marqué est présent en entrée, elle demande une vérification manuelle sans déplacer les pages du groupe. Si le journal signale une note abîmée, suivez les consignes de reprise.
- Lisez les noms indiqués dans le bilan ou le journal. Ne supprimez, ne renommez et ne déplacez automatiquement aucun des fichiers signalés. Gardez les copies et vérifiez lesquelles existent, leur taille, leur contenu, leur empreinte SHA-256 si elles sont lisibles, et les droits des dossiers. Vérifiez le PDF indépendamment. Si le résultat demeure incertain, laissez les fichiers en place et demandez une assistance.
- Une fois la situation comprise, réalisez une nouvelle recette dans des dossiers fictifs séparés, sans réintroduire un document déjà traité par erreur. Ne relancez ni un lot entier ni une surveillance à l'aveugle.

## Limites du rangement

Le programme contrôle toutes les pages avant de les ranger dans `Traités` ou `Erreurs`. Si une page bloque le rangement, un avertissement la nomme. Le PDF déjà créé reste disponible. Le programme tente de remettre les pages déjà déplacées sous leur nom d'origine, sans remplacer de fichier. Si le résultat est incertain, il s'arrête pour une vérification manuelle.

Sous Windows, un fichier peut contenir des données supplémentaires appelées flux nommés. Entre deux disques, le programme reprend la marque « venu d'Internet » si la destination le permet. Si elle ne l’accepte pas, le rangement continue. Le programme copie et vérifie les autres flux, dans la limite de 64 flux et de 64 Mio au total par fichier. Si la destination refuse ces flux ou si une limite est dépassée, l'original reste en place. La copie reprend si possible la date de modification et les attributs.

Le programme fait des contrôles de déplacement sans remplacement et vérifie une copie avant d'essayer de retirer l'original lorsqu'un déplacement entre volumes nécessite une copie. Cela ne constitue pas un système de sauvegarde, une transaction multi-fichiers, une garantie contre une coupure de courant ou un autre processus modifiant des fichiers au même moment. Travaillez dans des dossiers non partagés en écriture et ne testez jamais sur l'unique exemplaire d'un document.

## Formats et suites

L'aide (`--help`) décrit les paramètres du CLI ; `--capabilities` et `--plan` sont consultatifs. Par exemple, `--plan png pdf pdf` décrit le chemin historique sans convertir de fichier. Les extensions d'images reconnues par le code incluent JPEG/JFIF, PNG, GIF, BMP, TIFF, WebP et HEIC/HEIF ; chaque variante doit être validée par le décodeur. Le laboratoire Docker accepte seulement des PNG/JPEG fictifs (voir [Docker local](DOCKER-LOCAL.md)). PDF reçu, documents protégés, Office, OCR de PDF reçus, reconstruction et services distants ne font pas partie de cette recette : n'essayez pas d'en lever les barrières.

Voir [les preuves et limites des tests](RECETTE.md), [la politique de sécurité](../SECURITY.md) et [les licences](LICENCES-ET-DISTRIBUTION.md).
