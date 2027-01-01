# Data Model: Setup guidé jusqu'au bout

Aucune table ni migration. Seules des données existantes ou en mémoire.

## Réglage `phone.number` (existant)

- **Valeur**: numéro international normalisé (`normalizeContactNumber`, indicatif `country` pour
  un numéro local).
- **Écrit par setup**: seulement en terminal, hors `--json`, quand il est vide, après « o »/Entrée
  à la proposition ou une saisie valide.
- **Lu par**: rapport de setup (exemple final), SMS de test, `bsms about`.

## Proposition de numéro (en mémoire, `setupRun`)

| Champ | Type | Règle |
|---|---|---|
| `id.number` | string | numéro donné par le téléphone (lecture du réseau) ; ignoré s'il est invalide |
| `numberAsked` | bool | la question n'est posée qu'une fois par setup |
| `numberSkipped` | bool | Entrée vide : avertissement dans le rapport (terminal seulement) |

## SMS de test (en mémoire)

| Champ | Type | Règle |
|---|---|---|
| `Text` | string | constante « Test appairage bsms » |
| `To` | string | `phone.number` |
| `SentAt` | time | heure de l'acceptation par le téléphone |
| `Result` | enum | `accepted`, `refused`, `unknown`, `failed` (cause) |
| `Received` | enum | `found` (délai), `missing` (60 s écoulées), `skipped` (pas d'envoi accepté) |

Reconnaissance : entrée SMS de la boîte de réception, émetteur normalisé = `To`, reçue après
`SentAt − 2 min`, texte = `Text` (R3).

## Étape animée (en mémoire, `liveStatus`)

| Champ | Type | Règle |
|---|---|---|
| `Phase` | `phaseStep` | nouvelle phase générique |
| `Label` | string | libellé fixe de l'étape, jamais une donnée personnelle |
| `Since` | time | début de l'étape (durée affichée) |
