# Licences et distribution

Le code d'origine conserve [MIT-0](../LICENSE). Les droits des dépendances sont distincts. Le dépôt public contient les sources, pas une distribution exécutable. Conserver intégralement les textes et notices de [LICENCES-TIERCES.md](../LICENCES-TIERCES.md) avec toute copie concernée ; le document recense la compilation actuelle, et doit être revu si les modules, tags de compilation ou moteurs changent. Licences des 19 modules directs/transitifs :

| Licence | Modules |
|--|--|
| MIT | gen2brain/h265 ; clipperhouse/uax29/v2 ; google/jsonschema-go ; mattn/go-runewidth ; segmentio/asm ; segmentio/encoding |
| BSD-3-Clause | hhrutter/tiff ; yosida95/uritemplate/v3 ; golang.org/x/{crypto,image,oauth2,sync,sys,text,time} ; bibliothèque standard Go |
| Apache-2.0 | xdg-go/stringprep ; pdfcpu/pdfcpu (aussi BSD-3-Clause et MIT pour composants internes) |
| MIT et Apache-2.0 sur portions différentes | modelcontextprotocol/go-sdk (transition, docs CC-BY-4.0) ; go.yaml.in/yaml/v3 |

Versions exactes dans go.mod/go.sum. Les 26 fichiers racine LICENSE/NOTICE/PATENTS des modules présents dans le cache de test ont été comparés aux textes de LICENCES-TIERCES.md. Les notices internes recensées de TIFF et pdfcpu ainsi que la bibliothèque standard Go figurent aussi dans ce document. Ces indications ne valent pas vérification juridique exhaustive, ni droits sur des médias. Les règles de conservation des avis, copyrights, NOTICE et clauses brevets applicables demeurent. Aucun octet du cache modules n'est joint au snapshot. Les sources ne comportent pas de polices embarquées ni installateurs.

Le module h265 indique que son décodeur est porté depuis rust_h265 et oxideav-h265, avec les avis MIT correspondants. Il précise également qu'aucun droit sur brevets HEVC n'est concédé. Avant publication de binaires encodant/décodant HEVC, examiner obligations de brevets selon territoire et usage, ou désactiver le format et requalifier le produit. Le MIT-0 du projet n'efface pas cette question.

Moteurs externes non inclus : LibreOffice (MPL-2.0 et composants sous licences diverses, contributions MPL-2.0/LGPL-3.0+), Poppler (copyleft GPL et composants distincts), Tesseract et données OCR (Apache-2.0), polices DejaVu (Bitstream Vera + conditions dérivées) et Liberation (OFL-1.1 en amont; vérifier version Debian spécifique), OpenSymbol (licence à vérifier dans le paquet). Les exécutables séparés ne sont pas relicenciés par MIT-0. Aucun qpdf dans ce snapshot ou le verrou moteur contrôlé ; s'il est ajouté ultérieurement, vérifier son Apache-2.0 et ses dépendances. FFmpeg à utiliser uniquement comme outil externe de génération synthétique ; ses options de licence varient selon build, aucun binaire/codec tiers n'est livré.

Une distribution d'image Docker/binaire OS est un produit distinct et demande la nomenclature complète de composants et versions, notices exactes des archives Debian, accès aux sources correspondantes selon conditions copyleft et avis de sécurité, vérification des licences polices/données/brevets. La recette d'essai interne recensait 269 paquets, ce n'est pas un SBOM SPDX complet. La mise à disposition de simples sources applicatives ne signifie pas distribution de ces paquets.

Sources officielles : https://spdx.org/licenses/MIT-0 ; https://apache.org/licenses/LICENSE-2.0 ; https://spdx.org/licenses/AGPL-3.0-only.html ; https://www.libreoffice.org/licenses/ ; https://packages.debian.org/bookworm/poppler-utils ; https://github.com/tesseract-ocr/tesseract ; https://github.com/tesseract-ocr/tessdata ; https://github.com/dejavu-fonts/dejavu-fonts/blob/master/LICENSE ; https://github.com/liberationfonts/liberation-fonts/blob/main/LICENSE ; https://qpdf.readthedocs.io/en/11.7/license.html .

Un avis secondaire Apache-2.0 dans segmentio/encoding/json/fuzz n'est pas repris séparément par le fichier historique : ce package de fuzz n'apparaît pas dans la liste des dépendances de compilation des exécutables et du générateur. Ne pas redistribuer le module source complet sans reprendre également cet avis. Le snapshot ne contient aucun module vendored.
