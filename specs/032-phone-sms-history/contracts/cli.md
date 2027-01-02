# Contrat CLI : historique SMS du téléphone

## `bsms import phone`

```text
bsms import phone [--since all|<durée>] [--device <adresse>] [--json]
```

- `--since` vaut `all` par défaut, ou une durée au format de `inbox fetch --since` (`72h`, `100d`).
  Une valeur invalide donne le code 2.
- Codes de sortie :
  - 0 : terminé ;
  - 1 : `serve` tourne, base de démo, téléphone injoignable ou arrêt en cours (les lots faits sont gardés,
    « relancez pour reprendre ») ;
  - 2 : erreur d'usage.
- Progression (sortie d'erreur, mode humain seulement) :
  `reçus : lot 3, 300 lus (12 nouveaux)` puis `envoyés : lot 1, …`.
- Résumé humain (sortie standard) :

```text
import terminé : 2 431 reçus, 1 207 envoyés depuis le téléphone, 20 envoyés par bsms reconnus, 3 ignorés (MMS ou vides)
demandes STOP trouvées, non appliquées (à décider : bsms contacts optout) :
  +33600000001  2024-05-12 10:04
```

- JSON :

```json
{"device":"00:11:22:33:44:55","since":"all","received":2431,"sent":1207,"matched":20,"skipped":3,
 "stops":[{"number":"+33600000001","received_at":"2024-05-12T08:04:00Z"}]}
```

## `bsms queue history --origin`

- `--origin` accepte `bsms` (défaut, sortie inchangée), `phone` ou `all`. Toute autre valeur donne le code 2.
- Humain : avec `phone` ou `all`, une colonne `origine` s'ajoute. La file des SMS du téléphone vaut `—`.
- JSON : chaque entrée a `origin` (`bsms` | `phone`) et `taken_at`. `finished_at` est la date réelle.
  Les entrées téléphone ont `state: "sent"` et aucun champ de file ni d'essais.

## Événements (journal, SSE, `bsms events`)

| Nom | Niveau | Quand | Champs |
|---|---|---|---|
| `history_imported` | info | fin de `import phone` (même partiel) | `count` = reçus + envoyés rangés ; `cause` = compteurs en clair |
| `phone_sent` | info | envoyé du téléphone relevé dans `inbox.live_window` | aucun numéro ni texte |
| `phone_sent_late` | info | fin de relève, au moins un envoyé ancien | `count`, `cause` (âge du plus ancien) |

## Mesures

`bsms_phone_sent_total` (counter) : envoyés du téléphone relevés par `serve` (imports exclus).
`bsms_inbox_received_total` exclut désormais les reçus importés.

## Réglages

Aucun nouveau. La synchro des envoyés suit `inbox.enabled`, `inbox.since`, `inbox.interval` et
`inbox.live_window`.
