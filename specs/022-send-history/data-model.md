# Data Model: Tout envoi passe par la file

Aucune table ni colonne nouvelle, aucune migration.

## SMS de la file (table `sms`, existante)

- Désormais créé par tout `bsms send` réel (hors `--dry-run`), un par destinataire
  (`enqueueAll`), avec `group_name` pour un groupe.
- `priority` : `--priority`, défaut `low` (FR-012).
- `deadline` : `--ttl`, défaut 24 h.
- États : `pending` → `sending` → `sent` | `rejected` | `unknown` | `expired` (inchangé) ;
  `pending` reste tant que la passe ne l'a pas envoyé (téléphone injoignable, `--no-poll`).

## Événement (table `event`, existante)

- `source = cli` pour la mise en file et la passe lancées par `send` ; `serve` pour un SMS
  envoyé par `serve`. Sans numéro, nom, alias ni texte (inchangé).

## Arguments de send

| Appel | Destinataire | Texte |
|---|---|---|
| `send <dest> "texte"` | `<dest>` | argument |
| `send <dest>` + pipe | `<dest>` | entrée standard |
| `send "texte"` (terminal, 021) | `phone.number` | argument |
| `send` + pipe (nouveau) | `phone.number` | entrée standard |
| `send` au terminal (nouveau) | — | erreur d'usage, code 2 |
