# Alchidocs au poste de travail

**Avis au 31 décembre 2026 — réserver aux essais sur fichiers fictifs générés.** Le programme est en développement, sans certification ni version publiée annoncée. La construction ne signe pas l’exécutable. La mesure de reconnaissance sur factures ne vaut pas autorisation de traiter des documents réels, sensibles ou fournis par des tiers. Voir [la politique de sécurité](../SECURITY.md), [le journal du projet](../CHANGELOG.md) et [le script de construction](../build.ps1).
[Alchidocs Bureautique](BUREAUTIQUE.md) est un second programme expérimental pour les images et les documents Word (.docx et .docm). Sa diffusion reste suspendue.

## Que fait-il ?

- Il transforme des images en pages PDF au format A4 sur le poste (`imgload/load.go`, `Supported` et `Load`, puis `pdfout/build.go`, `Build` et `imagePDF`).
- Il peut réunir plusieurs images selon leur nom (`group/group.go`, `Make`).
- En mode images au double-clic, il déplace aussi les originaux et peut ranger des fichiers sans rapport dans « Erreurs » (`cli/doubleclic.go`, `runOptions`, puis `run/run.go`, `Execute`).
- **PDF → PowerPoint ou images** fonctionne en conversion ponctuelle. Le rendu PNG/JPEG exige Windows et un auxiliaire à mémoire plafonnée. Voir les [options et bilans](UTILISATION.md#créer-une-présentation-ou-des-images).
- **PDF → Word (DOCX) ou ODT** utilise le texte du PDF et Times New Roman. Aucun OCR, rangement, suivi CSV, MCP ou traitement en surveillance. Les originaux sont relus avant publication sans remplacement. Limites de 128 Mio et 200 pages par PDF. Un fichier peut être créé même sans texte modifiable. Voir les [essais DOCX dans Microsoft Word pour Windows](UTILISATION.md#reprendre-le-texte-dans-word) et le bilan JSON.
- En DOCX, ODT et PPTX, un scan repris reste une image. Son texte n’est pas lu. Si le programme ne peut pas reprendre directement un scan sans texte, seul Windows permet de tenter un rendu de la page à 200 ppp. Les plafonds sont de 40 millions de pixels par rendu et de 500 millions de pixels cumulés pour les images du document. Le bilan indique les pages non reprises.
- Le mode **PDF → Excel (XLSX) ou ODS** lit les PDF pour reprendre les tableaux quadrillés en vrai texte. Aucun OCR, rangement, suivi CSV, MCP ou traitement en surveillance dans ce mode. Les jonctions d’entrée sont refusées. Le classeur temporaire est écrit dans le dossier de sortie puis renommé sans remplacement (`run/tableaux.go`). Voir les [essais et leurs limites](UTILISATION.md#reprendre-un-tableau-dans-excel) et le contrat JSON. Vérifier les chiffres et les colonnes avant utilisation.
- Les modes ODT et ODS utilisent OpenDocument 1.3. Le bilan JSON indique le chemin de sortie dans `odt` ou `ods` si la création est confirmée. Voir les [essais OpenDocument et leurs limites](UTILISATION.md#choisir-un-format-ouvert-pour-libreoffice).

Les références courtes partent de [internal](../internal/). L’examen initial portait sur le programme principal à la révision `4babd3dc381430a664df2b820df849efee91995d`, avec Go 1.27.5 et les options `noasm purego`. Les chemins et les commandes ci-dessous ont été adaptés à la version 0.3.0. Les mesures citées restent celles de la révision initiale. Les essais cités ont été lus pour ce dossier. La suite complète a été lancée le même jour sur cette révision : 874 réussites, 7 cas ignorés, 0 échec.

## Reconnaissance facultative en version 0.4.0

### Qualifier un poste

Microsoft réserve la prise en charge officielle de Windows.Media.Ocr aux applications de bureau ayant une identité de paquet. Alchidocs portable ne possède pas cette identité. La reconnaissance peut fonctionner sur votre poste, sans bénéficier de cette prise en charge officielle.

Sur chaque poste cible, exécutez le programme avec le compte prévu, puis recommencez après une mise à jour du système ou une modification des règles de lancement.

```powershell
.\alchidocs.exe --diagnostic
.\alchidocs.exe --diagnostic --json
```

Le diagnostic indique la version, le système et le plafond du programme. Il dessine « PLAN 4512 » en mémoire et transmet les pixels à l’auxiliaire. L’auxiliaire doit communiquer son plafond avant de recevoir les pixels. Si Windows lit « PLAN4512 », le diagnostic affiche « PLAN4512 » en texte et dans le champ `recognized` du JSON. Seule la comparaison ignore les espaces. Le délai accordé à cet essai est de 15 secondes, hors démarrage du programme. Aucun fichier utilisateur n’est nécessaire.

| Code | Interprétation |
|---|---|
| 0 | Les deux plafonds sont posés et le texte est retrouvé. |
| 1 | Le poste ne satisfait pas à l’essai. Laissez l’OCR désactivé. |
| 2 | Vérifiez les arguments et la sortie de la commande. |

En JSON, consultez `version`, `system`, `memory_capped` pour le processus principal, `ocr_available` pour le résultat de l’essai, `recognized` pour le texte lu et `reason` pour la cause de l’échec. La commande distingue notamment une langue française indisponible, un moteur absent ou non enregistré et une activation refusée avec son code Windows. Si le plafond principal manque, l’essai de lecture ne démarre pas. Si le contrôle initial échoue, la conversion continue sans OCR avec un avertissement (code 1 pour une conversion ponctuelle réussie avec avertissement). En cours de lot, une page en échec reste dans le PDF sans texte.

### Ce que montrent les mesures

Sur le [banc de pages fictives](../scripts/banc-ocr/), les trois champs cherchés ensemble ont été retrouvés sur 10 scans sur 10 à 150 et à 300 points par pouce, sur 10 photos nettes sur 10, sur 9 photos inclinées de 5° sur 10 et sur aucune des 10 photos très floues.

Mesure privée du 31 décembre 2026, non rejouable par un tiers, faite sur un état du code antérieur aux dernières corrections de la version 0.4.0 (révision `8303b25` du dépôt de développement ; le départage des orientations a été retouché depuis) et non refaite depuis : sur 40 factures réelles, non publiées, transformées en images, le programme a retrouvé 163 montants sur 185 et 133 références sur 150 en scan, 165 montants sur 185 et 122 références sur 150 en photo penchée simulée. Un montant ou une référence compte comme retrouvé quand il figure tel quel, espaces mis à part, dans le texte extrait du PDF. Le banc de pages fictives, lui, est rejouable.

Sur les scans, environ neuf références sur dix sont retrouvées. Une recherche qui ne trouve rien ne prouve pas l'absence.

### Fonctionnement et limites

Pour rendre le texte cherchable, le programme relance son propre fichier avec l’argument interne `ocr-auxiliaire`. Il vérifie d’abord la disponibilité du français. Il lance ensuite un processus par image. L’entrée standard transporte la largeur, la hauteur et les pixels en niveaux de gris. L’auxiliaire interroge Windows et écrit d’abord sur sa sortie standard le plafond du processus en octets (entier de 64 bits, octet faible en premier). Si ce nombre manque, vaut zéro ou dépasse 4 Gio, le parent n’envoie rien. En cas de succès, les mots, leurs rectangles et l’angle suivent en JSON. Le processus qui range les fichiers ne charge pas le moteur OCR. Voir [le protocole](../internal/ocr/process.go) et [l’appel Windows](../internal/ocr/winrt_windows.go).

Seul le composant local `Windows.Media.Ocr` en `fr-FR` est utilisé. Alchidocs n’installe rien et n’envoie ni image ni texte sur le réseau pour cette lecture. Les mesures réseau antérieures ne couvrent pas ce mode. Contrôler les deux processus sur le poste cible, y compris les règles de lancement et de protection. Les dossiers partagés et les assistants conservent leurs effets habituels. Le texte invisible peut être copié et indexé comme tout autre contenu du PDF.

Le plafond Windows de 4 Gio s’applique à chaque processus séparément. L’auxiliaire refuse de travailler si son plafond ne peut pas être posé. Le délai de 30 secondes par page commence avant le décodage pour la lecture. Il couvre la préparation en gris et l’auxiliaire, dont la réponse est limitée à 2 Mio. Le programme contrôle l’arrêt à chaque nouvelle demande de données et par bandes de 64 lignes. Une opération de décodage déjà engagée peut dépasser le délai avant le contrôle suivant. L’arrêt interrompt le processus auxiliaire. Celui-ci surveille aussi la fermeture de son entrée et la fin du processus parent. Il dispose de son propre délai de 35 secondes. La surveillance termine le PDF en cours puis s’arrête.

Le programme conserve au plus 100 000 mots et 8 Mio de texte par document. Une page qui ferait dépasser l’une des limites est écartée de la lecture avec les suivantes. Le bilan distingue ces pages des pannes. Trois échecs de lecture consécutifs suspendent la reconnaissance pour le reste du lot. La surveillance conserve cette suspension pendant toute la série en attente, même si le travail est découpé en plusieurs lots internes. Elle démarre même sans le français et revérifie le moteur au début de la série suivante.

La tentative de fabrication avec texte dispose de cinq minutes. En cas d’échec, la fabrication sans OCR retrouve le même délai que lors d’une conversion ordinaire, soit cinq minutes lorsque la limite des entrées est active ou que le document contient un PDF reçu. Ce second délai commence au moment du repli. Seul un échec de la conversion ordinaire peut conduire à écarter un original pour son contenu. L’annulation d’une conversion ponctuelle et les incidents de fichiers qui exigent un contrôle manuel conservent leurs règles. Un avertissement peut donner le code de sortie 1 même si le PDF est créé.

## De quoi a-t-il besoin ?

| Point | Conditions à prévoir | Repères dans les sources |
|---|---|---|
| Poste | La cible de bureau est Windows 11 x64. Windows 10 reste à essayer. La construction vise aussi Linux x64, avec un dialogue au clavier. | `build.ps1`, cibles `amd64`, `ui/ui_other.go`, `ShowForm`. La [recette](RECETTE.md) indique Windows x64 sans préciser l’édition. |
| Droits | Utiliser un compte ordinaire. Permettre la lecture des entrées, la création et le renommage en destination, ainsi que le retrait en entrée si le rangement est demandé. | `run/run.go`, `hold` et `Execute`, `run/move_windows.go`, `probeMove`. |
| Disque | Garder la place pour les originaux, les PDF, une copie temporaire et les traces. Mesurer un lot représentatif fictif. Aucun minimum universel ni quota de stockage trouvé. | `run/run.go`, `writeTemp`, `run/files.go`, `copyThenRemove`, `run/report.go`, `appendReport`, `watch/journal.go`, `write`. |
| Mémoire | Go vise 3,5 Gio. Windows peut refuser le plafond demandé de 4 Gio. Linux tente une limite de données de 5 Gio au plus. Prévoir une limite externe et surveiller les arrêts sans bilan. | `imgload/memory.go`, `SoftMemoryCap`, `cmd/alchidocs/memory.go`, `limitMemory`, puis `capMemory` dans les fichiers propres à chaque système. `watch/watch.go`, `start`, signale le résultat. |

## Quatre modes dans le même exécutable

| Lancement | Accès et effets possibles | Repères |
|---|---|---|
| Double-clic ou glisser-déposer | Pour des PDF seuls, Excel est proposé si une grille est reconnue dans les dix premières pages du premier PDF en deux secondes. Sinon, Word est proposé. Un dépôt mixte ou un dossier garde le mode images. Le choix de conversion ne persiste pas. | `cli/doubleclic.go`, `doubleClick` et `runOptions`. |
| Commande ponctuelle | `--word`, `--odt`, `--excel`, `--ods`, `--pptx` et, sous Windows, `--png` et `--jpeg` laissent les PDF en place. `--pages` exige un seul PDF. Pour produire un PDF, `--allow-pdf` autorise les PDF reçus. Sans `--done` ni `--errors`, les originaux restent en place. Le bilan peut sortir en JSON. `--capabilities` et `--plan` restent consultatifs. | `cli/cli.go`, `cli/tableaux.go` et `conversion/registry.go`. |
| Serveur MCP pour un assistant | `mcp --root` exige au moins un sous-dossier existant, désigné par son chemin complet. Sous Linux, le noyau enferme le serveur dans ces dossiers (Landlock, noyau 5.19 ou plus récent) ; sans cette protection, il refuse de démarrer. Les outils `convert_folder` et `convert_files` contrôlent entrées et destinations, y compris le suivi. Ils peuvent déplacer des fichiers. L’assistant reçoit le bilan et pourrait le transmettre. | `cli/cli.go`, `parseRoots`, `mcpsrv/roots.go`, `CheckRoot` et `within`, `mcpsrv/server.go`, `New`, `Run` et `convert`, `mcpsrv/confine_linux.go`. |
| Surveillance | `--watch` exige une entrée, une sortie et les deux dossiers de rangement. Par défaut, le programme examine le dossier toutes les 30 secondes et attend 120 secondes de stabilité. Un déposant peut demander l’arrêt par fichier. | `cli/cli.go`, `watchConfig`, `watch/watch.go`, `look`, `settled` et `stopRequest`. |

Pour un essai limité au double-clic, interdire les autres lancements, les assistants et les tâches planifiées. **L’empreinte seule ne distingue pas ces modes.** Le même fichier choisit son comportement selon ses arguments (`cli/cli.go`, `ModeOf` et `Main`). Si cette séparation est impérative, exiger un contrôle externe des arguments et vérifier les refus avant accord. Un raccourci seul ne suffit pas.

## Où passent les données ?

| Emplacement | Lectures, écritures et durée | Repères |
|---|---|---|
| Dossier du programme | Le double-clic lit `alchidocs.ini` s’il existe. Par défaut, ce dossier sert aussi d’entrée et contient les sorties `PDF`, `Traités` et `Erreurs`. | `config/ini.go`, `Default` et `Load`. |
| Profil | Le double-clic lit ensuite `%LOCALAPPDATA%\Alchidocs\alchidocs.ini`. Les valeurs personnelles priment. À chaque emplacement, si le nouveau fichier manque, l’ancien reste lu. À la confirmation, les chemins modifiés peuvent remplacer les anciens. Sous Linux, le dossier parent vient de `XDG_CONFIG_HOME` ou de `HOME/.config`. | `cmd/alchidocs/main.go`, `settingsDir`, Go `os/file.go`, `UserCacheDir` et `UserConfigDir`, `config/save.go`, `Save`. |
| Entrées | Le programme énumère les noms et attributs sans descendre dans les sous-dossiers. Il lit les fichiers sélectionnés. Il laisse notamment les noms réservés et, par défaut, les fichiers `.pdf` sur place. | `run/run.go`, `list`, `ignored` et `load`. |
| Sortie et rangement | Il crée les dossiers nécessaires et cherche un nom libre pour chaque PDF et original déplacé. En MCP, la sortie implicite est le sous-dossier `PDF` de la source. Un fichier refusé peut être déplacé entier, même un document bureautique. | `run/run.go`, `hold` et `Execute`, `run/files.go`, `publish` et `moveInto`, `mcpsrv/server.go`, `convertByDefault`. |
| Flux annexes Windows | Le programme lit jusqu’à 4 Kio de `:Zone.Identifier` et reporte si possible les zones 3 ou 4 sur le PDF et les copies. Si la destination refuse la marque, le rangement continue. La zone lue sur la copie temporaire doit rester identique après renommage. Le programme compare les autres flux nommés par empreinte SHA-256. Au-delà de 64 flux ou de 64 Mio cumulés par fichier, ou si la copie des flux échoue, il conserve l’original. Les droits d’origine ne sont pas repris. | `run/zone_windows.go`, `run/streams_windows.go` et `run/files.go`. |
| Suivi facultatif | Au chemin `suivi`, `--report` ou `report`, il contrôle le fichier puis ajoute des lignes CSV avec date, état, chemins, pages ou motif. Un échec du suivi n’annule pas la conversion. | `run/report.go`, `report` et `appendReport`. |
| Journal de surveillance | Les messages vont en sortie standard et, avec `--log`, dans le fichier indiqué. Il contrôle le début du fichier et ajoute dates, chemins, résultats et incidents, parfois un refus de démarrer. Les lignes en attente peuvent se perdre. | `watch/journal.go`, `check`, `line` et `write`, `watch/watch.go`, `noteRefusal` et `record`. |
| Dossier surveillé | La surveillance inscrit la machine, le numéro de processus et la date de début dans `.alchidocs-surveillance`. Elle actualise ce fichier puis le retire à l’arrêt. Si une reprise reste en attente, elle conserve ce fichier avec la mention `;reprise`, qui autorise un redémarrage immédiat même si sa date reste récente. `--stop` crée `.alchidocs-arret`, que la surveillance détecte et retire. | `watch/marker.go`, `claim`, `refresh`, `pause`, `release` et `stop`, `watch/watch.go`, `run`. |
| Dossier des erreurs | La surveillance inscrit le numéro d’essai et les noms des fichiers dans `.alchidocs-en-cours-…` (1 Mio au maximum). Un groupe attend si la liste complète ne peut pas être écrite. Elle y marque chaque page du groupe avant son déplacement. Après une interruption, elle attend le retour du dossier sans le recréer et conserve la note tant que le rangement reste en attente. Elle demande une vérification si la note annoncée manque, si elle détecte une liste incomplète ou si un nom marqué est encore présent en entrée. | `watch/inprogress.go`, `begin`, `end` et `recoverNote`. |
| Temporaires | Les fichiers `.alchidocs-*.tmp` sont créés près du PDF, de la copie, de la note de surveillance ou des réglages personnels. Des restes sont possibles après incident. Sous Windows, le programme tente aussi de maintenir ouverts des fichiers cachés vides `.alchidocs-*.tenu.tmp`, même en entrée. Windows les retire à la fermeture. | `run/run.go`, `writeTemp`, `hold` et `HoldLog`, `run/hold_windows.go`, `pin`, `run/files.go`, `copyThenRemove`, `watch/inprogress.go`, `writeNote`, `config/save.go`, `replace`. |
| Système et échanges | La fenêtre, la console ou le client MCP reçoivent des messages pouvant contenir des chemins. Le programme interroge la mémoire disponible, sous Linux via `/proc/meminfo` et les fichiers de contrôle mémoire dans `/sys/fs/cgroup`. | `cli/cli.go`, `Main`, `ui/console_windows.go`, `Streams`, `imgload/memory_*.go`, `availableMemory` et `linuxMemory`. |

## Ce que montre la lecture du code

**Aucune connexion Internet initiée par l’application n’a été identifiée. Une première mesure, partielle, a été faite le 31 décembre 2026.** En ligne de commande, 41 images ont été converties en 43 secondes ; 60 relevés des connexions TCP et des ports UDP du processus (`Get-NetTCPConnection` et `Get-NetUDPEndpoint`) n’ont rien montré. Cette mesure ne couvre ni le double-clic, ni MCP, ni la surveillance, ni les recherches de noms : la mesure complète décrite plus bas reste à faire sur le poste cible. Pour la révision initiale, la lecture des imports et `go list -deps -tags "noasm purego" ./cmd/alchidocs` recensent 324 paquets sous Windows et 323 sous Linux x64, dont 14 propres au projet dans chaque cas. Cet inventaire ne dit pas quelles fonctions restent dans un binaire donné.

- **Réseau.** Aucun import direct de `net` ou `net/http` dans les paquets applicatifs de cette commande. Go initialise Winsock (`net/fd_windows.go`, `init`). Le SDK MCP propose HTTP et OAuth, mais `mcpsrv/server.go`, `Run`, choisit uniquement l’entrée et la sortie standard. Dans pdfcpu, les fonctions de chargement d’images distantes, de révocation de certificats et de contrôle de liens existent (`primitives/imageBox.go`, `sign/revocate.go`, `validate/xReftable.go`). Aucun appel distant trouvé dans le parcours de `pdfout/build.go`, `Build`. Sa fonction `configuration` impose `Offline=true` et `ValidateLinks=false`. Les essais `TestBuildSansReseau` et `TestVerrousDuReseau` interceptent les recherches de noms pour un PDF contenant un lien.
- **Registre et environnement.** Aucun réglage applicatif dans le registre ni écriture directe trouvée. Go peut lire les fuseaux horaires et les associations de fichiers (`time/zoneinfo_windows.go`, `initLocal`, et `mime/type_windows.go`, `initMimeWindows`). Le profil dépend de l’environnement. Le fichier INI refuse les variables dans les chemins (`config/ini.go`, `parse`). Go et ses bibliothèques consultent aussi des variables, notamment `GOMEMLIMIT`, `GODEBUG`, `MCPGODEBUG` et `JSONSCHEMAGODEBUG` (Go `runtime/mgcpacer.go` et `runtime/proc.go`, SDK `internal/mcpgodebug`, `jsonschema/infer.go`). `pdfout/build.go`, `init`, désactive le dossier de configuration de pdfcpu.
- **Programmes et privilèges.** Le mode OCR lance le même exécutable sans demander d’élévation. En dehors des appels à Windows pour la reconnaissance, le contrôle du plafond et la surveillance du parent, les usages de `syscall` concernent les fichiers, les erreurs système et les signaux (`plainfile/open_*.go`, `run/move_*.go`, `run/noreplace.go`, `run/run.go`, `watch/signal_*.go`). Le SDK importe `os/exec` pour `CommandTransport` (`mcp/cmd.go`), non sélectionné ici. La commande distincte `cmd/alchidocs-batch` lance le convertisseur (`batch`) et le générateur `scripts/fixtures` lance FFmpeg (`main`). Ne pas les confondre avec l’application.
- **Originaux.** Le rangement renomme le fichier ou le copie puis **supprime le fichier de départ** après relecture et comparaison SHA-256. Si le résultat est incertain, arrêter toute relance et contrôler les deux emplacements. Une copie déjà publiée peut subsister. Voir `run/files.go`, `moveInto` et `copyThenRemove`, et `TestResidualStopsRemainingBatch`.

**Mesure à faire sur le poste.** Dans un environnement isolé, relever l’empreinte du fichier. Activer la journalisation des connexions autorisées et refusées, des recherches DNS et des ports en écoute avant le lancement. Relever le numéro du processus. Comparer le repos, le démarrage, une conversion fictive et la fermeture. Répéter pour chaque mode envisagé, avec un client local pour MCP. Distinguer le programme, Windows, l’antivirus et la synchronisation. Conserver les horaires et les résultats. Examiner toute tentative inexpliquée avant accord.

## Mise en place et entretien

Pour une installation gérée, voir [Fabriquer et signer le paquet MSIX](VERSION-INSTALLEE.md). Les étapes ci-dessous concernent le fichier simple.

1. Réserver la modification du dossier du programme aux administrateurs. Conserver les licences fournies (`build.ps1`). Obtenir l’empreinte SHA-256 par un canal indépendant. Comparer avec `Get-FileHash .\alchidocs.exe -Algorithm SHA256`. Faire tester une règle par empreinte AppLocker ou WDAC sur ce fichier précis. Aucune règle n’a été essayée ici.
2. À côté du programme, poser un `alchidocs.ini` commun en UTF-8. Donner des chemins complets distincts à `entree`, `sortie`, `traites` et `erreurs`. Réserver un autre dossier à `suivi` si nécessaire. Les chemins relatifs partent du programme. Ces valeurs sont modifiables par le profil et ne limitent pas les autres modes (`config/ini.go`, `Load` et `parse`, `cli/cli.go`, `Main`).
3. Privilégier des dossiers locaux dédiés, hors partage, OneDrive et SharePoint. Windows ou un outil de synchronisation peut transférer les fichiers et propager les déplacements. Si une intégration est envisagée, essayer séparément disponibilité hors ligne, conflits, droits et restauration. Un avertissement de chemin réseau ne détecte pas tous les lecteurs montés (`cli/paths.go`, `RemoteWarnings` et `remoteShare`).
4. Aucun mécanisme de mise à jour automatique trouvé dans `cmd/alchidocs/main.go`, `start`, et `cli/cli.go`, `Main`. Pour remplacer le fichier, arrêter les traitements, conserver le précédent avec son empreinte, contrôler la provenance du nouveau, adapter la règle et refaire un essai fictif. Revenir au précédent en cas d’écart. Suivre les composants selon [SECURITY.md](../SECURITY.md).

## Limites à retenir

- Chaque inventaire est limité à 1 000 entrées, même celles écartées. La surveillance répète ces inventaires. Plafonds de 512 Mio par fichier et pour le cumul des sources d’un document, et de 200 millions de pixels par image. D’autres contrôles peuvent refuser plus tôt (`run/run.go`, `list`, `readEntries` et `convert`, `imgload/load.go`, `checkSize`, `imgload/memory.go`, `checkMemory`).
- Le délai de cinq minutes vise la fabrication du PDF, y compris à partir d’images seules. Il ne borne ni toute la lecture ni tout le processus (`run/run.go`, `convert` et `writeTemp`). Ce délai arrête une fabrication trop longue, mais un PDF terminé au moment où le délai expire est publié. Les décodeurs HEIC, TIFF et PDF traitent des formats complexes. Contrôler le contenu, le nombre et l’ordre des pages (`imgload/load.go`, `Load`, `group/group.go`, `Make`).
- **Aucun nettoyage des PDF reçus.** Un PDF accepté seul peut ressortir à l’identique, avec scripts, pièces jointes et métadonnées. Une fusion ne garantit pas leur retrait (`pdfout/build.go`, `Build`). Écarter `--allow-pdf` des usages ordinaires.

## Questions fréquentes

| Question | Réponse |
|---|---|
| Des données personnelles peuvent-elles apparaître ? | Oui, dans les pages, les noms, les chemins, les bilans et les traces décrites plus haut. Restreindre leur accès et fixer leur durée de conservation. |
| Le journal prouve-t-il que tout a été traité ? | Non. Le suivi est facultatif et des lignes peuvent manquer. Rapprocher les entrées, sorties et originaux avant toute reprise. |
| Faut-il exclure le programme de l’antivirus ? | Aucune exclusion conseillée. Analyser le fichier et les sorties. La compatibilité avec la protection du poste reste à essayer. |
| Faut-il un proxy ? | Aucun besoin identifié pour la conversion locale. Examiner séparément le client MCP et les dossiers distants. |
| Faut-il un compte de service ? | Aucun pour le double-clic. Si la surveillance est un jour autorisée, lui réserver un compte sans privilèges et des dossiers isolés. |
| Que sauvegarder ? | Conserver les originaux avant rangement et tester la restauration. Le PDF ne remplace pas l’original. |
| Comment désinstaller ? | Arrêter les traitements, retirer les éventuelles tâches et autorisations, puis le programme et ses réglages selon la politique interne. Inventorier séparément documents, traces et temporaires avant tout nettoyage. |
