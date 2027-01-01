# Jusqu’où la mise en page est-elle conservée ?

**Avec des styles explicites, les deux rendus sont proches.** Sur les 18 exemples avec styles, les 1 950 mots extraits restent sur la même page. L’écart maximal entre Alchidocs et LibreOffice est de **0,24 mm** pour le début des mots. La lettre tient sur une page, le titre reste avec le paragraphe suivant et les tableaux répètent leur en-tête.

Deux documents présentent des écarts de plus de 3 mm. **Sans styles**, le texte s’étale davantage dans Alchidocs et descend de ligne en ligne. L’écart atteint **12,18 mm**. Dans le document avec image, **le nuancier est décalé de 3,19 mm vers la gauche** dans Alchidocs. Sa légende reste à moins de 0,15 mm de celle de LibreOffice.

**Word n’a pas servi de référence.** Ces résultats portent sur des documents fictifs produits par le banc. Ils ne permettent pas de promettre le même rendu que Word ni de dispenser de la relecture.

## Résultats du 1er janvier 2027 sous Windows

Alchidocs 0.4.1 expérimental, compilé depuis `c757d2c`, et LibreOffice 26.8.3.1 produisent chacun 29 pages pour 19 documents. Les 38 PDF ont donné 29 planches et 19 relevés. Les formats de page concordent. Les 1 986 mots extraits se retrouvent dans le même ordre, sans ajout, absence ni changement de page. La lettre a aussi été vérifiée sur la planche. L’extraction seule ne permet pas de détecter tous les caractères masqués ou rognés.

Le tableau donne les pages de LibreOffice puis celles d’Alchidocs. Les trois dernières colonnes indiquent en millimètres la distance entre les débuts des mots restés sur la même page. La colonne « 95 % » donne le seuil qui couvre au moins 95 % de ces distances, avant arrondi.

| Document | Pages | Même page / appariés | Médiane | 95 % | Maximum |
|---|---:|---:|---:|---:|---:|
| titres | 2 / 2 | 848 / 848 | 0,15 | 0,21 | 0,24 |
| justification | 1 / 1 | 78 / 78 | 0,10 | 0,18 | 0,19 |
| listes | 1 / 1 | 24 / 24 | 0,10 | 0,13 | 0,13 |
| tableau | 1 / 1 | 19 / 19 | 0,09 | 0,12 | 0,12 |
| inventaire | 4 / 4 | 348 / 348 | 0,08 | 0,11 | 0,12 |
| fusion | 1 / 1 | 19 / 19 | 0,09 | 0,12 | 0,12 |
| pagination | 2 / 2 | 16 / 16 | 0,10 | 0,11 | 0,11 |
| sauts | 3 / 3 | 3 / 3 | 0,10 | 0,10 | 0,10 |
| paysage | 2 / 2 | 5 / 5 | 0,10 | 0,11 | 0,11 |
| montants | 1 / 1 | 11 / 11 | 0,11 | 0,14 | 0,14 |
| image | 1 / 1 | 6 / 6 | 0,14 | 0,14 | 0,14 |
| note | 1 / 1 | 7 / 7 | 0,14 | 0,20 | 0,20 |
| polices | 1 / 1 | 35 / 35 | 0,06 | 0,13 | 0,13 |
| accents | 1 / 1 | 19 / 19 | 0,10 | 0,15 | 0,15 |
| sans-styles | 1 / 1 | 36 / 36 | 6,40 | 11,98 | 12,18 |
| times | 1 / 1 | 36 / 36 | 0,07 | 0,12 | 0,12 |
| mot-long | 2 / 2 | 151 / 151 | 0,11 | 0,15 | 0,16 |
| titre-lie | 2 / 2 | 213 / 213 | 0,03 | 0,15 | 0,19 |
| lettre | 1 / 1 | 112 / 112 | 0,12 | 0,16 | 0,17 |

### Ce que les styles changent

Les 18 documents avec styles définissent Calibri 11 points, 8 points après le paragraphe et un interligne de 259/240, soit environ 1,08. Les titres, listes, tableaux, en-têtes, pieds, notes et légendes emploient leurs styles. Tous les exemples déclarent le mode de compatibilité 15. Le fichier `docProps/app.xml` indique l’origine synthétique du document, sans lui attribuer un nombre de pages calculé par Word.

Dans le premier banc, les 14 documents ne contenaient aucun fichier de styles. Dans `titres`, 194 mots changeaient de page. Avec les nouveaux réglages, les 848 mots gardent leur page. Le convertisseur est inchangé. Plusieurs propriétés ont changé ensemble, dont la taille des titres. On ne peut donc pas attribuer toute la différence à un seul réglage.

- Dans `times`, le corps utilise Times New Roman 12 points et un interligne de 1,5. Les deux premières lignes commencent à 7,30 mm d’intervalle dans LibreOffice et à 7,32 mm dans Alchidocs.
- Dans `mot-long`, la colonne mesure 31,75 mm. Les deux moteurs placent « Électroencéphalo » puis « graphe » sur deux lignes et répètent l’en-tête en page 2. Les deux fragments comptent séparément. Dans `inventaire`, les quatre pages ont respectivement 31, 31, 31 et 15 traits après regroupement dans les deux rendus.
- Dans `titre-lie`, les 33 lignes du registre laissent assez de place pour le titre seul. Les deux moteurs placent le titre et son paragraphe en page 2. En désactivant uniquement la liaison au paragraphe suivant (`w:keepNext` à zéro sur le titre), les deux laissent le titre en page 1.
- Dans `pagination`, le mot « Page » commence à 280,88 mm du haut dans les deux rendus, sur les deux pages. Dans `note`, le texte de la note commence à 268,49 et 268,39 mm du haut.

### Les deux cas à surveiller, par ordre d’utilité

1. **Prévenir quand les styles manquent.** Un logiciel qui fabrique un DOCX peut omettre la partie des styles. En l’absence de `w:docDefaults`, la règle d’OOXML sur les valeurs par défaut du document laisse à l’application le choix des réglages non spécifiés. Elle n’impose pas le modèle Calibri 11 de ce banc. Le texte de la norme n’a pas pu être consulté hors ligne.

   Dans `sans-styles`, une lecture complémentaire du premier caractère avec PDFium indique Calibri 11 points pour LibreOffice et Carlito 12 points pour Alchidocs. Dès la première ligne, « commune » commence 4,90 mm plus à droite. Entre les deux premiers « Le » du même paragraphe, on mesure 4,74 mm contre 6,00 mm. Jusqu’au paragraphe suivant, on mesure 4,74 mm contre 8,82 mm. Alchidocs ajoute donc environ 2,82 mm au changement de paragraphe. Sur 36 mots, 26 dépassent 3 mm. Le dernier « accès » est décalé de 2,70 mm vers la droite et de 11,87 mm vers le bas. Un avertissement sur le risque de décalage serait utile même si le document tient sur une page.

2. **Vérifier le placement des images insérées dans le texte.** Dans `image`, le bord gauche du nuancier commence à 28,59 mm dans LibreOffice et à 25,40 mm dans Alchidocs. Les deux images mesurent environ 60 × 30 mm. Quand on fixe à zéro les quatre distances au texte de `wp:inline` (`distL`, `distR`, `distT`, `distB`), les deux bords gauches reviennent à 25,40 mm. La différence vient donc du traitement des distances omises. Il reste à comparer avec Word avant de décider quel placement corriger.

Les deux contre-essais sur le titre et l’image sont ponctuels et exclus du tableau. Pour les autres exemples, les mesures ne justifient pas de modifier le moteur. La prochaine vérification utile serait de comparer ces cas à des PDF exportés par Word avec les mêmes polices.

## Rejouer la comparaison avec LibreOffice

Depuis la racine du dépôt sous Windows 64 bits, utiliser Python 3, Go 1.27.5 avec les modules déjà en cache et LibreOffice avec sa bibliothèque PDFium. Prévoir au moins 1 Gio libre dans le dossier temporaire du système et un dossier de sortie **nouveau**, hors du dépôt, dont le parent existe. Les mesures publiées ont été rejouées le même jour avec la commande ci-dessous, après les dernières corrections du banc : les 19 lignes du tableau sont identiques. Le banc compile hors ligne, sans CGO, un paquet à la fois. Dans les deux modes, le banc crée un espace de travail dans le dossier temporaire du système. Il vérifie que ce dossier se trouve hors du dépôt et dispose de suffisamment de place. Il retire l’espace de travail, y compris le cache Go, même après une erreur traitée.

~~~powershell
python -B -s scripts/banc-rendu/banc.py --sortie ..\planches-rendu
~~~

Chaque document de `documents.py` est fabriqué sur place. Le banc appelle le programme réel avec `--bureau --in … --out … --json`. Il accepte un avertissement seulement si le bilan et le dossier confirment un seul PDF et aucun refus. LibreOffice ouvre uniquement les exemples fictifs, un à la fois, sans fenêtre et avec un profil jetable distinct. Au bout de 120 secondes, le banc arrête uniquement le processus qu’il a lancé. Une mesure impossible donne un code de sortie non nul. Il faut vérifier que les 19 relevés sont présents.

Chaque planche PNG montre LibreOffice à gauche et Alchidocs à droite à la même échelle, à 108 points par pouce. Un côté gris indique une page absente. Chaque relevé JSON contient les deux mesures page par page.

- `format_mm` donne la largeur et la hauteur lues avec pdfcpu. Pour ces exemples, PDFium fournit le texte, les positions, les objets et les vues des pages. Une autre version de LibreOffice peut exposer des fonctions différentes.
- `mots` donne le texte et les coordonnées en millimètres du coin supérieur gauche du premier caractère, depuis le haut gauche de la page. Les espaces séparent les mots. Les caractères sont normalisés en NFC, avec la casse et la ponctuation. `fin` reprend les dix derniers mots extraits au plus. Un pied de page peut être extrait avant le corps du texte.
- `absents` et `ajoutés` comparent les occurrences. Le banc aligne les suites communes avec SequenceMatcher puis associe les occurrences restantes du même mot dans l’ordre. `hors_ordre` compte ces dernières associations. Les répétitions rendent certaines correspondances incertaines. L’ordre extrait ne garantit pas la bonne association des colonnes.
- `pages` associe à chaque mot de référence son numéro de page et celui obtenu, ou `null` si le mot manque. `positions_mm` donne la médiane, le seuil qui couvre au moins 95 % des distances et le maximum sur la même page. La distance est mesurée en ligne droite. `toutes_positions_mm` inclut les changements de page en superposant les origines. Une série vide donne `null`.
- `traits_mm` et `images_mm` donnent la gauche, le haut, la largeur et la hauteur des objets directs de la page. Un tracé d’au moins 5 mm et d’au plus 1,5 mm d’épaisseur est retenu. Les segments alignés qui se touchent à 0,1 mm près sont réunis. Un filet de note peut aussi être compté. Une grille dessinée d’un seul bloc ou un objet imbriqué peut échapper à la mesure. La boîte d’une image ne garantit ni ses couleurs ni son contenu.

## Mesurer les traces de Word sans publier le contenu

Préparer un dossier local de documents autorisés et remplacer le dossier d’exemple. Ce mode utilise seulement Alchidocs et `pdftotext -layout -enc UTF-8`. Il ne lance ni Word ni LibreOffice.

~~~powershell
python -B -s scripts/banc-rendu/banc.py --traces ..\documents-a-mesurer
~~~

Seuls les fichiers DOCX du premier niveau sont examinés, hors liens symboliques. Le bilan ne contient que des compteurs. `documents` compte les fichiers examinés. `anciens` écarte les documents qui déclarent une application autre que Microsoft Word, Microsoft Office Word ou Microsoft Macintosh Word. `sans_traces` compte ceux sans nombre de pages positif ni repère. `mesurés` compte les documents dont le PDF a été lu et comparé, même si le nombre de pages attendu est inconnu. Il est égal à la somme des quatre compteurs de `pages`.

Le total `erreurs` est la somme de trois compteurs. Chaque document en échec ne compte qu’une fois.

- `refus` compte les entrées explicitement écartées par le convertisseur, sans PDF produit.
- `lecture` compte les fichiers indisponibles ou illisibles, les dépassements des limites de taille et les échecs de lecture du PDF.
- `incidents` compte les autres échecs, par exemple un PDF impossible à écrire, un délai de conversion dépassé ou une réponse illisible du programme.

Le code de sortie vaut 1 si au moins un document a échoué. Un incident général donne seulement un compteur d’erreur et le code 2.

Les quatre nombres de `pages` puis de `débuts` comptent, dans cet ordre, les résultats **exacts, à une page près, plus loin et indéterminés**. Le premier groupe porte sur les documents, le second sur les débuts de page notés par Word.

Le banc lit `Pages` dans `docProps/app.xml` et relève les repères `lastRenderedPageBreak` du corps. Il attend un repère par page après la première. Si le nombre de repères ne concorde pas avec le nombre de pages déclaré, le banc compare les nombres de pages et classe tous les repères présents comme indéterminés. Si le nombre de pages manque, seule la comparaison des nombres de pages reste indéterminée. Le banc numérote alors les repères à partir de la page 2, comme lorsque les nombres concordent.

Pour retrouver un début de page, le banc cherche les huit premiers mots qui suivent le repère ou tous les mots disponibles s’il y en a moins. La suite entière doit correspondre et commencer sur une seule page du PDF. Un repère vide, absent du texte extrait, ambigu ou contredit par la suite reste indéterminé. Un appel de note collé à un mot ou une césure peut empêcher la comparaison. Des propriétés anciennes peuvent fausser le résultat. L’absence de nom d’application ne prouve pas l’origine des traces.

Le banc limite la lecture à 20 Mio par document et 16 Mio par partie XML lue. Pour chaque document, il lit les traces et lance la conversion sur la même copie temporaire à nom neutre, hors du dépôt. Cette copie et le PDF sont retirés après chaque document, y compris en cas d’erreur traitée. Le texte extrait reste en mémoire. Un arrêt brutal du poste peut laisser des fichiers temporaires. Ce nettoyage ne constitue pas un effacement sécurisé.

## Contrôler le banc

~~~powershell
python -B -s -m unittest discover -s scripts/banc-rendu
~~~

Pour vérifier aussi la confidentialité avec les exécutables réels, lancer séparément la commande suivante. Elle recompile le programme dans un dossier temporaire.

~~~powershell
python -B -s scripts/banc-rendu/test_banc.py
~~~

Les essais couvrent notamment les mots manquants, les inversions, les changements de page, les débuts ambigus, les traces partielles et le nettoyage après une erreur simulée. Un contrôle supplémentaire avec le vrai programme et Xpdf a retrouvé un repère artificiel sur la page 2 d’un document de deux pages. Le mot témoin n’est apparu ni dans les sorties capturées ni dans un fichier de résultat. Un autre contrôle avec trois fichiers fictifs a donné une mesure, un refus pour un paquet incomplet et une erreur de lecture pour un fichier vide. Aucun document privé ni document enregistré par Word n’a été mesuré. Ce contrôle vérifie le fonctionnement du banc, sans établir la fidélité à Word.
