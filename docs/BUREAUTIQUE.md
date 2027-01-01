# Alchidocs Bureautique

**Images et documents Word → PDF (expérimental)**

Sur Windows 64 bits, le second programme ajoute uniquement les fichiers `.docx` et `.docm`. La diffusion reste suspendue. Utilisez des exemples fictifs et comparez toutes les pages avant de conclure à la fidélité du rendu.
Consultez les [mesures du rendu Word](../scripts/banc-rendu/README.md) pour comparer les pages et les positions du texte.

**Pourquoi exclure Excel et PowerPoint ?** Un classeur peut perdre des cellules ou des pages (B1), révéler des chiffres masqués par la mise en forme (B5) ou perdre des dessins et des données de graphique sans signal complet (B6). Un tableau PowerPoint trop large peut disparaître alors que la diapositive reste présente (B7). Le signal testé précédemment a aussi refusé six classeurs ordinaires selon le pilote. Exportez ces documents en PDF depuis leur application.

En mode mixte, le programme refuse `.xlsx`, `.xlsm`, `.pptx`, `.pptm`, `.doc`, `.xls` et `.ppt` avant de lire leur contenu pour la conversion. Il indique le motif dans le bilan. Pour un ancien fichier Word, enregistrez une version DOCX ou exportez un PDF.

**Un document Word donne toujours son propre PDF.** Dans le second programme, le regroupement ne concerne que les images. Avec ou sans regroupement, `Contrat.docx`, `Contrat v1.docx` et `Contrat v2.docx` donnent trois PDF distincts. Un classeur du même nom est refusé séparément. La présence d’un graphique Word (`word/charts/`) entraîne aussi un refus. Exportez ce document depuis Word.

L’aperçu indique les nombres de fichiers à convertir, refusés et laissés sur place selon le mode choisi. Il indique le dossier des refus si le rangement est activé. Il classe les formats avant ouverture. Le contrôle du contenu peut encore refuser un Word après le lancement.

## Essayer sur un poste de recette

1. Préparez des dossiers locaux, vides et distincts. Placez seulement des fichiers fictifs dans le dossier d’entrée. Évitez les partages, les dossiers synchronisés et les dossiers personnels.
2. Exécutez les contrôles ci-dessous. Arrêtez la qualification si la vérification de l’auxiliaire échoue. Ne désactivez aucune protection.
3. Pour un essai du rangement au double-clic, contrôlez les quatre dossiers avant de lancer la conversion. En ligne de commande, indiquez explicitement le rangement des originaux. Par exemple, depuis le répertoire de recette sous Windows, avec les chemins relatifs suivants.

~~~powershell
.\alchidocs-bureau.exe --bureau --in .\Entree --out .\PDF --done .\Traites --errors .\Erreurs --report .\suivi.csv --json
~~~

Comparez le texte et l’aspect de toutes les pages. Vérifiez le bilan et l’emplacement de chaque original. En commande ponctuelle, omettez `--done` et `--errors` pour laisser les originaux en place.

Le rangement suit les [règles et limites du programme de base](UTILISATION.md). Entre deux disques, le programme reprend la marque de provenance Internet si la destination le permet. Il laisse l’original en place si les autres flux de données NTFS ne peuvent pas être copiés et vérifiés ou dépassent les limites prévues. Après un incident, vérifiez chaque page dans les dossiers de départ et d’arrivée avant de reprendre.

Le délai de 60 secondes de la conversion Word est distinct du [délai de fabrication du PDF](SERVICE-INFORMATIQUE.md). Un échec du convertisseur Word, y compris un dépassement de son délai, suit le circuit des refus. Le délai de fabrication ne garantit pas une heure limite de publication.

## Pourquoi deux programmes

Le module Go séparé dans [bureau](../bureau/go.mod) contient topdf 0.2.2 et son moteur WebAssembly. Alchidocs conserve ses bibliothèques d’origine. Un branchement facultatif dans [le traitement des fichiers](../internal/run/run.go) permet au second programme de réutiliser le classement, le regroupement, la fabrication du PDF et le rangement. Le premier programme ne branche aucun format supplémentaire. Son empreinte recompilée change. Ne remplacez pas une version déjà autorisée. Le module utilise directement topdf v0.2.2, sans adaptation locale. Les empreintes des dépendances sont dans [go.sum](../bureau/go.sum). Les PDF reçus restent en place, sauf demande explicite avec `--allow-pdf` en commande ponctuelle.

- La fenêtre démarre sur les images seules. Sélectionnez le mode mixte pour inclure les documents bureautiques. Le choix du mode vaut pour ce lancement. Les réglages de dossiers restent partagés avec le programme de base.
- En commande et en surveillance, le second programme utilise le mode mixte par défaut. `--bureau` le demande explicitement. `--images-only` laisse sur place exactement ces neuf extensions bureautiques, même avec un dossier d’erreurs — DOCX, DOCM, XLSX, XLSM, PPTX, PPTM, DOC, XLS et PPT. Les autres formats non pris en charge, comme ODT, peuvent être déplacés dans les erreurs.
- Les outils MCP `convert_folder` et `convert_files` du second programme utilisent les images seules par défaut. Ajoutez `"bureau": true` pour activer le mode mixte. Les options de rangement gardent leur effet sur les autres fichiers non pris en charge.
- `--capabilities` et `--plan docx pdf pdf` indiquent la disponibilité dans ce processus. Le plan ne lit ni ne convertit le fichier. Le programme de base conserve ses propres commandes et son catalogue.
- Quand vous arrêtez la surveillance, la conversion du groupe en cours se termine. Une annulation volontaire ne classe pas un document en erreur. Une panne ou un dépassement du délai de conversion reste un motif de refus.

## Où passent les fichiers

- Le processus principal fonctionne avec les droits du compte courant. Il lit le document une fois, contrôle les octets et conserve la responsabilité des déplacements. Le moteur de conversion est lié dans le même exécutable. Seule la commande interne « bureau-auxiliaire » appelle topdf.
### Ce que Windows impose

Windows 64 bits rattache l’auxiliaire dès son lancement à un objet de tâche. Le parent et l’auxiliaire ont chacun un plafond de 4 Gio de mémoire engagée. Les deux budgets peuvent se cumuler. Le moteur WebAssembly a sa propre limite de 512 Mio. Un seul processus peut être actif dans la tâche, ce qui empêche l’auxiliaire de lancer un enfant. Seul le parent détient la poignée de la tâche. Sa fermeture, notamment à la disparition du parent, arrête l’auxiliaire. Sous Linux ou si le parent ne peut pas installer son plafond de mémoire, la conversion bureautique est indisponible. Le programme le signale et laisse ces originaux sur place avant de lire leur contenu. Les images restent prises en charge.

L’auxiliaire [relit les trois limites chez Windows](../bureau/process_windows.go) et annonce le plafond en huit octets. Avant cette confirmation, le parent ne transmet aucun document. Seuls deux tubes sont hérités. Le parent envoie la longueur et le contenu du fichier sans son chemin. Une seule conversion bureautique à la fois par instance. Le délai de 60 secondes du parent englobe l’attente, la lecture, le tri, le rendu et la validation. Le parent contrôle l’annulation entre les parties, pendant le parcours XML et lors de la relecture des pages. Une lecture, une décompression ou une opération synchrone déjà engagée peut dépasser cette durée. L’auxiliaire a son propre arrêt après 65 secondes. L’auxiliaire refait le tri Word avant d’appeler le moteur qui détecte le format par le contenu. La réponse de 50 Mio au plus contient le PDF et, si nécessaire, un octet de signalement de police absente. Après l’échange, le parent attend au plus trois secondes la confirmation de fin. La fermeture de l’entrée arrête aussi le rendu.

### Ce que le programme configure

Le processus utilise les droits du compte courant. Il reçoit uniquement SystemRoot et WINDIR, avec C:\Windows comme dossier courant. Aucun dossier personnel, temporaire ou de cache ne lui est transmis. Dans topdf 0.2.2, `internal/docxpdf/docxpdf.go` (56–68 et 118–126) abandonne le cache disque quand `os.UserCacheDir` échoue faute de LOCALAPPDATA. La compilation se fait en mémoire. Dans `internal/docxpdf/fonts.go` (25–53), le chemin des polices personnelles devient relatif et est ignoré. Restent les polices intégrées et C:\Windows\Fonts. Ces réglages empêchent le cache de ce moteur. Windows ne bloque pas toutes les écritures.

### Ce que la lecture et les mesures indiquent

Aucun appel réseau identifié sur le chemin de conversion et aucune connexion observée pendant les essais. L’exécutable inclut du code réseau via pdfcpu et la bibliothèque MCP, comme le programme de base. Le téléchargeur de polices de docx2pdf n’est pas appelé dans le trajet examiné. **Windows n’interdit pas les connexions de ce processus.** Les relevés TCP et UDP, toutes les 50 ms environ, peuvent manquer des échanges brefs ou une requête DNS. Si une interdiction technique est exigée, gardez le programme hors service.

Le conteneur d’application Windows (AppContainer) reste une piste de durcissement non qualifiée. Le premier lancement échouait avec « fichier spécifié introuvable » dans plusieurs sessions. L’identifiant aléatoire n’avait pas de profil enregistré et les droits de lecture de l’exécutable par un conteneur n’étaient pas établis. La cause exacte du message Windows reste indéterminée. Le candidat actuel ne demande aucun conteneur.

## Lire le bilan

- Chaque conversion Word porte la mention « Converti depuis Word : à relire avant envoi ». « À vérifier » signale en plus un point précis, par exemple la mise en page, les illustrations, les valeurs numériques ou une substitution de police signalée par le moteur. Le nom de la police ne sort pas de l’auxiliaire. La réserve et les avertissements figurent dans le bilan et le suivi. Ils ne sont pas inscrits sur les pages du PDF.
- Dans la fenêtre, au-delà de 25 lignes, le bilan abrégé donne la priorité aux écarts de texte, avec le nom du fichier et les chiffres. Si toutes les lignes ne tiennent pas, le bilan indique combien restent à lire. Consultez le suivi lorsqu’il a été écrit.
- Après le contrôle de l’archive, l’auxiliaire écarte en mémoire les parties de commentaires, projets VBA, objets incorporés et contrôles ActiveX reconnus avant de lancer le moteur. Les macros ne sont pas exécutées. Commentaires, objets incorporés et contrôles ActiveX ne sont pas reproduits comme tels. Une image d’aperçu peut rester visible. Les liens externes reconnus (modèle, image, objet ou hyperlien) ne sont pas suivis. Le bilan signale ces cas.
- En commande ponctuelle, un fichier laissé de côté ou un avertissement du lot donne le code **1**. Un avertissement Word précis donne aussi **1**. La seule réserve de relecture laisse le code à **0**. La fenêtre signale aussi par **1** un échec d’enregistrement des réglages.
- En surveillance, le journal affiche les notes Word avec le nom de l’original. Son compteur d’avertissements inclut la réserve de relecture. À l’arrêt normal, seuls les refus, fichiers laissés de côté et avertissements des lots de conversion, hors réserve seule, font passer le code de **0** à **1**. Consultez le journal pour les incidents de surveillance hors conversion. Une erreur de lancement, de paramètres ou un arrêt imposé pour vérification manuelle donne **2**.
- Les compteurs de reconnaissance de texte (OCR) sont distincts des avertissements Word. Une erreur OCR isolée ou un remplacement partiel peut figurer dans le bilan avec un code **0**. Vérifiez le texte reconnu sur les images.

## Contrôles et limites

Le [tri préalable](../bureau/archive.go) limite l’entrée à 20 Mio, l’index ZIP à 1 Mio, le nombre d’entrées à 4 096, chaque partie à 16 Mio, le total décompressé à 100 Mio et le rapport de compression à 200. Les noms, doublons, positions, tailles et CRC sont contrôlés. Les parties XML analysées acceptent la marque UTF-8 initiale. La profondeur est limitée à 128, chaque jeton à 1 Mio et le texte à 16 Mio.

Avant de préparer la copie de rendu, le programme [compare le rôle déclaré de chaque partie à son emplacement](../bureau/parts.go). Il lit aussi les relations des annexes. Les majuscules et minuscules sont équivalentes dans les chemins. Deux entrées qui ne diffèrent que par la casse entraînent un refus.

En cas de structure inhabituelle, exportez le document en PDF depuis son application. Par exemple, le programme refuse une illustration placée dans `docProps/` ou `word/embeddings/`, ou un en-tête nommé `word/comments-header.xml`. Un nom libre dans `word/` peut désigner une partie de texte si la relation et la racine XML concordent. Les commentaires sont retirés selon leur rôle, même sous un autre nom.

Lorsqu’aucune relation ne désigne une partie, le programme applique les règles suivantes après les contrôles du ZIP et du nom de fichier.

| Emplacement sans relation | Décision et raison |
|---|---|
| Document principal, en-tête, pied de page, notes de bas de page ou de fin | Refus pour structure inhabituelle. Le programme ne peut pas rattacher ce texte au document. |
| Styles, numérotation, réglages Word ou web, table de polices, thème | Même refus. Word ignorerait ces fichiers alors que le programme les examinerait à leur emplacement habituel. |
| Ancien fichier `word/comments.xml` | Le programme vérifie la racine XML avant de retirer les commentaires, pour accepter les anciens documents. |
| Média reconnu, données XML personnalisées ou métadonnées annexes | Retrait de la copie de rendu. Ces restes inutilisés peuvent subsister dans l’archive sans empêcher la conversion. |
| Objet incorporé, contrôle ActiveX, propriétés, miniature, macro reconnue | Ces parties sont déjà retirées du rendu. Faute de relation, leur contenu est aussi exclu de la recherche d’origine des mots en trop. |

Les contrôles de taille et d’intégrité s’appliquent même aux parties retirées. Les relations restent contrôlées. Les styles avec effets (`word/stylesWithEffects.xml`), les fichiers de polices incorporées et les réglages d’imprimante restent hors du texte attendu. Le programme examine les réglages Word reliés pour repérer les protections et liaisons.

Le document principal peut désigner `word/glossary/document.xml` comme glossaire. Les styles, réglages, polices et médias propres au glossaire restent dans `word/glossary/`. Le programme retire ce dossier de la copie de rendu. Il refuse une relation interne qui sort du dossier ou une partie du glossaire utilisée aussi par le corps, un en-tête, un pied ou une note.

Les descriptions, titres et textes de remplacement reconnus des images sont vidés dans la copie. Le bilan signale la perte de ces descriptions, utiles aux lecteurs d’écran. Les contrôles ne garantissent pas la suppression de toute donnée privée. L’intégrité ZIP ne garantit ni la nature ni l’innocuité des données.

Le tri refuse notamment les documents chiffrés, le masquage Word reconnu, les modifications suivies, les champs DDE reconnus et les structures incompatibles. Dans le corps, les en-têtes, les pieds et les deux types de notes, tout élément portant l’attribut `author` de WordprocessingML entraîne un refus avant rendu, quel que soit le préfixe et même hors du texte attendu. Une liste non exhaustive de noms de révisions complète ce contrôle en l’absence de l’attribut. Les auteurs des commentaires ordinaires figurent dans la partie des commentaires, exclue de cette règle.

Pour les champs DDE, le programme utilise le début reconstitué de l’instruction de champ, y compris pour un champ simple ou une instruction répartie sur plusieurs éléments. Les graphiques Word sont refusés quelle que soit la taille de leurs séries.

### Contrôle du texte Word

Le programme [valide le PDF](../bureau/pdf.go) hors ligne et exige au moins une page. Il compare les mots et les suites de chiffres du corps, des tableaux, des en-têtes et pieds référencés, ainsi que des notes appelées. Il ignore la casse et les accents et décompose les ligatures usuelles. Chaque groupe de chiffres compte comme un mot distinct. « 12 345 » et « 1 2345 » donnent donc des groupes différents. Les seuils de mots manquants s’appliquent aussi aux nombres. Vérifiez les valeurs, les signes et les virgules.

### Éléments produits par Word

Le programme compare les résultats enregistrés des champs comme du texte ordinaire. Il ne recalcule ni le sommaire, ni la numérotation des listes et titres, ni les renvois, ni les dates. Il ne développe pas les signets. Si le moteur actualise une valeur, l’écart peut produire un avertissement ou un refus. Un champ sans résultat enregistré n’ajoute aucun mot attendu. Les numéros automatiques ajoutés par le moteur peuvent compter comme mots supplémentaires.

**Les champs de pagination `PAGE` et `NUMPAGES` reconnus dans un en-tête ou un pied de page font exception.** Le contrôle cherche au début du texte extrait de chaque page le numéro physique et le total des pages, selon les champs présents. Un pied « Page 1 sur 2 » figé à la deuxième page peut donc entraîner un refus. Cette comparaison ne vérifie ni la position imprimée ni les conventions de numérotation de chaque section. Le texte fixe reconnu dans ces parties compte une seule fois. Un en-tête ou un pied sans numéro variable déjà reconnu reste une référence pour identifier une répétition ailleurs dans le PDF. Les mots déjà attribués ne peuvent plus justifier la présence du corps du document. Le programme admet aussi jusqu’à deux repères usuels par note appelée.

Le [bilan](../bureau/automatic.go) nomme les catégories repérées, même en cas de conversion réussie. Vérifiez les champs, les styles inhabituels signalés, les cases à cocher, les symboles et la ponctuation. « Choix ☐ » et « Choix ☑ » ont les mêmes mots, tout comme « dix % » et « dix ». L’avertissement indique la présence de signes ignorés par la comparaison. Il ne signifie pas qu’un signe a disparu.

Le contrôle parcourt une seule séquence de mots source. Il limite à 2 000 000 le nombre cumulé de mots source et PDF, à 1 Mio la taille d’un mot normalisé et à 256 Mio le budget estimé des mots et de leurs index. Cette estimation est distincte de la mémoire totale du processus. Les comparaisons de répétitions et de parties de page ont aussi un budget proportionnel au texte. Le tri limite les balises de champ à 100 000 par partie. Si le contrôle dépasse une limite ou rencontre une panique récupérable, il refuse le document sans publier de PDF. L’original suit les règles de rangement des refus.

### Seuils et diagnostics

Les seuils ont été choisis après des refus pour quelques mots isolés sur des documents ordinaires. Les césures et les champs peuvent expliquer de petits écarts. Une suite de mots disparus peut signaler une phrase perdue même dans un long document. Des ajouts dispersés sont fréquents avec la mise en page. Un bloc étranger de huit mots ou plus entraîne un refus.

| Contrôle | Refus | Conversion avec avertissement |
|---|---|---|
| Mots manquants sans code inconnu | Le programme refuse la conversion dès que 5 mots consécutifs manquent (`missingRunLimit`) ou que la perte dépasse 1 % des mots comparés (`missingPercentLimit`). | Par exemple, « 4 mots sur 400 non retrouvés tels quels ». À 1 % exactement, la limite de 5 mots consécutifs s’applique toujours. |
| Caractère sans correspondance | Un seul mot ou groupe de chiffres manquant suffit, même sous le seuil de 1 %. Le programme refuse aussi le PDF si le document contient du texte et qu’aucun caractère n’est lisible. | Si tous les mots sont retrouvés et que les autres contrôles passent, le bilan indique en premier le nombre de signes concernés. |
| Répétitions | Aucun refus pour ce seul motif | Le bilan indique le nombre de mots répétés par la mise en page. |
| Mots en trop | Au moins 8 de suite sans correspondance, hors répétitions (`extraRunLimit`) | Par exemple, « 7 mots du PDF sans correspondance dans le texte du fichier ». Il n’y a pas de seuil en pourcentage pour les ajouts. |
| Ordre | Inversion établie dans le corps, y compris entre cellules, ou à l’intérieur d’un bloc annexe | Si des mots communs rendent l’attribution incertaine, le bilan signale l’ambiguïté et indique le nombre de parties à relire. |

Chaque occurrence du PDF ne peut servir qu’une fois. Les paragraphes des notes sont comparés séparément. Un en-tête ou pied fixe jamais reconnu en début de page est comparé en un seul bloc. Les mots manquants de deux paragraphes de ce bloc peuvent alors former une seule suite. Le programme parcourt le corps puis les blocs annexes et attribue les occurrences disponibles dans l’ordre des positions du PDF. Il mesure ensuite les suites restantes entre deux positions attribuées. Le compte est déterminé par cette règle. Il ne reconstitue pas forcément l’emplacement réel d’une perte. Cinq mots disparus peuvent ainsi être comptés en deux groupes plus courts.

Une suite restante est classée comme répétition si tous ses mots existent déjà, dans cet ordre, dans le corps ou dans un même bloc annexe. Ils peuvent être séparés par d’autres mots. Chaque position source ne sert qu’une fois au sein de cette suite. Une suite dont l’ordre ne se retrouve pas reste soumise au seuil de huit mots. Sur un tableau fictif de 160 lignes, le moteur a repris les huit mots du titre marqué `w:tblHeader` sur chacune des six pages suivantes. Le bilan annonce « 48 mots répétés par la mise en page ». Ce classement ne prouve pas l’origine d’une reprise. Un ajout composé de mots déjà présents dans le même ordre peut aussi passer avec avertissement.

**Titre de tableau répété.** Avant d’attribuer les mots, et après avoir retiré les en-têtes et pieds de page reconnus, le programme peut retirer la reprise d’un titre de tableau au début d’une page après la première. Le titre doit être repris en entier. La fin de la page précédente et les mots qui suivent la reprise doivent aussi se toucher dans les lignes ordinaires de ce même tableau. Le programme compare jusqu’à quatre mots de chaque côté. Le titre doit avoir déjà paru : les pages précédentes doivent contenir son texte autant de fois que le document l’écrit jusqu’à ce tableau. La reprise compte dans les mots répétés, même si une ligne de données contient aussi un mot du titre.

Seules les premières lignes consécutives marquées `w:tblHeader` et directement rattachées à un tableau du corps sont retenues. Une ligne enveloppée dans un contrôle de contenu peut empêcher cette reconnaissance. Une colonne étroite peut couper « Approvisionnement » en « Approvisionne » et « ment », dans le titre comme dans les lignes voisines. Les fragments doivent reconstituer chaque mot dans l’ordre. Le contrôle ne réunit jamais deux mots et ne découpe aucun groupe de chiffres.

En cas de doute, le programme laisse les mots à la comparaison habituelle. C’est le cas si la page peut aussi se lire comme la suite ordinaire du tableau, si deux tableaux de titres différents partagent les mêmes lignes à cet endroit, d’un titre sans ligne de données, d’une ligne dont la suite ne reprend pas dans l’ordre du fichier, d’une note de bas de page ou d’une numérotation automatique placée autour du changement de page, ou d’un tableau si long que le travail de recherche atteint sa limite. Cette reconnaissance reste un rapprochement de mots : elle ne prouve pas l’origine d’une reprise.

Sur le [tableau d’essai](../bureau/refus_windows_test.go) de trois pages, deux reprises de treize mots sont signalées. Dans [un second essai](../bureau/signes_windows_test.go), la ligne 25 reprend le mot « trimestre » du titre. Le moteur a produit 84 pages pour 2 000 lignes de données. Le bilan a compté 1 079 mots répétés, soit 83 reprises de 13 mots. La première coupure compte toujours pour un mot non retrouvé et deux fragments en trop. Elle reste soumise aux seuils habituels et peut entraîner un refus sur un document court.

À partir de huit mots de suite en trop, [la recherche](../bureau/origin.go) porte sur chaque suite entière dans l’archive d’origine. Deux propriétés distinctes ne sont jamais réunies pour former une correspondance. Le refus reste acquis. Seules les catégories sont indiquées, sans extrait du texte ni nom de partie interne.

- La recherche distingue codes de champ, propriétés, en-têtes ou pieds inutilisés, textes de remplacement d’images, espaces réservés, blocs de construction, commentaires, texte supprimé ou masqué et parties incorporées.
- Une correspondance indique où la même suite a été trouvée. Elle ne prouve pas pourquoi elle a été imprimée. « Introuvable dans le fichier » signifie que la suite n’a pas été retrouvée dans les contenus examinés. Les objets binaires ou compressés ne sont pas ouverts comme des documents. Si une partie ne peut pas être analysée ou si la limite de recherche est atteinte, le bilan indique que la recherche est incomplète.

**Lecture des pages.** Le programme poursuit la lecture après une page vide. Si le fichier Word contient du texte et qu’aucune page n’en contient, il refuse le PDF et conseille de l’exporter depuis Word. Si la lecture est interrompue, le bilan précise la page et la cause détectée. Un code sur un seul octet ou un opérateur de texte suivi d’autres instructions sur la même ligne indique une structure inattendue.

**Signes absents.** Seules les correspondances explicites de la police sont utilisées. La plage des codes possibles ne donne aucune valeur au code zéro. Une table qui définit des plages de correspondances est refusée, car le moteur n’en écrit pas et le contrôle ne les lit pas. Si la table est absente ou vide, le programme refuse le PDF sans estimer le nombre de signes manquants. Si un code manque dans une table disponible, il compte pour un signe et sépare les mots comme une ponctuation. Chaque apparition compte, y compris dans un titre répété. Le document doit contenir assez de signes absents du PDF pour expliquer ces codes. Sinon, le programme refuse, car un numéro de note ou de liste pourrait cacher un chiffre perdu. Une lettre ou un chiffre rare absent, comme « １ », entraîne aussi un refus. Si un mot manque, le refus indique « caractère sans correspondance » et le nombre de signes concernés. Sinon, le bilan avertit par exemple « 5 signes n'ont pas pu être dessinés, faute de police adaptée. Ils manquent dans le PDF ou y apparaissent comme des cases vides. » Vérifiez le PDF avant de l’envoyer. La comparaison des mots ne permet pas de retrouver la valeur des signes perdus.

Le bilan indique le nombre de caractères extraits avant l’arrêt, sans citer le contenu. À zéro caractère, il précise aussi si le fichier contient du texte ordinaire, des zones de texte ou des images. Dans les [exemples fabriqués](../bureau/constructions_windows_test.go), un contenu de remplacement (`mc:AlternateContent`) autour d’un paragraphe a été rendu, tandis que le même texte placé dans une variante à l’intérieur d’un passage a donné une page sans texte. Les coches et la puce Wingdings ont été relues. La disponibilité des caractères rares dépend des polices du poste.

Les symboles Word (`w:sym`), cases à cocher, équations, traits d’union spéciaux, tabulations positionnées, valeurs de formulaires, annotations phonétiques, éléments de date et contenus de remplacement reconnus déclenchent un avertissement spécifique. Leur présence et leur sens dans le PDF sont à contrôler visuellement.

Toute conversion Word porte la réserve « Converti depuis Word : à relire avant envoi ». À elle seule, elle donne le code 0. Un avertissement précis ou un refus donne le code 1. Les explications proposées pour les écarts sont des causes possibles. Le contrôle ne reconstitue pas toutes les règles de Word. Les sections avec reprise de numérotation, les premières pages particulières, les formats personnalisés, les champs imbriqués et les changements de ligne peuvent encore produire des écarts ou un faux refus.

**Tableaux.** Dès qu’il détecte un tableau Word, même sans chiffres ni cellules fusionnées, le programme demande de vérifier les lignes, les colonnes et la correspondance entre les cellules. Un repère peut passer dans la colonne voisine sans changer l’ordre des mots. Le contrôle ne détecte pas ce déplacement.

**Texte invisible dans Word.** Une forme portant le style explicite `visibility:hidden` entraîne un refus. D’autres masquages peuvent échapper au contrôle. Une zone de texte hors page peut laisser du texte extractible dans le PDF, même si la page paraît vide à cet endroit. Le bilan avertit de ce risque quand du texte est détecté dans une zone de texte. Un en-tête ou un pied référencé mais désactivé par les réglages de section peut aussi apparaître dans le PDF ou provoquer un refus pour texte manquant. Dès qu’une section référence un en-tête ou un pied de première page ou de pages paires, le bilan avertit de ce risque, même si la conversion a réussi. Le programme ne détermine pas ce que Word affiche effectivement. Avant de transmettre un document sensible, vérifiez aussi le texte extractible et les réglages de section.

**Couleur du texte.** Le bilan avertit quand le texte est explicitement blanc ou quand sa couleur et celle du fond sont identiques sur le même passage. « Du texte peut être invisible à l’écran et figurer dans le PDF. Vérifiez les couleurs du texte et du fond. » La conversion continue. Le contrôle compare les valeurs RVB directement indiquées sur le passage (`w:color` et `w:shd`), sans reconstituer les styles, les thèmes ni le fond effectif de la page ou de la cellule. Le blanc sur fond foncé, par exemple dans un tableau d’en-tête, déclenche donc aussi cet avertissement.

Le contrôle ne détecte pas nécessairement les couleurs proches du blanc ou de la couleur du fond, le surlignage, les trames héritées d’un style, d’un paragraphe ou d’un tableau, le texte minuscule ni le texte recouvert par une image.

Ce contrôle ne certifie ni la pagination visuelle, ni la position des notes, ni tous les signes et séparateurs numériques. Un mot répété ailleurs peut compenser une perte. Les illustrations et objets ne sont pas rapprochés. Vérifiez le PDF et l’original côte à côte.

## Vérifier le moteur et le programme

Utilisez Go 1.27.5, sans CGO, avec les modules déjà en cache. Le module bureau exclut x/crypto 0.60.0 demandé indirectement par x/net, absent du cache de recette. Il utilise x/crypto 0.59.0 déjà verrouillé par le programme de base. Faites examiner cette résolution avant diffusion.

Les essais créent leurs propres documents fictifs en mémoire. Aucun fichier d’exemple extérieur au dépôt n’est requis. Les essais Windows relisent aussi les pieds de page et les suites fictives des [essais d’origine](../bureau/passe7_windows_test.go) avec `pdftotext` si ce lecteur indépendant est installé. Son absence est indiquée dans le journal. Depuis la racine, le contrôle Windows du module séparé doit lancer la commande suivante avec PowerShell 7 sur un poste qui autorise les scripts.

~~~powershell
pwsh -NoProfile -File ./bureau/build.ps1
~~~

Le script vérifie les modules locaux ensemble, analyse les cibles Linux et Windows, compile deux fois avec les étiquettes noasm et purego et compare les empreintes. Il appelle les essais sur le véritable exécutable préparé hors de `dist`. Après réussite, il rassemble le programme, son empreinte, les [licences tierces](../bureau/LICENCES-TIERCES.md) et la [licence du programme](../LICENSE) dans `dist/<empreinte SHA-256>`. Un échec conserve les paquets antérieurs. Examinez les essais ignorés et faites valider le nom réservé de Carlito avant diffusion. Ne sélectionnez pas un ancien exécutable placé directement dans `dist`.

Pour vérifier aussi la conservation des anciens paquets, lancez `pwsh -NoProfile -File ./bureau/essai-paquet.ps1` avec un paquet antérieur présent et aucune autre préparation en cours. Cet essai lance deux fois le script complet, provoque une interruption avant la copie des licences au premier passage et compare les empreintes des fichiers conservés. Le script de compilation contrôle les quatre fichiers attendus avant et après le rangement.

Depuis la racine, les essais Go du programme de base ne descendent pas dans ce deuxième module. Pour rejouer uniquement les mesures Windows, lancez `go -C bureau test -count=1 -p 1 -tags "noasm purego" -run "^TestPicsParent$" -v .`. Chaque processus mesuré est neuf et plafonné à 4 Gio. Le générateur des entrées reste dans le processus de test. Les relevés incluent la lecture et les données de travail du processus mesuré.

Pics de la **treizième passe**, mesurés le 31 décembre 2026 sous Windows 64 bits, avec Go 1.27.5 et les étiquettes `noasm purego`. Les valeurs comprennent le processus de test qui effectue le contrôle, sans le moteur de rendu.

| Contrôle isolé | Entrée fictive | Pic résident | Pic engagé |
|---|---|---:|---:|
| Tri Word | 20 Mio, 4 096 entrées, 100 Mio décompressés, 16 775 168 octets de texte | 157 696 000 octets | 223 072 256 octets |
| Refus au plafond de mots | 50 Mio, 8 pages, 16 777 200 octets de texte attendu, près de 32 Mio extraits | 325 066 752 octets | 373 866 496 octets |

Ces pics décrivent deux charges aux limites de taille. Ils ne mesurent pas la recherche dans les annexes après refus. Le PDF de mesure contient un grand nombre de mots courts répétés. D’autres documents, par exemple avec davantage de mots distincts ou de polices, peuvent consommer plus. Ces valeurs ne bornent pas l’ensemble des fichiers autorisés.

Pour la reconstruction indépendante, utilisez sur une machine de construction dédiée le [script Bash](../scripts/moteur-topdf/reconstruire.sh) en lui passant le dossier des sources de topdf 0.2.2. Les deux premières étapes demandent un accès réseau autorisé pour les outils et les sources publiques. La compilation Rust 1.100.1 se déroule dans un conteneur sans réseau. Le script compare le moteur brut, le fichier compressé et la liste des licences, puis retire le volume de travail.

~~~bash
bash scripts/moteur-topdf/reconstruire.sh "$(go env GOMODCACHE)/github.com/itsgiahung/topdf@v0.2.2"
~~~

L’image de construction et les paquets système ne sont pas entièrement figés. Une reconstruction future reste à comparer. La fidélité visuelle, le pilotage par l’arbre d’accessibilité, les politiques de poste, l’exécution Linux et les droits de redistribution de Carlito restent à qualifier. Les essais fictifs ne remplacent pas la recette sur le poste autorisé.
