# Carte développeur

Cette carte décrit le code source public de référence `4afd40b3ffff0242adacb9023ae64819f130db62`. Elle ne qualifie pas un déploiement. Lire le [README](../README.md), puis le [parcours utilisateur fictif](UTILISATION.md) et les [preuves de recette](RECETTE.md). Travailler dans une copie neuve, avec aucun fichier réel.

## Trois points d'entrée

| Point d'entrée | Flux et limites |
|---|---|
| [cmd/alchidocs](../cmd/alchidocs/main.go) | Lanceur principal : choisit le mode, initialise la limite mémoire disponible, délègue à `internal/cli` et à l'interface native. Conversion historique images → PDF ; CLI, double-clic, surveillance et MCP ont des options et effets distincts. |
| [cmd/alchidocs-batch](../cmd/alchidocs-batch/main.go) | Wrapper Docker Linux de laboratoire, avec garde-fous du runtime, copies temporaires, PNG/JPEG fictifs seulement. Produit des PDF neufs et un manifeste de résultat ; pas de serveur HTTP, pas de surveillance ni de moteur Office/OCR. Suivre la [recette Docker](DOCKER-LOCAL.md), pas l'entrypoint historique à sa place. |
| [cmd/alchidocs-reconstruction](../cmd/alchidocs-reconstruction/main.go) | Laboratoire séparé, consommant des manifestes normalisés et des fichiers fictifs associés au PDF source, non un convertisseur de PDF arbitraire. Pas d'appel automatique depuis le flux normal. |

## Du fichier au résultat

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
| [reconstruction](../internal/reconstruction) | Construction limitée de DOCX/PPTX/XLSX/CSV depuis entrées normalisées et contrôlées ; direction directe PDF → bureautique indisponible. |

## Configuration, données et contrats

Le [fichier INI commenté](../alchidocs.exemple.ini) s'applique au double-clic et au glisser-déposer, pas à la CLI, à la surveillance ni au MCP. Pour la GUI, les réglages à côté de l'exécutable sont complétés par les réglages utilisateur ; les chemins relatifs restent liés au dossier du programme. Sous Windows les réglages d'utilisateur résident dans le profil local. La CLI reçoit ses dossiers en arguments, et la recette de première utilisation omet volontairement le rangement. Ne jamais substituer le double-clic à cet exemple : il peut ranger les fichiers.

Le catalogue et le plan sont consultatifs ; voir les modes et codes de sortie dans l'aide. Les entrées et sorties du laboratoire Docker sont dédiées et bornées. Le reconstructeur consomme un manifeste avec `format`, `source_sha256` et pages numérotées, fichiers simples et SHA-256 ; une page image précise aussi dimensions. Pour les tables, le contrat comporte des lignes/cellules et une attestation explicite de vérification ; une attestation fournie ne constitue pas à elle seule une preuve humaine. DOCX restitue du texte éditable approximatif, PPTX une image par page non éditable, XLSX/CSV seulement des cellules vérifiées. Ni signatures ni mise en page complexe garanties, pas d'inférence de formules ou valeurs.

Le résultat historique peut contenir des avertissements après création d'un PDF. Les noms résiduels d'un déplacement indéterminé sont préservés ; arrêt du lot/surveillance et inspection avant toute relance, pas de garantie transactionnelle ni sauvegarde intégrée. Voir [utilisation et reprise](UTILISATION.md).

## Construire et vérifier

Go 1.27.5, CGO désactivé, tags `noasm purego`, modules déclarés dans `go.mod/go.sum`. Le [générateur synthétique](../scripts/fixtures/main.go) utilise FFmpeg avec libwebp pour la fixture WebP. Suivre les commandes du [README](../README.md) et [RECETTE](RECETTE.md). Les tests sont proches des modules ; [le banc Docker](../scripts/qualifier_docker_batch.py) est distinct. Comparer les versions et limites dans le [journal](../CHANGELOG.md). Les documents tiers, conversions protégées, moteurs non fournis et usages sensibles restent hors qualification. Ne pas distribuer d'image ou d'exécutable sans les contrôles de [licence et distribution](LICENCES-ET-DISTRIBUTION.md) et de [sécurité](../SECURITY.md).
