# Contribuer à Alchidocs

Proposer de petites modifications accompagnées de tests reproductibles uniquement sur fixtures fictives. Ne joindre aucun fichier client, photo privée, secret, configuration locale ou journal interne. Indiquer clairement les droits de redistribution sur toute portion réutilisée et conserver ses avis. Aucune contribution nécessitant un moteur non fourni ne doit rendre le flux normal exécutable sans qualification. Pour un défaut de sécurité, suivre [la politique de signalement privé](SECURITY.md). Pour une modification de code, documenter son incidence utilisateur, exécuter les tests ciblés puis les tests Go de non-régression, `go vet` et `go mod verify` dans une copie de recette indépendante. Consulter [la recette](docs/RECETTE.md), ne pas distribuer d'exécutable ni d'image Docker, et préciser les plateformes réellement testées.

## Du clone à la demande de fusion

1. Créer un fork si vous n'avez pas les droits de modification du dépôt. Cloner le fork et créer une branche dédiée, par exemple `git switch -c docs/guide`. Ne pas modifier directement la branche principale.
2. Lire la [carte développeur](docs/ARCHITECTURE.md) et la [recette](docs/RECETTE.md). Reproduire sur des fixtures fictives ; décrire le mode et les effets sur les originaux.
3. Vérifier les changements, leurs limites, les droits et notices. Pour une modification documentaire, contrôler les liens, commandes et références de versions ; ne pas annoncer un test non exécuté.
4. Committer une modification bornée et ouvrir une demande de fusion depuis votre branche. Attendre la relecture du mainteneur ; une proposition n'autorise pas une publication de binaire ou un déploiement.
5. Pour les problèmes ordinaires utiliser le [modèle de bug](.github/ISSUE_TEMPLATE/bug.md), pour une amélioration [le modèle dédié](.github/ISSUE_TEMPLATE/feature.md). La [demande de fusion](.github/pull_request_template.md) rassemble preuves et limites. Pour les vulnérabilités, écrire uniquement via le [signalement privé](SECURITY.md).

Les modèles sont des fichiers de documentation GitHub, non des contrôles automatiques. Leur activation et les règles de fusion dépendent de la configuration réelle du dépôt.
