# Journal du code source public

Ce journal décrit des états de développement et les preuves associées, pas des versions binaires ni une garantie de sécurité. Aucun tag de release ou paquet exécutable n'est annoncé ici.

## 2 janvier 2027 — version 0.6.0 : PowerPoint, ODT, ODS et images

- `--pptx` crée une présentation modifiable par PDF. Les scans restent des images avec un avertissement.
- Sous Windows, `--png` et `--jpeg` exportent les pages en images. La fenêtre utilise 150 ppp. La commande accepte `--dpi` de 72 à 600. Le bilan précise les pages en échec.
- En plus de DOCX et XLSX, la fenêtre et la ligne de commande proposent deux formats OpenDocument 1.3. `--odt` reprend le texte modifiable et `--ods` les tableaux quadrillés. Les scans ne sont pas lus.
- Le 02/01/2027, 19 PDF fictifs (57 pages) ont été convertis en ODT. Dans les rendus de LibreOffice et de Microsoft Word pour Windows, 1 908 lignes sur 1 909 ont gardé la même page, le même rang et le même texte. Le bilan a signalé la ligne en police Type3.
- Le 02/01/2027, 24 PDF quadrillés ont été convertis en ODS. Après ouverture dans LibreOffice et Microsoft Excel, toutes les cases correspondaient au PDF.

Ces résultats ne valent que pour ces exemples.

### Corrections

- Excel et ODS signalent désormais les tableaux sans quadrillage repérés sur une page qui contient aussi une grille, même vide ou refusée. Le repérage n’est pas complet : le bilan affiché dans la fenêtre et en sortie texte rappelle donc que seuls les tableaux quadrillés sont repris. Le JSON ne porte pas ce rappel.
- Excel et ODS gardent la première rangée répétée si sa police ne la distingue pas des données sur toutes les pages du tableau. En cas de retrait, le bilan et le JSON (`repeated_rows_removed`) indiquent les pages concernées sans changer le code de sortie.
- Les dates ambiguës restent en texte dans tout le document dès qu’une date du tableau exige l’ordre mois/jour ou qu’une page mentionne `MM/DD`.
- Le repérage des totaux sans quadrillage tient compte des montants suivis d’une devise.
- Un exposant placé par ses coordonnées suit sa base en texte. En cas de doute, le bilan indique la case.
- Une coche, une croix ou un cercle tracé à l’intérieur d’une case donne lieu à un avis « dessin non repris » par page. Un tracé commun à plusieurs cases peut y échapper.

**Mesures du jour sous Windows 11** : 1 606 réussites, 7 cas ignorés, 0 échec pour le programme de base, fenêtres, lecture et second disque NTFS réels compris ; 332 réussites, 0 échec pour `bureau/` ; `govulncheck` sans alerte. Empreinte SHA-256 d'`alchidocs.exe` 0.6.0 : `729848bf3fa982cdf8242472bf2d35d698c4ac7af9b0d5347b60c23e7908feba`.

## 2 janvier 2027 — version 0.5.0 : PDF vers Word et Excel

- **PDF → Word (modifiable)** dans la fenêtre et avec `--word`. Un document par PDF avec texte repris, en Times New Roman. Le bilan signale les omissions. Les scans ne sont pas lus. Objectif : même page, même ligne, même texte. Le 02/01/2027, 19 PDF fictifs produits avec Edge, LibreOffice et Microsoft Word ont été convertis en DOCX (57 pages). Microsoft Word pour Windows (version 16.0.14334) a ouvert ces documents sans réparation et les a réenregistrés en PDF. 1 908 lignes sur 1 909 ont gardé la même page, le même rang et le même texte. La dernière est un titre écrit avec une police Type3, remplacé par des □ et signalé dans le bilan. Ces résultats ne valent que pour ces exemples. Les PDF produits sur Mac n’ont pas été essayés. Voir les [limites](docs/UTILISATION.md#reprendre-le-texte-dans-word).
- Un dépôt de PDF seuls propose Excel si une grille est reconnue dans les dix premières pages du premier PDF en deux secondes. Sinon, il propose Word.
- **PDF → Excel (tableaux)** dans la fenêtre et avec `--excel`. Il demande du vrai texte et un quadrillage. Les originaux restent en place et les réglages du mode images sont conservés. Le bilan détaille les omissions par PDF et par page. Si l’en-tête du tableau n’est pas répété à chaque page, chaque page donne une feuille. Le 02/01/2027, les essais ont porté sur 18 PDF quadrillés fictifs produits avec LibreOffice, Microsoft Edge et ReportLab, plus six PDF quadrillés produits avec Microsoft Excel. Toutes les cases ont été comparées à la source, sans écart sur ces exemples. Les PDF produits sur Mac n’ont pas été essayés.

- En cas d’arrêt, Word et Excel conservent le bilan partiel. Une publication incertaine signale les deux chemins à vérifier. Un PDF déposé inaccessible reste dans le bilan. La conversion attend que la détection libère le fichier.

- **Outil de laboratoire `alchidocs-reconstruction`, non livré.** Un texte contenant plus de 200 000 sauts de ligne et tabulations cumulés, toutes pages réunies, est refusé avant la fabrication du document Word. Avant, un petit fichier fait presque seulement de retours à la ligne pouvait donner un document énorme. `alchidocs.exe` n’est pas concerné.

**Mesures du jour sous Windows 11** : 1 493 réussites, 4 cas ignorés, 0 échec pour le programme de base, fenêtres, lecture et second disque NTFS réels compris ; 332 réussites, 0 échec pour `bureau/` ; `govulncheck` sans alerte. Empreinte SHA-256 d'`alchidocs.exe` 0.5.0 : `47f53cb933b28ea654fc56f943401cdc70bd37267ba55fdec98d0d89a03e2e7a`.

## 2 janvier 2027 — version 0.4.3 : serveur pour assistant enfermé dans ses dossiers sous Linux

- **Sécurité, Linux.** Un autre programme capable d’écrire dans une racine du serveur pour assistant (`mcp --root`) pouvait y remplacer un dossier par un lien pendant une conversion, et faire lire ou écrire en dehors. Le serveur demande maintenant au noyau de l’enfermer dans ses racines dès son démarrage (Landlock) : le noyau refuse d’ouvrir, de créer, de déplacer ou d’effacer un fichier ailleurs. Il faut un noyau 5.19 ou plus récent ; sans cette protection, le serveur refuse de démarrer. Les versions jusqu’à la 0.4.2 sont concernées ; n’utilisez pas ce mode sous Linux avec elles.
- Sous Linux, les droits et la date d’une copie sont posés sur le fichier ouvert, plus par son nom : un lien mis à sa place ne fait plus changer un autre fichier.
- **Limites.** Le serveur peut encore voir qu’un fichier existe ailleurs, sa taille et sa date. La surveillance (`--watch`) et la ligne de commande ne sont pas enfermées : réservez leurs dossiers au compte utilisé, comme le demande la [politique de sécurité](SECURITY.md).
- Un nouvel essai remplace la racine ou un de ses dossiers (entrée, PDF, originaux, erreurs, suivi) à huit moments de l’appel. Sous Windows, sur un disque NTFS local, le système retient les dossiers pendant la conversion ; Linux les laisse partir, mais le serveur reste enfermé. Sous les deux systèmes, aucune image extérieure ne se retrouve dans un PDF, rien n’est créé, modifié ni déplacé en dehors, et aucun original n’est perdu. Les partages réseau restent à essayer.
- Les fichiers de construction Docker annoncent la bonne version ; ils étaient restés à 0.3.0.

**Mesures du jour sous Windows 11** : 1 130 réussites, 3 cas ignorés, 0 échec pour le programme de base, fenêtres, lecture et second disque NTFS réels compris ; 332 réussites, 0 échec pour `bureau/` ; `govulncheck` sans alerte. Empreinte SHA-256 d'`alchidocs.exe` 0.4.3 : `45601277a4370a94047e76943ef683a02f677aa8674fd09e938fa92fc5d31b7d`.

## 1er janvier 2027 — version 0.4.2 : rangement par document entier, paquet à signer soi-même

**Programme de base, `alchidocs.exe`**

- Un document de plusieurs pages est rangé en entier ou pas du tout. Toutes les pages sont contrôlées avant le premier déplacement. Si un déplacement échoue ensuite, les pages déjà rangées reviennent à leur place, sans rien remplacer. Dans le doute, le programme s’arrête, cite les emplacements et dit comment reprendre.
- En surveillance, une page laissée par un rangement interrompu ne devient plus un document à elle seule, même après un redémarrage. La surveillance marque chaque départ dans sa note, écrite en entier avant de prendre son nom. Elle demande une vérification si la note est abîmée ou manque au retour du dossier, ou si un nom déjà parti revient. Les notes de la version 0.4.1 restent lisibles.
- Un fichier déposé à nouveau après son rangement est traité, même à taille et date identiques.
- Entre deux disques, les flux de données NTFS annexes sont copiés et relus avant le retrait de l’original, dans la limite de 64 flux et 64 Mio par fichier. Si la destination les refuse, l’original reste en place. La marque « venu d’Internet » suit si la destination le permet, sans empêcher le rangement.
- Le délai de fabrication ne change pas. Un essai prouve qu’un PDF terminé au moment où il expire est publié.
- Installé comme paquet Windows, le programme propose le dossier `Alchidocs` du profil, car son propre dossier est en lecture seule. Le fichier simple garde ses dossiers habituels.
- Cinq essais existants ont changé : ils décrivaient un rangement page par page, ou un avertissement par page au lieu d’un par document.

**Paquet d’installation, `emballage/`**

- Chaque organisation peut [fabriquer un paquet MSIX](docs/VERSION-INSTALLEE.md) et le signer avec son propre certificat, en une commande. Le projet ne signe rien. Le script refuse un autre programme qu’Alchidocs et ne manipule ni clé ni mot de passe.
- Essai complet réussi sur deux machines jetables Windows Server, sans l’OCR français : signature, installation, conversion, désinstallation et nettoyage. Windows 10, Windows 11 et l’OCR installé restent à essayer.

**Second programme expérimental, `bureau/`** — sa diffusion reste bloquée

- Un titre de tableau répété en haut de page est reconnu même si une colonne étroite coupe un mot. Auparavant, le document était refusé à tort.
- Si une police ne possède pas certains signes, le bilan en donne le nombre. La version 0.4.1 livrait le PDF sans le dire. Un mot, une lettre ou un chiffre manquant entraîne alors un refus.
- Le bilan distingue un PDF sans texte, une police sans table de caractères et une structure de page inattendue. Une page vide n’arrête plus la lecture.
- Un [banc de mesure](scripts/banc-rendu/README.md) compare les PDF à ceux de LibreOffice. Sur 18 documents fictifs avec styles, l’écart maximal est de 0,24 mm et aucun mot ne change de page. Ces résultats ne prouvent pas la fidélité à Word.

**Mesures du jour sous Windows 11** : 1 081 réussites, 3 cas ignorés, 0 échec pour le programme de base, fenêtres, lecture et second disque NTFS réels compris ; 332 réussites, 0 échec pour `bureau/` ; `govulncheck` sans alerte. Empreinte SHA-256 d'`alchidocs.exe` 0.4.2 : `8239cce60ef9a9cc071d4a39140a917ca659301a2c1bf0da822a19ed6f726448`.

## 31 décembre 2026 — version 0.4.1 : un second programme expérimental pour Word

- `alchidocs.exe` se comporte comme en version 0.4.0 : mêmes conversions, mêmes messages, mêmes codes de sortie. Son code reçoit seulement un point d’accroche qui permet à un second programme d’ajouter un format. Rien n’y est branché dans `alchidocs.exe`, et aucun de ses essais existants n’a été modifié.
- Le dossier `bureau/` contient le code d’[Alchidocs Bureautique](docs/BUREAUTIQUE.md), un second programme **expérimental** : il reprend le programme de base et convertit en plus les documents Word `.docx` et `.docm`, sur le poste, sans Word ni LibreOffice. Excel et PowerPoint sont refusés. Sa diffusion reste bloquée.
- Chaque conversion Word est signalée dans le bilan comme devant être relue avant envoi ; cette réserve n’est pas écrite dans le PDF. Le programme compare les mots du document et ceux du PDF : il refuse les écarts qui dépassent les seuils documentés et signale les écarts plus faibles. Ce contrôle ne garantit pas la fidélité de la mise en page.
- Avant toute conversion, il refuse les modifications suivies et le contenu masqué qu’il reconnaît, ainsi que les documents dont la structure interne est inhabituelle. Un tableau, une numérotation automatique, des commentaires ou une variante d’en-tête déclenchent un avertissement précis.
- Trois limites connues du programme de base, relevées pendant ce travail, restent inchangées et seront traitées à part : les données annexes d’un original rangé vers un autre disque, le contrôle du délai juste avant la publication d’un PDF, et le rangement d’un document de plusieurs pages après un incident en surveillance.
- Mesures du jour sous Windows 11 pour `alchidocs.exe` : 983 réussites, 5 cas ignorés, 0 échec, essais de vraies fenêtres et de lecture réelle compris ; suite verte sous Linux dans un conteneur sans réseau limité à 4 Go ; `govulncheck` sans alerte ; trois compilations dans trois dossiers, même fichier.
- Sur la forge de développement, le contrôle automatique d’une demande de fusion analyse, essaie et compile désormais aussi le module `bureau/`. Ses essais propres à Windows ne tournent que sur un poste Windows.
- Empreinte SHA-256 d'`alchidocs.exe` 0.4.1 : `2d3563716b7a0f734d72aab9f6de7d3769df98e5b349139ff0c41e0acb8ca0c9`.

## 31 décembre 2026 — version 0.4.0

- Sous Windows, une case facultative ou `--ocr` ajoute du texte cherchable, à vérifier sur l’image. La reconnaissance française s’exécute localement dans un processus séparé. La surveillance et les outils MCP acceptent aussi ce choix.
- Si le français manque ou si le moteur ne démarre pas, les PDF sont créés sans texte avec un avertissement. La surveillance poursuit le rangement et réessaie à la série suivante.
- La commande `--diagnostic` vérifie les plafonds de mémoire et essaie la lecture de « PLAN 4512 » en 15 secondes, espaces mis à part.
- Le bilan, le CSV et le JSON conservent le nombre de caractères non représentables même après un repli. Parmi les échecs, ils distinguent les pages dont le texte n’a pas pu être ajouté (`insert_failed`). Les PDF reçus ne passent pas par la reconnaissance.
- Si l’ajout du texte échoue, le programme avertit et reprend la fabrication sans OCR avec un délai indépendant. La surveillance interrompt la lecture à la demande d’arrêt et termine le document en cours.
- Le [banc de mesure](scripts/banc-ocr/) compare le texte extrait des PDF sur des pages fictives. Les photos floues restent peu fiables.
- Mesures du jour sous Windows 11 : 967 réussites, 5 cas ignorés, 0 échec, essais de vraies fenêtres et de lecture réelle compris ; suite verte sous Linux dans un conteneur sans réseau limité à 4 Go ; `govulncheck` sans alerte ; trois compilations dans trois dossiers, même fichier ; aucune connexion TCP ni port UDP vus pendant la conversion de 41 images avec la reconnaissance activée (34 relevés, 6 auxiliaires de lecture vus : la mesure peut en manquer).
- Cinq relectures indépendantes du code de la reconnaissance ont précédé cette version ; la dernière conclut sans réserve bloquante ni importante.
- Empreinte SHA-256 d'`alchidocs.exe` 0.4.0 : `408f11a836f39491e7594e51755fd45a6b82b6413bc0badefb7338172e0db3bf`.

## 31 décembre 2026 — version 0.3.0 : le programme s'appelle Alchidocs

- Les programmes s’appellent désormais `alchidocs.exe` et `alchidocs-linux-amd64`. Les commandes, les fichiers de réglages et les marques de surveillance changent aussi de nom.
- Alchidocs lit encore les anciens réglages et reconnaît les anciennes marques de surveillance, demandes d’arrêt et notes de reprise.
- Sous Windows, le bilan précise quand un nom se termine par un point ou une espace. Le guide indique dès le dépôt des fichiers que le double-clic laisse les PDF reçus en place.
- Un essai du journal de la surveillance (`TestSortiePleine`) échouait parfois sur une machine chargée : il attend maintenant que la sortie ait pris sa première ligne. Le programme n'était pas en cause.
- Nouveau : `scripts/version/` et `docs/VERSION.md`, pour rassembler ce qu'un service informatique vérifie (empreintes, liste des composants, failles connues, comptes d'essais) et contrôler que deux compilations donnent le même fichier.
- Mesures du jour sous Windows 11 : 896 réussites, 5 cas ignorés, 0 échec, essais de vraies fenêtres compris ; suite verte sous Linux dans un conteneur limité à 4 Go ; `govulncheck` sans alerte ; quatre compilations dans quatre dossiers, même fichier ; aucune connexion TCP ni port UDP vus pendant la conversion de 41 images (84 relevés en 41 secondes).
- Empreinte SHA-256 d'`alchidocs.exe` 0.3.0 : `b02fde4887cff834b33f5e47bea4ad3f7db082c129bf431096f313bcdcc5f0ce`.

## 31 décembre 2026 — version 0.2.0 : nouvel aspect des fenêtres

- Les fenêtres s'appellent « Alchidocs », utilisent la police du système et suivent la densité de chaque écran. La mise en page est plus aérée. Aucun texte de message, aucun réglage et aucun comportement de conversion ne change.
- Les fichiers gardent leur ancien nom : `toutenpdf.exe`, `toutenpdf.ini`.
- Essais sous Windows 11 : 889 réussites, 5 cas ignorés, 0 échec, essais de vraies fenêtres compris. L'aspect a été vu à 100 % ; les autres densités sont essayées par calcul, pas sur un écran réel. Aucun essai avec un lecteur d'écran.
- Empreinte SHA-256 de `toutenpdf.exe` 0.2.0 : `093432140da8c340813db128e862e87d5d8f5980a268a34b6b80692264e5a639`.

## 31 décembre 2026 — page d'accueil, dossier pour le service informatique, mesures

- Le dépôt public s'appelle maintenant `alchidocs`. Le programme garde pour l'instant son ancien nom, `toutenpdf.exe`.
- Nouvelle page d'accueil, avec trois captures d'écran et, pour chaque affirmation, la façon dont elle a été établie. L'ancien mode d'emploi complet n'est pas publié : il est en cours de vérification.
- Nouveau [dossier pour le service informatique](docs/SERVICE-INFORMATIQUE.md) et [politique de sécurité](SECURITY.md) réécrite : ce que le programme lit et écrit, ses quatre modes, ses limites.
- Mesures du jour, sous Windows 11, sur le commit public `4babd3d` : 874 réussites, 7 cas ignorés, 0 échec ; `go vet` et `govulncheck` sans alerte ; cinq compilations dans trois dossiers du même poste, même empreinte SHA-256 (`faddfdcd…be0d` pour `toutenpdf.exe` 0.1.0) ; aucune connexion TCP ni port UDP vus pendant la conversion de 41 images en ligne de commande.
- Ce qui n'est pas fait : signature du programme, essai sous Windows 10, reproduction de la compilation sur un autre poste, mesure du réseau au double-clic et dans les autres modes.

## 31 décembre 2026 — rangement plus sûr

- Sous Windows, l'original reste verrouillé pendant toute la copie, puis il est retiré par ce même accès : personne ne peut l'écrire ni le remplacer entre-temps. Un fichier tenu par un programme qui interdit son retrait n'est pas copié pour rien.
- Une page modifiée après sa lecture n'est plus rangée comme convertie. Après un rangement incomplet, les pages restantes sont toutes citées.
- Un fichier temporaire impossible à retirer arrête les nouvelles tentatives, au lieu de laisser des copies s'accumuler.
- Un disque qui change l'identité d'un fichier renommé ne rend plus chaque rangement incomplet (cas simulé).
- Déplacements réels entre deux disques NTFS réussis. Limite connue : les [flux NTFS annexes](docs/UTILISATION.md) ne sont pas copiés.

## 30 décembre 2026 — conservation des originaux renforcée

- Après une copie vers un autre disque, l'original n'est retiré que si lui et la copie viennent d'être relus à l'identique et sont toujours les mêmes fichiers. Au moindre doute, les deux restent, et le rangement est annoncé incomplet, à vérifier à la main.
- Nouveaux essais : original remplacé, complété, disparu, verrouillé ou changé en lien ; copie prise, remplacée ou modifiée pendant la relecture. Les déplacements entre disques restent simulés.
- `go test -tags "noasm purego" ./...`, Go 1.27.5, Windows/amd64 : **853 réussites, 7 cas ignorés, 0 échec**, sous-tests inclus. Les nombres varient avec l'environnement et les options.

## 30 décembre 2026 — essai local Windows/amd64

Le 30 décembre 2026, `go test ./...` avec Go 1.27.5 et `GOFLAGS='-mod=readonly -v'` a donné **825 réussites, 12 cas ignorés, 0 échec**, sous-tests inclus. La [recette](docs/RECETTE.md) précise le comptage, les cas ignorés et la génération du WebP avec libwebp directement, sans FFmpeg.

## 26 décembre 2026 — état source public, sans binaire

Référence publique : [commit 4afd40b3](https://github.com/MallorieTP/alchidocs/commit/4afd40b3ffff0242adacb9023ae64819f130db62), arbre Git `0a1e2619875c5812cd7e7caf09ac336813c65d47`.

- Sources MIT-0, génération de fixtures fictives, construction Go locale, instructions de laboratoire Docker limité PNG/JPEG.
- Flux historique images vers PDF, catalogue consultatif ; reconstruction séparée de manifestes, sans moteur Office/OCR ni document protégé inclus.
- Protection des déplacements sans remplacement, vérification de copie entre volumes, conservation des noms résiduels et arrêt si retrait indéterminé. [Marche à suivre](docs/UTILISATION.md), pas de reprise automatique ni garantie de sauvegarde.
- [Licences](docs/LICENCES-ET-DISTRIBUTION.md), notices et politique de [signalement privé](SECURITY.md) ; aucune autorisation implicite de redistribution de binaires.

### Traçabilité des preuves

Le test d'usage JPEG fictif a produit une page avec source inchangée. Les [preuves Docker](docs/DOCKER-LOCAL.md) concernent des identifiants locaux d'images, respectivement 11/11 cas, pas des images distribuées.

Vérification de correspondance des sources au 26/12/2026 : les **152 fichiers** `.go`, `go.mod`, `go.sum`, `Dockerfile`, `.dockerignore` et `scripts/qualifier_docker_batch.py` référencés dans les deux arbres (historique et public ci-dessus) ont des blobs Git identiques. La comparaison de l'ensemble des arbres a trouvé 156 fichiers publics identiques ; seules les différences de fichiers Markdown ont été relevées. Les identifiants Git restent distincts : il ne s'agit pas d'une réexécution des tests sur le commit public, ni d'une preuve de build bit à bit, ni d'une nouvelle qualification des notices. Les résultats restent attachés à leur environnement et date historiques. Pour requalifier le source cloné ou un nouveau build, utiliser les commandes des recettes, noter le commit/identifiant local exact et les échecs et limites.

## Documentation en cours (sans changement de code)

Carte développeur, procédure de contribution et modèles de signalement et de demande de fusion. Aucun moteur, dépendance, contrat, binaire ni licence modifié. La visibilité des modèles GitHub dépend de leur intégration à la branche par défaut ; leur présence en source ne prouve pas une CI, une protection ou une politique de fusion active.
