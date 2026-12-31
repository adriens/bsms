# Data Model: Vider la file et effacer un SMS

Aucun changement de schéma. Entités existantes concernées :

## SMS (`sms`)

| Champ | Rôle ici |
|-------|----------|
| `id` | numéro `#n` ; croissant : sert de borne d'instantané au vidage (R3) |
| `queue` | toujours `default` ; les autres files ne sont jamais touchées (FR-009) |
| `state` | `pending` : retiré par `purge` et `delete` (avec confirmation) ; `sent`, `rejected`, `unknown`, `expired`, `cancelled` : effacés par `purge --all` et `delete` ; `sending` : jamais touché |
| `priority` | compté par priorité dans la confirmation du vidage |
| `replay_of`, `replayed_as` | mis à `NULL` chez l'autre SMS quand l'un est effacé (R7) |

Transition ajoutée : `pending | état final` → *supprimé* (la ligne disparaît). Aucun SMS
supprimé n'apparaît dans `queue list`, `history`, `dlq` (SC-003).

## Cible du vidage (en mémoire)

| Champ | Description |
|-------|-------------|
| `MaxID` | numéro le plus élevé de la file au moment de l'annonce |
| `Pending` | nombre de SMS en attente par priorité (`urgent`, `high`, `low`) |
| `Finished` | avec `--all` : nombre par état final |
| `Sending` | `#n` en cours d'envoi, laissés en place |

## Bilan de vidage (sortie)

| Champ | Description |
|-------|-------------|
| `removed` | nombre de SMS supprimés par état |
| `ids` | `#n` supprimés, croissants |
| `sending` | `#n` en cours d'envoi laissés en place |
| `remaining` | SMS encore en attente après le vidage (ajoutés pendant la confirmation) |

## Rapport d'effacement (sortie)

| Champ | Description |
|-------|-------------|
| `deleted` | `#n` effacés avec leur état au moment de l'effacement |
| `failed` | `#n` et cause (introuvable, en cours d'envoi) |
