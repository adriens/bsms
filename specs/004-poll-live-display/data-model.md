# Data Model: Affichage animé du traitement de la file

Aucun changement de base. Structures en mémoire uniquement.

## liveStatus (publié par la passe, éphémère)

| Champ | Type | Règle |
|-------|------|-------|
| Phase | enum | `connecting`, `sending`, `waiting`, `retrying`, `stopping` |
| ID | int64 | SMS en cours (`sending`) ; 0 sinon |
| Priority | string | `low`/`high`/`urgent` (`sending`) |
| Done | int | SMS traités dans la passe (envoyés, rejetés, inconnus) |
| Total | int | Done + SMS encore actifs, relu avant chaque envoi |
| Since | time | début de la phase ou de la passe (temps écoulé) |
| RetryAt | time | heure du nouvel essai (`retrying`) |

Interdit : numéro, alias, nom, texte (FR-006).

## liveDisplay

- Dernier `liveStatus`, image du spinner, largeur, horloge injectable, mutex, `done` (arrêt).
- Transitions : `New` (curseur masqué) → `Set`/`Println` répétés → `Stop` (ligne effacée,
  curseur rétabli). `Stop` idempotent.

## sessionSummary (récapitulatif)

| Champ | Source |
|-------|--------|
| Sent, Rejected, Unknown, Expired | `passSummary` (une passe) ou cumul des événements (`--watch`) |
| Pending | `countActive` à la fin |
| Duration | fin − début de la commande |
