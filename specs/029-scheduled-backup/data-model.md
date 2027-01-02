# Data Model: Sauvegardes programmées et copie à chaque nouvelle version

Aucune migration de schéma : tout tient dans la table `setting` existante et dans le dossier des
sauvegardes.

## Setting `backup.schedule` (réglage utilisateur)

| Champ | Valeur |
|---|---|
| Nom | `backup.schedule` (dans `knownSettings`) |
| Valeurs | expression cron à 5 champs, `@hourly`, `@daily`, `@weekly`, ou `off` |
| Défaut | `0 */3 * * *` (valeur vide = défaut) |
| Validation | refus à `config set` avec message et exemples (FR-010) ; champ hors bornes, pas nul, plage inversée, nombre de champs ≠ 5 : refusés |
| Lecture | par `serve` à chaque vérification (FR-012) |

## Setting `backup.keep` (existant)

| Champ | Valeur |
|---|---|
| Défaut | **56** (au lieu de 10) |
| Bornes | 0 (toutes) ou 1 à 1000, inchangées |
| Portée | copies sans tag, `auto` et `avant-restauration` |

## Setting interne `bsms.version`

| Champ | Valeur |
|---|---|
| Nom | `bsms.version`, hors de `knownSettings` (invisible pour `bsms config`) |
| Valeur | version de bsms qui a ouvert la base en dernier (`0.43.0`) |
| Écrite | après la copie de version et la migration, sous le verrou `bsms.db-version.lock` (à côté de la base) |
| Absente | base neuve (aucune copie) ou base d'une version antérieure à la 029 (copie « inconnue ») |
| Jamais écrite | version `dev`, base de démo |

## Copie de sauvegarde (fichier)

`<stem>-AAAAMMJJ-HHMMSS[-<tag>][-N].db` dans le dossier des sauvegardes, mode `0600`, dossier
`0700` (inchangé). Tags et rotation : voir [research.md R7](research.md#r7-noms-des-copies-et-rotation).

| Nature | Exemple |
|---|---|
| manuelle | `bsms-20270102-200000.db` |
| programmée | `bsms-20270102-210000-auto.db` |
| de version | `bsms-20270103-081512-version-0-42-0-vers-0-43-0.db` |
| de version, ancienne inconnue | `bsms-20270103-081512-version-inconnue-vers-0-43-0.db` |
| avant migration | `bsms-20270103-081512-avant-migration.db` |

## Événements

| Événement | Niveau | Champs | Quand |
|---|---|---|---|
| `backup_done` (existant) | info | cause = nom du fichier, count = taille | copie manuelle, programmée ou de version |
| `backup_failed` (nouveau) | erreur | cause = erreur, sans chemin du dossier personnel | copie programmée en échec |
