# Data Model: Fiche contact enrichie

Migration **4** (nouvelle entrée de `migrations` dans `store.go`, jamais modifiée une fois
publiée). Les contraintes ci-dessous ont été vérifiées sur SQLite 3.54.1 (`modernc.org/sqlite`
v1.64) : `RENAME COLUMN` conserve les valeurs, `ADD COLUMN … CHECK` peut référencer une autre
colonne, `date('2000-02-30')` ne vaut pas `'2000-02-30'`.

## Entity: Contact (table `contact`)

Champs existants inchangés : `id`, `alias`, `key`, `number`, `note`, `created_at`, `updated_at`.

| Champ | Type SQL | Contrainte en base | Validation et normalisation Go | JSON |
|---|---|---|---|---|
| `display_name` | `TEXT` NULL | (ex-`name`, renommée ; contrainte inchangée) | une ligne, 1–100 caractères ; `""` efface | `display_name` et `name` (même valeur) |
| `first_name` | `TEXT` NULL | `IS NULL OR (length BETWEEN 1 AND 100 AND = trim())` | une ligne, espaces de bord retirés, 100 car. | `first_name` |
| `last_name` | `TEXT` NULL | idem | idem | `last_name` |
| `client_id` | `TEXT` NULL | `IS NULL OR (length BETWEEN 1 AND 64 AND = trim())` ; index unique partiel `contact_client_id … WHERE client_id IS NOT NULL` | une ligne, sans caractère de contrôle, 64 car., espaces de bord retirés, casse conservée ; doublon → erreur nommant l'alias qui le porte | `client_id` |
| `email` | `TEXT` NULL | `IS NULL OR (length BETWEEN 3 AND 254 AND email GLOB '?*@?*.?*' AND email NOT GLOB '*[ ]*' AND instr(substr(email, instr(email,'@')+1), '@') = 0)` | forme `local@domaine.tld`, un seul `@`, sans espace, domaine en minuscules ; pas d'unicité | `email` |
| `organization` | `TEXT` NULL | comme `first_name` | une ligne, 100 car. | `organization` |
| `title` | `TEXT` NULL | comme `first_name` | une ligne, 100 car. | `title` |
| `birthday` | `TEXT` NULL | `IS NULL OR (GLOB 'AAAA-MM-JJ' AND date(birthday) IS birthday) OR (GLOB '--MM-JJ' AND date('2000'‖substr(birthday,2)) IS '2000'‖substr(birthday,2))` | `AAAA-MM-JJ` (date réelle, pas dans le futur) ou `--MM-JJ` ; `JJ/MM/AAAA` refusé avec un exemple | `birthday` |
| `language` | `TEXT` NULL | `IS NULL OR language GLOB '[a-z][a-z]' OR '[a-z][a-z][a-z]' OR '[a-z][a-z]-[A-Z][A-Z]' OR '[a-z][a-z][a-z]-[A-Z][A-Z]' OR '[a-z][a-z]-[0-9][0-9][0-9]'` | normalisée : langue en minuscules, région en majuscules (`FR-nc` → `fr-NC`) | `language` |
| `sms_opt_out` | `INTEGER NOT NULL DEFAULT 0` | `CHECK (sms_opt_out IN (0, 1))` | booléen | `sms_opt_out` (booléen) |
| `sms_opt_out_at` | `TEXT` NULL | `CHECK ((sms_opt_out_at IS NULL) = (sms_opt_out = 0))` | horodatage `tsLayout` (UTC) posé à la première pose du refus, effacé à la levée | `sms_opt_out_at` (RFC 3339 ou `null`) |

Index supplémentaire : `CREATE INDEX contact_opt_out ON contact (number) WHERE sms_opt_out = 1`
(contrôle du refus par numéro à chaque envoi et à chaque réservation).

### Règles dérivées

- **Nom affiché** (`contact.label()`) : `display_name`, sinon `first_name + " " + last_name`
  (un seul des deux s'il manque l'autre, sans espace en trop), sinon `alias`. Jamais stocké ;
  exposé en lecture seule dans le JSON d'un contact sous la clé `label`.
- **Numéro en refus** : un numéro est en refus si **au moins un** contact de ce numéro a
  `sms_opt_out = 1`. Comparaison exacte sur le numéro normalisé.
- **Effacer un champ** : `--champ ""` → `NULL` (comme `--name ""` et `--note ""` aujourd'hui).
- **Migration** : `display_name` reprend les valeurs de `name` à l'identique ; tous les nouveaux
  champs valent `NULL`, `sms_opt_out = 0` ; aucun découpage de nom (FR-008).

### Transitions du refus

```text
sms_opt_out=0, at=NULL ──edit --sms-opt-out──▶ sms_opt_out=1, at=maintenant
sms_opt_out=1, at=T    ──edit --sms-opt-out──▶ inchangé (at=T conservé)
sms_opt_out=1, at=T    ──edit --sms-opt-out=false──▶ sms_opt_out=0, at=NULL
```

## Entity: SMS en file (table `sms`) — ajout

| Champ | Type SQL | Contrainte | Rôle |
|---|---|---|---|
| `ignore_opt_out` | `INTEGER NOT NULL DEFAULT 0` | `CHECK (ignore_opt_out IN (0, 1))` | 1 si l'envoi a été demandé en passant outre le refus (FR-009b) ; jamais recopié par `replay` |

### Transition ajoutée

```text
pending ──(avant réservation : numéro en refus ET ignore_opt_out = 0)──▶ cancelled
          last_error = 'refus des SMS du destinataire', finished_at = maintenant
```

`claimNext` ajoute à sa condition `AND (ignore_opt_out = 1 OR number NOT IN (SELECT number FROM
contact WHERE sms_opt_out = 1))` pour qu'aucun SMS en refus ne soit réservé entre le balayage et
la réservation. JSON de l'SMS : nouveau champ `ignore_opt_out` (booléen).

## Entity: Recipient (en mémoire)

`recipient.Name` = `contact.label()` quand il diffère de l'alias. La résolution d'un groupe
renvoie en plus la liste des membres exclus pour refus (alias et libellé seulement), affichée
dans le récapitulatif et dans la sortie JSON (`excluded`).
