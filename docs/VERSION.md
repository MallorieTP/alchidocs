# Vérifier une version d’Alchidocs

Le dossier `dist` contient le programme Windows, les licences et, selon la livraison, le programme Linux. Les contrôles sont dans `dist/version`. Demandez aussi la révision exacte des sources utilisée pour compiler. Le programme ne contient pas son numéro de révision.

## Comparer avant d’ouvrir

Obtenez l’empreinte SHA-256 du fichier attendu par un autre canal de confiance. Depuis le dossier qui contient le programme, lancez la commande adaptée au fichier reçu.

```powershell
Get-FileHash -Algorithm SHA256 .\alchidocs.exe
```

```sh
sha256sum alchidocs-linux-amd64
```

Les 64 caractères doivent correspondre à la fois à l’empreinte indépendante et à la ligne du fichier dans `version/SHA256SUMS`. La casse des lettres est sans importance. En cas d’écart, suspendez l’installation. Une empreinte livrée avec le programme ne suffit pas à en établir l’origine.

## Recompiler et comparer

Gardez le fichier reçu à part. Sur Windows 64 bits, utilisez les mêmes sources, Go 1.27.5, PowerShell 7 et les modules de `go.mod` et `go.sum` déjà en cache. Placez Go dans le PATH. Depuis la racine des sources, lancez les commandes suivantes, dans l’ordre.

```powershell
pwsh -NoProfile -File ./build.ps1
pwsh -NoProfile -File ./scripts/version/dossier-version.ps1
pwsh -NoProfile -File ./scripts/version/verifier-reproductible.ps1
```

Comparez l’empreinte du programme recompilé dans `dist` à celle du fichier reçu. La dernière commande compare deux compilations Windows locales avec des caches distincts. Leur accord seul ne vérifie pas le fichier reçu. Pour un exécutable renommé, ajoutez par exemple `-Programme alchidocs-local.exe` à la deuxième commande.

## Lire les contrôles

- `go-version.txt` donne les modules, leurs versions et les options inscrites dans le programme Windows. Dans `composants.cdx.json`, recherchez le nom et la version de chaque composant. Le fichier `LISEZ-MOI-VERSION.txt` précise si CycloneDX a lu les sources ou le programme. À défaut, `composants.txt` liste seulement les modules. Les licences détectées sont des indications.
- `essais.txt` compte les essais et sous-essais Windows et explique les omissions. Un essai ignoré ne prouve rien. `failles.txt` date le contrôle des sources par govulncheck. Cet outil a besoin de sa base. « Non lancé » laisse le risque inconnu. Si le script échoue ou si le fichier de lecture manque, considérez le dossier comme incomplet.
- Lors d’une alerte, comparez les versions touchées aux composants et à la version de Go. Faites contrôler la révision livrée avec une base à jour. Si la faille est atteinte ou si le doute subsiste, suspendez la diffusion et demandez une évaluation. Après correction, refaites les essais, le contrôle et les empreintes.

Le programme n’est pas signé. Ce dossier ne certifie ni l’auteur, ni l’absence de faille, ni le fonctionnement sous Linux. Il ne couvre pas les outils externes installés séparément.
