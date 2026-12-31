# Première utilisation locale (fichiers fictifs uniquement)

Ce dépôt public contient les sources d'un candidat expérimental. Aucune installation, image Docker ou version professionnelle n'est fournie. L'application historique convertit des images en PDF. Le catalogue peut décrire d'autres routes sans les rendre exécutables : ne pas confondre plan, laboratoire et conversion disponible.

## Déposer les fichiers

Placez les images d’essai dans un dossier à part. **Au double-clic, Alchidocs ne convertit que les images. Les PDF reçus restent en place.** Les images converties sont déplacées dans `Traités` par défaut. Les commandes ci-dessous laissent aussi les images d’origine en place.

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

Linux 64 bits, après compilation locale avec `go build -buildvcs=false -tags "noasm purego" -trimpath -ldflags "-s -w -buildid= -X alchidocs/internal/cli.Version=0.3.0" -o dist/alchidocs-linux-amd64 ./cmd/alchidocs` :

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

## Que faire si un lot s'interrompt ?

Le bilan `--json` contient `made` (PDF déclarés créés et leurs sources), `skipped` (fichiers laissés de côté) et `warnings` (avertissements). Un PDF peut avoir été créé alors que le rangement de son original a échoué. Un code de sortie du programme égal à 0 indique un lot sans avertissement ou fichier laissé de côté ; 1 indique au moins un problème. Un autre code non nul indique un échec ou une erreur d'usage selon le mode. Ce n'est pas une garantie de sécurité ni de fidélité.

En particulier, après un déplacement incomplet ou dont le résultat ne peut être confirmé :

- Le programme conserve les noms résiduels signalés dans l'avertissement au lieu de recommencer le déplacement ou de supprimer automatiquement une copie potentiellement utile. Les PDF précédemment créés restent à examiner.
- Le lot en cours s'arrête ; si la surveillance était active, elle s'arrête avec un résultat non nul. Il n'y a pas de reprise automatique dans cette session. **Le prochain lancement n'est pas bloqué par un verrou persistant.**
- Lisez les noms indiqués dans le bilan ou le journal. Ne supprimez, ne renommez et ne déplacez automatiquement aucun des fichiers signalés. Gardez les copies et vérifiez lesquelles existent, leur taille, leur contenu, leur empreinte SHA-256 si elles sont lisibles, et les droits des dossiers. Vérifiez le PDF indépendamment. Si le résultat demeure incertain, laissez les fichiers en place et demandez une assistance.
- Une fois la situation comprise, réalisez une nouvelle recette dans des dossiers fictifs séparés, sans réintroduire un document déjà traité par erreur. Ne relancez ni un lot entier ni une surveillance à l'aveugle.

## Limites du rangement

Entre deux disques, la copie conserve le contenu du fichier et, si le disque de destination le permet, sa date de modification, ses attributs et la marque « venu d'Internet ». **Les autres flux de données NTFS ne sont pas copiés.** Si ces flux comptent pour vous, gardez l'original sur son disque.

Le programme fait des contrôles de déplacement sans remplacement et vérifie une copie avant d'essayer de retirer l'original lorsqu'un déplacement entre volumes nécessite une copie. Cela ne constitue pas un système de sauvegarde, une transaction multi-fichiers, une garantie contre une coupure de courant ou un autre processus modifiant des fichiers au même moment. Travaillez dans des dossiers non partagés en écriture et ne testez jamais sur l'unique exemplaire d'un document.

## Formats et suites

L'aide (`--help`) décrit les paramètres du CLI ; `--capabilities` et `--plan` sont consultatifs. Par exemple, `--plan png pdf pdf` décrit le chemin historique sans convertir de fichier. Les extensions d'images reconnues par le code incluent JPEG/JFIF, PNG, GIF, BMP, TIFF, WebP et HEIC/HEIF ; chaque variante doit être validée par le décodeur. Le laboratoire Docker accepte seulement des PNG/JPEG fictifs (voir [Docker local](DOCKER-LOCAL.md)). PDF reçu, documents protégés, Office, OCR, reconstruction et services distants ne font pas partie de cette recette : n'essayez pas d'en lever les barrières.

Voir [les preuves et limites des tests](RECETTE.md), [la politique de sécurité](../SECURITY.md) et [les licences](LICENCES-ET-DISTRIBUTION.md).
