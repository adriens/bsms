# Contrat CLI : `bsms inbox` (013)

Exemples fictifs. Codes de sortie : 0 succès, 1 échec, 2 usage. `--json` partout (stable).
En mode masqué (014), les sorties humaines masquent expéditeur et texte comme pour la file.

## Réglages

```console
$ bsms config set inbox.enabled true      # active ; point de départ = maintenant (FR-015/016)
$ bsms config set inbox.interval 2m       # 10s à 1h, défaut 60s
$ bsms config set inbox.retention 7d      # défaut 30d, 0 = illimité
```

## `bsms inbox fetch [--since <durée>]`

Relève ponctuelle (FR-008), même verrou que l'envoi (attente bornée par `--timeout`).

```console
$ bsms inbox fetch
2 nouveaux SMS (14 vus sur le téléphone)
$ bsms inbox fetch
aucun nouveau SMS
$ bsms inbox fetch --since 7d             # importe aussi les 7 derniers jours (une seule fois)
```

- Réception désactivée → stderr « réception désactivée : bsms config set inbox.enabled true »,
  code 1.
- Téléphone injoignable → message habituel de connexion, code 1 ; accès refusé → R12, code 1.
- `--since` > `inbox.retention` (non nul) → code 2.
- Téléphone occupé au-delà du délai → « téléphone occupé (envoi ou relève en cours) », code 1.
- JSON : `{"new":2,"seen":14,"stopped_early":false}`.

### `bsms inbox fetch --watch [--interval <durée>]` (FR-008a)

Relève en continu au premier plan, jusqu'à Ctrl-C (code 0). Intervalle : `inbox.interval` par
défaut, `--interval` de 10s à 1h sinon (hors bornes → code 2).

```console
$ bsms inbox fetch --watch
relève toutes les 1m0s (Ctrl-C pour arrêter)
10:42  marie — Marie Exemple (+687000012)  Oui, à demain !
10:57  +687000044  STOP  ⚑ désinscription
```

- Une ligne par nouveau SMS (heure de réception, expéditeur, texte sur une ligne, masqué avec
  `--mask`) ; rien quand aucun nouveau SMS.
- `--json` : une ligne JSON par SMS, même objet que `inbox show --json` ; aucune ligne d'en-tête.
- Relève en échec (téléphone injoignable, occupé) → message sur stderr, la boucle continue.
- Un `serve` relève déjà la base (réception activée) → « bsms serve relève déjà ces SMS :
  bsms inbox list pour les lire », code 1.
- `--since` reste valable : appliqué à la première relève seulement.

## `bsms inbox list [filtres]`

```console
$ bsms inbox list
ID  REÇU            DE                       TEXTE
 7  01/01 09:12  ●  marie — Marie Exemple    Oui, à demain !
 6  01/01 08:40     +687000044               STOP                 ⚑ désinscription
 5  31/12 18:02     INFO                     Votre forfait…
2 non lus
```

- Ordre : plus récent en haut ; `●` = non lu ; `⚑` = demande de désinscription (FR-014a).
- Filtres : `--from <alias|groupe|numéro>` (répétable), `--since <durée|date>`,
  `--until <date>`, `--unread`, `--stop`, `--limit N` (défaut 20).
- Ne marque rien comme lu. Expéditeur ambigu : `marie|marion (ambigu)`.
- JSON : `{"sms":[{…}],"total":N,"unread":N}` (objet SMS : voir [api.md](./api.md)).

## `bsms inbox show <id> [--keep-unread]`

```console
$ bsms inbox show 7
id                  7
reçu le             2027-01-01 09:12
de                  marie — Marie Exemple (+687000012)
identifiant client  CRM-0001
texte               Oui, à demain !
```

- Marque lu (sauf `--keep-unread`), y compris en JSON. Inconnu → « SMS reçu #99 introuvable »,
  code 1.
- Demande de désinscription : ligne « désinscription : demandée — bsms inbox stop 6 pour
  l'appliquer » (ou « appliquée le … »).

## `bsms inbox stop <id>`

Applique une demande de désinscription (FR-014b).

```console
$ bsms inbox stop 6
paul refuse désormais les SMS (depuis le 01/01, date du SMS reçu)
```

- SMS sans mot-clé → code 1 « le SMS #6 n'est pas une demande de désinscription ».
- Expéditeur inconnu ou ambigu → code 1, en le disant (alias listés si ambigu).
- Contact qui refuse déjà → code 0, « paul refusait déjà les SMS depuis le … : rien de changé ».

## `bsms inbox purge [--older-than <durée>|--before <date>] [--force]`

Efface de la base locale seulement (FR-014). Confirmation « Effacer 12 SMS reçus ? [o/N] » ;
`--force` obligatoire hors terminal et avec `--json` (même règle que `queue purge`).
JSON : `{"removed":12}`.

## `bsms serve` / `bsms queue poll --watch`

- Relève automatique dans la boucle `serve` (R6) ; `queue poll --watch` ne relève pas (`inbox fetch --watch` pour cela). Événements journal : `inbox_fetched`
  (`count`), `sms_received` (`id`), `inbox_failed` (`cause` sans contenu),
  `inbox_unread_restored` (`count`), `inbox_pruned` (`count`, effacement automatique selon
  `inbox.retention`, seulement si au moins un SMS effacé). Jamais de numéro ni de texte (FR-017).
