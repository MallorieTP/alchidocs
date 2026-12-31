# Politique de sécurité d’Alchidocs

**Au 31 décembre 2026, Alchidocs est un candidat de développement non certifié.** Aucune version binaire publiée n’est annoncée dans le [journal du projet](CHANGELOG.md). Le [script de construction](build.ps1) produit une empreinte SHA-256 sans signer le programme. Le numéro inscrit à la compilation ne vaut pas publication. Consultez [les contrôles de version](docs/VERSION.md) avant d’ouvrir un fichier reçu.

**Utilisez uniquement les fichiers fictifs générés pour les essais.** Ne traitez aucun document sensible ou fourni par un tiers. Ne donnez pas accès à des agents distants et ne surveillez aucun dossier de travail. Ne contournez aucun refus lié au format, aux droits ou au chiffrement. Les conversions expérimentales du [catalogue](internal/conversion/registry.go) restent désactivées. Le prototype protégé n’est pas distribué ici.

## Reconnaissance de texte sous Windows

Microsoft réserve la prise en charge officielle de Windows.Media.Ocr aux applications de bureau ayant une identité de paquet. Alchidocs portable ne possède pas cette identité. La reconnaissance peut fonctionner sur votre poste, sans bénéficier de cette prise en charge officielle. Qualifiez chaque poste avec `.\alchidocs.exe --diagnostic` avant usage et après une mise à jour de Windows. La commande fabrique son image en mémoire. Un succès sur cette image ne garantit ni la qualité des lectures suivantes ni la confidentialité du texte ajouté, qui peut être copié et indexé.

Si le diagnostic échoue, laissez l’OCR désactivé. Si le moteur ou le français manque, la conversion continue sans texte avec un avertissement. Consultez le [guide du service informatique](docs/SERVICE-INFORMATIQUE.md).

## Signaler un défaut

1. Utilisez le canal privé de signalement de vulnérabilités du dépôt s’il est proposé. Sa disponibilité n’est pas confirmée. À défaut, demandez à l’équipe de maintenance un moyen de contact privé avant d’envoyer les éléments.
2. Ne publiez aucun document réel, secret ou détail permettant d’exploiter un défaut non corrigé. N’ouvrez pas de ticket public détaillé. Ne faites aucun essai sur des données ou un système sans autorisation.
3. En privé, indiquez la révision ou l’empreinte du programme, le système, le mode utilisé, les étapes, le résultat attendu, le résultat obtenu et les conséquences. Joignez uniquement un exemple fictif reproductible. Retirez des traces les noms, chemins et autres informations confidentielles.

Aucun délai de correction n’est garanti.

## Ce qui a été essayé

- La [recette Windows x64](docs/RECETTE.md) du 30 décembre décrit une conversion JPEG fictive et des essais de déplacement simulés sur la révision `464d0d7`. Le [journal du 31 décembre](CHANGELOG.md) rapporte aussi des déplacements réels entre deux disques NTFS.
- Pour la révision `4babd3dc381430a664df2b820df849efee91995d`, la suite complète lancée le 31 décembre sous Windows 11 a donné **874 réussites, 7 cas ignorés et aucun échec** avec Go 1.27.5 et `go test -count=1 -p 1 -tags "noasm purego" ./...`. Le même jour, `go vet` et `govulncheck` n’ont rien signalé. Les sept cas ignorés ne sont pas validés.
- Les essais couvrent notamment le refus de MCP sans racine (`TestMainMCPRefus`), les recherches de noms provoquées par un lien PDF (`TestBuildSansReseau`) et l’arrêt après un déplacement incertain (`TestResidualStopsRemainingBatch`). Ils ne mesurent pas tout le trafic du poste. Sur le dépôt public, les essais tournent sous Windows et sous Linux à chaque envoi ([procédure](.github/workflows/tests.yml)).

Windows 10 reste à essayer. Aucune validation d’usage professionnel, de la surveillance sur données réelles ou de l’intégration au poste d’une entreprise n’est établie ici. Le [dossier pour le service informatique](docs/SERVICE-INFORMATIQUE.md) détaille les accès et propose une mesure réseau.

## Risques et conduite à tenir

Les lecteurs de formats complexes, dont HEIC, TIFF et PDF, peuvent échouer ou épuiser les ressources. Les limites de mémoire et de durée ne remplacent pas l’isolation par le système. Contrôlez les pages obtenues. La fidélité n’est pas garantie. Les PDF reçus restent sur place par défaut. En commande ponctuelle, `--allow-pdf` autorise leur traitement **sans nettoyage**.

Réservez les dossiers d’essai au compte utilisé. Empêchez les modifications concurrentes. Les traces peuvent contenir des chemins complets. Lors d’un déplacement par copie, le programme peut retirer le fichier de départ après contrôle. Certains attributs et flux annexes peuvent se perdre.

**En cas de déplacement incomplet, le lot s’arrête. Ne relancez rien avant inspection.** Conservez les fichiers signalés, y compris les temporaires, et [contrôlez les deux emplacements](docs/UTILISATION.md). Une interruption brutale, une erreur humaine ou un autre processus peuvent compromettre la conservation des originaux.

## Suivi et conditions avant diffusion

Les versions des composants figurent dans [go.mod](go.mod). [go.sum](go.sum) consigne les empreintes des modules. Sur un poste de maintenance autorisé, relever les versions réellement intégrées avec `go version -m` sur le binaire. Sur les sources correspondantes, lancer `govulncheck -tags "noasm purego" ./...` avec une base à jour. Consulter aussi les avis de Go et de chaque dépendance, en particulier pdfcpu, h265, TIFF et le SDK MCP. Une analyse sans alerte ne garantit pas l’absence de faille.

Avant diffusion, corriger les défauts applicables, publier l’inventaire des composants au format SPDX ou CycloneDX et vérifier les licences, les brevets et les droits sur les fichiers d’essai. Rejouer les essais fictifs et de non-régression sous Windows et Linux, expliquer les cas ignorés et faire relire indépendamment la révision finale. Valider le poste cible, le remplacement et le retour à la version précédente. Signer le programme et sa preuve de provenance, puis publier une version identifiable avec ses empreintes.
