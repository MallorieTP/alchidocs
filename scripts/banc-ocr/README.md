# Mesurer le texte extrait des PDF

## Résultats du 31 décembre 2026 sous Windows

Les dix pages fictives de chaque série contiennent au total 5 694 caractères après normalisation des espaces. Les trois champs sont le numéro de dossier, le numéro de facture et le montant avec le signe euro. Les photos sont simulées.

| Condition | Trois champs avant | Erreurs avant | Trois champs après | Erreurs après |
|---|---:|---:|---:|---:|
| Scan à 300 points par pouce | 10/10 | 8 (0,14 %) | 10/10 | 8 (0,14 %) |
| Scan à 150 points par pouce | 10/10 | 15 (0,26 %) | 10/10 | 15 (0,26 %) |
| Scan à 150 points par pouce incliné de 3° | 10/10 | 42 (0,74 %) | 10/10 | 42 (0,74 %) |
| Photo nette de 12 mégapixels | 10/10 | 8 (0,14 %) | 10/10 | 8 (0,14 %) |
| Même photo inclinée de 5° | 9/10 | 5 (0,09 %) | 9/10 | 5 (0,09 %) |
| Photo peu contrastée | 8/10 | 209 (3,67 %) | 10/10 | 12 (0,21 %) |
| Photo légèrement floue | 10/10 | 15 (0,26 %) | 10/10 | 15 (0,26 %) |
| Photo très floue | 0/10 | 5 534 (97,19 %) | 0/10 | 5 139 (90,25 %) |
| Photo réduite à 2 mégapixels | 10/10 | 10 (0,18 %) | 10/10 | 10 (0,18 %) |
| Scan à 150 points par pouce couché à 90° | 10/10 | 15 (0,26 %) | 10/10 | 15 (0,26 %) |

Les images sont fabriquées avec les polices et les réglages d’affichage du poste : elles ne sont pas toujours identiques à l’octet d’un passage à l’autre. Trois passages du même jour ont donné les mêmes chiffres partout, sauf sur les lignes les plus dégradées, où le premier passage différait des deux suivants : 215 puis 209 et 209 erreurs pour la photo peu contrastée avant traitement ; 5 530 puis 5 534 et 5 534, et 5 158 puis 5 139 et 5 139, pour la photo très floue. Le tableau donne le dernier passage.

Le contraste apporte le gain le plus utile. Le renforcement des contours laisse la photo très floue inexploitable pour les trois champs. Mieux vaut reprendre la photo.

La mesure des trois champs utilise `pdftotext -layout -enc UTF-8`. Chacun doit être présent en entier sur la même page, avec la bonne casse, la ponctuation et les séparateurs. La mesure par caractère décode le texte invisible du PDF, projette les mots dans le sens des lignes, regroupe les centres à moins de 0,8 hauteur médiane puis trie les mots de gauche à droite. Elle additionne insertions, suppressions et substitutions et divise par la longueur totale des dix textes attendus. Les deux mesures normalisent les caractères en NFC et les espaces successifs en un seul espace.

Ces mesures peuvent diverger. Aucune mesure ne garantit la bonne association des colonnes.

## Rejouer le banc

Depuis la racine du dépôt sous Windows, avec Go 1.27.5 et ses modules en cache, la reconnaissance française de Windows, Python 3, Windows PowerShell et `pdftotext`, lancer la commande suivante.

~~~powershell
python -B scripts/banc-ocr/banc.py
~~~

Prévoir au moins 1 Gio libre et un cache de compilation accessible en écriture. Le banc utilise un seul dossier temporaire sous ce dossier, retiré en fin d’essai. Les options `--phase avant` et `--phase apres` permettent de mesurer séparément les deux versions. Le passage complet utilise les mêmes 100 images pour les deux versions.

- PowerShell et les polices locales servent uniquement à fabriquer les images avec `Pages.cs`. Les documents de `pages.py` utilisent des caractères de 10 à 12 points. Les scans sont des PNG de 2 480 × 3 508 ou 1 240 × 1 754 pixels.
- Les photos partent d’une page de 3 000 × 4 000 pixels avec une légère perspective. Chaque variante modifie une seule condition avant l’enregistrement en JPEG de qualité 90. L’inclinaison est de 5°, le contraste réduit ramène les gris entre 156 et 204, le flou utilise une moyenne sur 5 × 5 ou 13 × 13 pixels. La petite photo est réduite à 1 224 × 1 632 pixels à partir de la photo nette. Elle ne représente pas une photo floue ou recompressée plusieurs fois.
- Les deux versions lancent `alchidocs.exe --ocr` et conservent le choix de l’orientation et le redressement. Seul le témoin fixe `alchidocs/internal/ocr.baseline=avant` à la compilation pour désactiver le nouveau traitement du contraste et des contours. Le banc contrôle les compteurs puis compare les octets des 100 flux image du dernier passage à ceux d’une conversion sans OCR.
- Il vérifie aussi un appel MCP local, la surveillance avec rangement et un PDF de deux pages. Le moteur, les polices et le lecteur installés peuvent influencer les résultats. Aucun document réel n’est nécessaire.
