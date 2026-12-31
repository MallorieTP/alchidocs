# Recette de construction et essais

Le [générateur](../scripts/fixtures/main.go) produit **17 fichiers** de test synthétiques, dont 16 non vides et `vide.jpg` (0 octet), utilisé pour tester le cas d'un fichier vide. Le fichier vide a lui aussi une empreinte SHA-256. Pour comparer deux générations, vérifiez les 17 noms et leurs 17 empreintes. Le générateur utilise Go et FFmpeg avec l'encodeur libwebp pour `image.webp`.

Le test de mémoire HEIC 10 bits utilise `tuiles-10bits-debut.heic`. Le générateur conserve l'en-tête et omet les données média pour cet essai.

Le JPEG `tourne.jpg` porte une orientation EXIF 6. Pour `iphone-debout.heic`, le générateur tourne les pixels avant encodage. Les [tests de portrait](../internal/imgload/load_test.go) vérifient les dimensions et la position des motifs rouge et bleu. La lecture d'une boîte HEIC `irot` reste à tester.

## Essai Windows du 30 décembre 2026

Le contrôle couvre le passage d'un fichier entre volumes, les collisions sans remplacement, les refus ou états incertains après publication d'une copie, l'arrêt du lot et l'arrêt de la surveillance. Le scénario de retrait indéterminé ne déclenche ni nouveau déplacement ni suppression automatique d'un nom résiduel. Voir [le guide utilisateur](UTILISATION.md) pour le contrôle manuel avant toute relance.

Windows/amd64, Go 1.27.5, code de `464d0d7`, dépendances en cache, sans téléchargement. Les 17 fichiers synthétiques étaient présents. Faute de FFmpeg dans le PATH, le générateur a utilisé un adaptateur local via `--ffmpeg` pour encoder uniquement `image.bmp` en `image.webp` avec libwebp sans perte. Cet adaptateur n'est pas fourni. Pour rejouer avec FFmpeg, suivez le [README](../README.md) pour la génération, puis exécutez dans PowerShell à la racine du dépôt :

```powershell
$env:GOTOOLCHAIN = 'local'
$env:GOPROXY = 'off'
$env:GOMAXPROCS = '2'
$env:GOFLAGS = '-mod=readonly -v'
go test ./...
```

**825 réussites, 12 cas ignorés, 0 échec** sur 15 paquets testés, 3 sans tests. Le décompte inclut les sous-tests et leurs parents, une ligne par résultat `--- PASS:`, `--- SKIP:` ou `--- FAIL:`, indentation comprise. Les cas ignorés dépendent de l'environnement :

- 5 cas de sensibilité à la casse et 1 création de lien symbolique refusés par Windows.
- 2 essais sur un second disque sans dossier désigné et 2 essais de fenêtres sans activation explicite.
- 1 jeu de documents bureautiques synthétiques distinct absent et 1 essai LibreOffice facultatif non activé.

Aucun test ignoré faute d'image ou de FFmpeg. Les essais de déplacement entre disques sont simulés. Ils ne garantissent pas l'intégrité en cas d'écritures concurrentes.

Rejouer les tests ciblés après avoir généré les fixtures selon le README :

```sh
go test -count=1 -p 1 -tags 'noasm purego' ./internal/run ./internal/watch
go vet -tags 'noasm purego' ./internal/run ./internal/watch
```

Les mêmes commandes Go s'utilisent dans PowerShell. Le test de première utilisation du [guide](UTILISATION.md) a produit un PDF d'une page depuis une image JPEG fictive sur Windows/amd64, avec l'original inchangé. Aucun lancement de surveillance réelle, fichier de tiers, publication de binaire ou usage professionnel n'a été validé par cette recette.
