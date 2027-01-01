# Data Model: Un numéro, un seul contact (026)

## Migration 8

```sql
DROP INDEX contact_number;
CREATE UNIQUE INDEX contact_number ON contact (number);
CREATE UNIQUE INDEX contact_email ON contact (lower(email)) WHERE email IS NOT NULL;
```

Précédée, dans la même transaction, de l'étape Go `mergeDuplicates` (research.md R2, R3).

## Contact (modifié)

| Champ | Contrainte ajoutée |
|---|---|
| `Contact.key` | inchangé : unique (alias, insensible à la casse) |
| `Contact.number` | **unique** (valeur normalisée enregistrée) |
| `Contact.email` | **unique si renseigné**, comparé par `lower(email)` |

Aucun autre champ ne change.

## Fusion (transition, une seule fois)

Pour un numéro porté par les contacts C1…Cn triés par `(created_at, id)` :

| Élément | Résultat sur C1 (gardé) |
|---|---|
| alias, clé, numéro, `created_at` | ceux de C1 |
| champs texte facultatifs | C1 s'il est rempli, sinon le premier Ci rempli ; les autres valeurs différentes sont abandonnées |
| `client_id` | même règle que les champs texte |
| groupes | union des groupes de C1…Cn |
| `sms_opt_out` / `sms_opt_out_at` | refus si l'un refuse ; date = minimum des dates de refus |
| `updated_at` | instant de la migration si C1 a changé |
| C2…Cn | supprimés |

Puis, pour un `lower(email)` porté par plusieurs contacts restants : le plus ancien le garde, les autres passent à `NULL`.

Non touchés : `sms` (alias copié en texte), `inbox`, `event`, `contact_group`.

## UpgradeReport (en mémoire, puis fichier)

| Champ | Contenu |
|---|---|
| `Backup` | chemin de la copie `<db>.avant-fusion-<horodatage>` |
| `File` | chemin du compte rendu `<Backup>.txt` |
| `Merges[]` | numéro, alias gardé, alias supprimés, valeurs abandonnées (champ, valeur, alias d'origine) |
| `Emails[]` | adresse, alias qui la garde, alias à qui elle est retirée |

Vide quand il n'y avait aucun doublon : pas de copie, pas de fichier, pas de message.

## Événement `contacts_merged`

| Colonne | Valeur |
|---|---|
| `name` | `contacts_merged` |
| `level` | `warn` |
| `queue` | file courante |
| `count` | nombre de contacts supprimés |
| `events` | nombre d'e-mails retirés |

Libellé « contacts fusionnés », symbole ⇉. Aucun nom, numéro ni e-mail.
