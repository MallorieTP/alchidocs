# Alchidocs : laboratoire Docker local, source uniquement

Ce Dockerfile propose un environnement autonome de démonstration **Linux amd64**, sans suite bureautique propriétaire, compte, API, serveur HTTP, réseau au runtime ou moteur externe. Le code CLI historique est compilé avec le wrapper batch séparé. **Aucune image ni exécutable précompilé n'est distribué.** Ce n'est pas le worker Office/OCR et ne traite pas de fichiers protégés. Docker Desktop avec conteneurs Linux sur Windows amd64 a été testé; Linux amd64 natif n'a pas été essayé sur une autre machine, ARM et conteneurs Windows non qualifiés. Le binaire Go historique peut embarquer le code h265 MIT/HEVC même si le wrapper bloque ces formats : revue brevets et droits avant toute distribution d'image ou binaire. Les licences Go et leurs notices sont celles du dépôt. Pas de licence d'Office ou services propriétaires requise pour compiler le cœur; vérifier les dépendances avant publication.

## Construire depuis les sources

Docker Engine/BuildKit local en mode Linux amd64, cgroup v2 et accès Internet au **build seulement**. Choisir le contexte local avant de construire (`docker context show`). Go officiel `1.27.5` par digest exact (3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a). Le build télécharge uniquement les modules Go déclarés via proxy.golang.org/sum.golang.org et `go mod verify`; compilation, vet wrapper sans réseau. CGO=0, tags noasm purego, GOTOOLCHAIN local, mod readonly; scratch final contenant 2 binaires compilés localement et licences, aucun shell. `.dockerignore` allowlist n'inclut ni dossiers de données, ni config privée, ni git, ni fixtures locales. Ne placez pas de documents à côté du Dockerfile. Le build normal ne prétend pas refaire toute la suite Go (générateur synthétique FFmpeg et tests distincts).

```
docker build --platform linux/amd64 --pull=false --target core-batch -t alchidocs-core:local .
docker image inspect alchidocs-core:local --format '{{.Id}}'
```

L'ID d'image est local exact, pas une promesse de reproduction byte-à-byte interbuild. Ne distribuez pas ce binaire ou image (HEVC et dépendances à revoir, aucune certification). Cette image se limite à la conversion par lots de PNG et JPEG fictifs.

## Recette synthétique portable

Python 3 de l'hôte (uniquement pour le banc de tests, non nécessaire au runtime). Le script génère ses propres motifs PNG, utilise un nouveau dossier de preuves privé (avec sortie dédiée accessible UID10001; sous Linux le banc rend uniquement ce nouveau dossier de sortie 0777 derrière un parent privé 0700, jamais un dossier réel). Confirme ID local et inspect Docker avant chaque démarrage, désactive pull/log persistant, détruit uniquement ses propres conteneurs, refuse `python -O`. Source originals SHA avant/après et sorties vérifiées. Pour JPEG, `scripts/fixtures` peut générer un `petit.jpg` synthétique (Go 1.27.5, FFmpeg libwebp requis pour la suite complète, voir README) ; seul ce fichier exact SHA `6defe28df651bd14a8bcc71d6f8c0826ee274fec62bc57bde23e97bf28c233d1` accepté en option de recette.

```
python3 scripts/qualifier_docker_batch.py --image sha256:<id-local> --out <nouveau-dossier-prive>
# Option : --jpeg-fixture <dossier-fixtures-synthetiques>/petit.jpg
```

La commande seule lance **10 cas**. Pour inclure le onzième (conversion PNG + JPEG), ajoutez `--jpeg-fixture testdata/petit.jpg` à la commande avec le fichier synthétique attendu. Utilisez un nouveau dossier de sortie à chaque exécution.

## Exécution locale strictement laboratoire, par lots fermés

Lancer uniquement avec copies de fixtures générées, pas de document réel (l'opt-in atteste votre intention, le logiciel ne peut pas savoir si vos fichiers sont fictifs). Ne pas utiliser sur fichiers envoyés par un tiers, données personnelles ou professionnelles. Dossiers exclusivement dédiés, absolus et distincts, sans liens ni autres fichiers; sortie neuve et vide accessible UID10001. Linux natif peut nécessiter un dossier de sortie dont propriétaire UID10001 ou ACL le permettent, sans rendre un dossier de travail accessible; ne jamais modifier un dossier existant. Lancer Docker depuis son contexte local, vérifier exactement les montages, jamais un Docker socket, `/home`, NAS entier ou secrets. Si cette configuration n'est pas disponible, ne pas relâcher les garde-fous.

```
docker run --rm --pull never --network none --read-only \
  --cap-drop ALL --security-opt no-new-privileges:true --user 10001:10001 \
  --memory 1g --memory-swap 1g --cpus 1 --pids-limit 128 --log-driver none \
  --tmpfs /work:rw,noexec,nosuid,nodev,size=512m,uid=10001,gid=10001,mode=0700 \
  --tmpfs /tmp:rw,noexec,nosuid,nodev,size=256m,mode=1777 \
  --mount "type=bind,source=/chemin/absolu/fixtures,target=/in,readonly" \
  --mount "type=bind,source=/chemin/absolu/sortie-neuve,target=/out" \
  sha256:<id-local> --lab-synthetic
```

Refus sans opt-in explicite (pas de CMD implicite), ou avec autre argument. Le wrapper vérifie root/entrée RO, sortie RW, UID/GID, caps nulles, no-new-privileges, seccomp, routes et cgroup v2, tmpfs bornés/noexec/nosuid/nodev, aucun socket Docker. Le banc hôte inspecte également les deux montages exacts, pas de port, pas de device, pas de privilège. Il ne faut pas changer l'entrypoint : l'administrateur hôte peut outrepasser ces protections, il n'est pas isolé du moteur Docker. Pour une utilisation réelle nécessiterait validation IT, VM/ACL et quotas disque hôte, inspection indépendant du code, tests de sûreté, revue CVE et signatures. Les tmpfs n'offrent pas une garantie d'effacement physique (swap/hôte). L'absence de réseau ne corrige pas une faille de parseur.

Limites : 1–20 fichiers réguliers simples nommés ASCII PNG/JPEG, extension réellement cohérente au `image.DecodeConfig`, dimensions ≤6000 de côté/36 Mpixels, ≤16 Mio/fichier et ≤64 Mio cumul; refuser liens symboliques/hardlinks signalés par le filesystem, collisions de casse, faux format, PDF reçu, sortie préexistante. Les fichiers sont copiés vers tmpfs avant traitement par le cœur Go, qui peut déplacer ses copies seulement. Aucun accès en écriture au dossier source; SHA originales comparées après. Timeout cœur 120s, banc 145s (l'orchestrateur hôte doit tuer son propre conteneur en cas de dépassement), sortie cumulée ≤64 Mio par vérification avant publication (pas de quota disque hôte dur), un PDF neuf par image, `/out/resultat/manifest.json` source et sortie SHA. Aucun groupement, watcher, MCP, PDF input, Office/OCR, mot de passe, ports ou reconstruction automatique dans cet entrypoint. Format source plus large de l'application historique n'est pas accessible avec ce wrapper volontairement étroit; les modes de laboratoire restent hors de ce conteneur.

## Preuve réelle 26/12/2026

Image testée finale `sha256:46b9c3f66aea9efd921009b75b699a0abc5eb758b1544add2714b73a1c256fa0`, taille 26,895,070 octets, build depuis copie neuve de source, code MIT-0 candidat. 11/11 : conversion de 2 PNG simples, conversion PNG + JPEG synthétique, refus argument absent, PDF reçu, faux PNG, BMP déguisé PNG, racine writable, input writable, sortie occupée, argument watch, hardlink. SHA sources inchangés, pas de conteneur restant. Les PDF positifs s'ouvrent avec PDFInfo, 1 page, sans chiffrement, JS ni formulaire. Rendu des deux PNG vérifié centres RGB [220,10,20]/[20,200,40], rendu JPEG motif dégradé et carrés rouge/bleu inspecté. Rapport SHA `9DB41D76D9A26EFCD2DCDF97D3826E9F1DEDCB63B771786D2348F87166A412C6`. Tous tests fictifs, aucune affirmation de compatibilité ARM/Windows natif, sécurité universelle, traitement professionnel, publication ou image distribuée.

Rejeu indépendant depuis le snapshot source final : build avec cache local contrôlé et mêmes fichiers de compilation, ID local `sha256:9d2f19ba6dcdbbeba0982ace2a335899d7c7617bdb6a14481b5cf90b2a9dd8f0` ; 11/11 cas, source inchangée, nouveau rapport SHA-256 `3a5dd1818873c20ee348473b60c897abcf4b430601d86182e604e785744043c6`. L'identifiant de l'image diffère du premier build (attestation/métadonnées distinctes) : le rejeu sur cet ID exact, et non l'identité bit-à-bit de l'image, constitue la preuve. Aucune image redistribuée.

## Commandes PowerShell (Docker Desktop en mode Linux amd64)

La construction et le banc synthétique ci-dessus utilisent des commandes monolignes qui fonctionnent également dans PowerShell. Avec Python 3 disponible sous `python`, obtenir l'ID exact de l'image déjà construite, puis lancer la recette dans un **nouveau dossier** :

```powershell
$image = docker image inspect alchidocs-core:local --format '{{.Id}}'
if ($LASTEXITCODE -ne 0) { throw 'Image locale non disponible.' }
python scripts/qualifier_docker_batch.py --image $image --out recette-docker-neuve
```

La commande PowerShell ci-dessus lance 10 cas. Pour les 11 cas des essais historiques, ajoutez `--jpeg-fixture testdata/petit.jpg` à la ligne Python.

Sur Linux, `python3` est utilisé dans l'exemple précédent. Les résultats décrits ci-dessus correspondent aux images historiques testées ; un nouveau build crée un ID local différent et doit être requalifié. Le wrapper copie les entrées dans son espace de travail isolé ; aucune manipulation d'originaux du dossier monté en lecture seule n'est attendue. Si le banc échoue (y compris lors d'un déplacement dans son espace de travail), ne relancez pas aveuglément : conserver les preuves, lire le bilan et suivre [la procédure de vérification](UTILISATION.md). Ne pas assouplir les montages ni remplacer l'entrypoint.
