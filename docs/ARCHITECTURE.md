# Carte développeur

Cette carte décrit le code en développement. Elle ne qualifie pas un déploiement. Lire le [README](../README.md), puis le [parcours utilisateur fictif](UTILISATION.md) et les [preuves de recette](RECETTE.md). Travailler dans une copie neuve, avec aucun fichier réel.

## Trois points d'entrée

| Point d'entrée | Flux et limites |
|---|---|
| [cmd/alchidocs](../cmd/alchidocs/main.go) | Lanceur principal : choisit le mode, initialise la limite mémoire disponible, délègue à `internal/cli` et à l'interface native. Conversion historique images → PDF ; CLI, double-clic, surveillance et MCP ont des options et effets distincts. |
| [cmd/alchidocs-batch](../cmd/alchidocs-batch/main.go) | Wrapper Docker Linux de laboratoire, avec garde-fous du runtime, copies temporaires, PNG/JPEG fictifs seulement. Produit des PDF neufs et un manifeste de résultat ; pas de serveur HTTP, pas de surveillance ni de moteur Office/OCR. Suivre la [recette Docker](DOCKER-LOCAL.md), pas l'entrypoint historique à sa place. |
| [cmd/alchidocs-reconstruction](../cmd/alchidocs-reconstruction/main.go) | Laboratoire séparé, consommant des manifestes normalisés et des fichiers fictifs associés au PDF source, non un convertisseur de PDF arbitraire. Pas d'appel automatique depuis le flux normal. |

## Du fichier au résultat

Pour un dépôt de PDF seuls, [PreferExcel](../internal/run/word.go) cherche une grille avec `lecture.Read` et `tableau.HasTable` dans les dix premières pages du premier PDF. Il utilise le même plafond mémoire que la conversion. Après deux secondes ou en cas de doute, le choix revient à Word.

La fenêtre et les commandes `--word`, `--odt`, `--excel`, `--ods`, `--pptx`, `--png` et `--jpeg` partagent la [gestion du lot](../internal/run/tableaux.go). Avant chaque renommage sans remplacement, le programme relit l’original octet par octet et vérifie l’arrêt demandé.

- Pour le texte, `word.Convert` produit le [DOCX](../internal/cli/word_integration_test.go) et `word.ConvertODT` l’[ODT](../internal/word/odt.go). Le [contrôle avant publication](../internal/run/word.go) vérifie le texte et les dessins écrits. Il signale les pages vides et refuse la sortie si elles le sont toutes. Un rectangle blanc couvrant la page reste écrit mais ne compte pas comme contenu.
- Pour les grilles, `tableau.Extract` précède `tableau.XLSX` ou `tableau.ODS`. Sans tableau repris, aucun classeur XLSX ou ODS n’est créé.
- `word.ConvertPPTX` crée une diapositive par page. Les mêmes règles de publication s’appliquent.
- En DOCX, ODT et PPTX, un scan repris reste une image, sans lecture de son texte. Sous Windows uniquement, [le secours](../internal/rendu/rendu.go) ouvre une seule session à 200 ppp pour les scans sans texte qui le nécessitent. Avant chaque demande, le lecteur vérifie les plafonds de 40 millions de pixels par rendu et de 500 millions de pixels cumulés par document. Il contrôle ensuite les dimensions reçues. Une session interrompue ne redémarre pas pour les scans suivants.
- Pour les exports PNG et JPEG sous Windows, [le rendu](../internal/rendu/process.go) conserve le document ouvert dans un auxiliaire plafonné. Après une panne ou un délai dépassé, la page suivante repart dans un nouvel auxiliaire. [Chaque image](../internal/run/images.go) est publiée séparément.
- ODT et ODS partagent l’[écriture OpenDocument 1.3](../internal/odf/odf.go). Voir les [essais des commandes](../internal/cli/odf_test.go) et les [mesures de rendu et de contenu](UTILISATION.md#choisir-un-format-ouvert-pour-libreoffice).

Le parcours historique des images suit ces étapes.

```text
Options CLI ou réglages d'interface
  → liste et regroupement des sources
  → décodage des images et construction PDF
  → sortie neuve et, uniquement si le mode le demande,
    déplacement des originaux vers des dossiers distincts
  → bilan, avertissements ou arrêt en cas d'état incertain
```

| Module(s) | Responsabilité |
|---|---|
| [cli](../internal/cli), [ui](../internal/ui), [config](../internal/config) | Lecture des arguments, aiguillage, interface et plan d'interaction, réglages INI pour double-clic/glisser-déposer. |
| [run](../internal/run), [group](../internal/group) | Orchestration de lots, regroupement des noms, création du résultat et déplacements demandés, bilan et suivi CSV. |
| [imgload](../internal/imgload), [pdfout](../internal/pdfout) | Reconnaissance/décodage raster, orientation, bornes de mémoire, construction PDF et traitement de certains PDF existants (pas de garantie d'assainissement). |
| [plainfile](../internal/plainfile), [linktest](../internal/linktest) | Primitives de lecture bornée et fichier ordinaire ; tests de liens pour les essais uniquement. Ne pas confondre ces primitives avec une isolation du système entier. |
| [watch](../internal/watch), [mcpsrv](../internal/mcpsrv) | Surveillance, journal et marqueurs ; interface MCP restreinte à des racines déclarées, que le noyau fait respecter sous Linux. Non utilisés pour la première recette ; ne pas expérimenter sur des dossiers de travail. |
| [conversion](../internal/conversion), [office](../internal/office) | Catalogue consultatif `alchidocs.capabilities/1`, plan de conversion et prélecture Office, moteurs externes bloqués ; une route décrite ou une prévalidation n'autorise pas son exécution. |
| [tableau](../internal/tableau) | Interface de lecture des tableaux quadrillés en vrai texte et de création XLSX ou ODS. Hors surveillance, MCP et programme Bureautique. |
| [reconstruction](../internal/reconstruction) | Laboratoire séparé de construction DOCX/PPTX/XLSX/CSV depuis des entrées normalisées et contrôlées. |

## Configuration, données et contrats

Le [fichier INI commenté](../alchidocs.exemple.ini) s'applique au double-clic et au glisser-déposer, pas à la CLI, à la surveillance ni au MCP. Pour la GUI, les réglages à côté de l'exécutable sont complétés par les réglages utilisateur ; les chemins relatifs restent liés au dossier du programme. Sous Windows les réglages d'utilisateur résident dans le profil local. La CLI reçoit ses dossiers en arguments, et la recette de première utilisation omet volontairement le rangement. Ne jamais substituer le double-clic à cet exemple : il peut ranger les fichiers.

Le catalogue et le plan sont consultatifs ; voir les modes et codes de sortie dans l'aide. Les entrées et sorties du laboratoire Docker sont dédiées et bornées. Le reconstructeur consomme un manifeste avec `format`, `source_sha256` et pages numérotées, fichiers simples et SHA-256 ; une page image précise aussi dimensions. Pour les tables, le contrat comporte des lignes/cellules et une attestation explicite de vérification ; une attestation fournie ne constitue pas à elle seule une preuve humaine. DOCX restitue du texte éditable approximatif, PPTX une image par page non éditable, XLSX/CSV seulement des cellules vérifiées. Ni signatures ni mise en page complexe garanties, pas d'inférence de formules ou valeurs.

Le résultat historique peut contenir des avertissements après création d'un PDF. Les noms résiduels d'un déplacement indéterminé sont préservés ; arrêt du lot/surveillance et inspection avant toute relance, pas de garantie transactionnelle ni sauvegarde intégrée. Voir [utilisation et reprise](UTILISATION.md).

## Construire et vérifier

Go 1.27.5, CGO désactivé, tags `noasm purego`, modules déclarés dans `go.mod/go.sum`. Le [générateur synthétique](../scripts/fixtures/main.go) utilise FFmpeg avec libwebp pour la fixture WebP. Suivre les commandes du [README](../README.md) et [RECETTE](RECETTE.md). Les tests sont proches des modules ; [le banc Docker](../scripts/qualifier_docker_batch.py) est distinct. Comparer les versions et limites dans le [journal](../CHANGELOG.md). Les documents tiers, conversions protégées, moteurs non fournis et usages sensibles restent hors qualification. Ne pas distribuer d'image ou d'exécutable sans les contrôles de [licence et distribution](LICENCES-ET-DISTRIBUTION.md) et de [sécurité](../SECURITY.md).
