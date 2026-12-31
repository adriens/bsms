# Data Model: Console interactive de la file (`bsms tui`)

**Feature**: [spec.md](./spec.md) | **Research**: [research.md](./research.md)

Aucun changement de schéma, aucune migration : la console lit et écrit la table `sms` existante
(états `pending`, `sending`, `sent`, `rejected`, `unknown`, `expired`, `cancelled`) avec les
fonctions existantes du store. Les entités ci-dessous vivent en mémoire, dans la console.

## Lectures ajoutées au store

| Fonction | Rôle | Règle |
|----------|------|-------|
| `queueView(kind, filter, limit) ([]queuedSMS, int, error)` | lignes d'une vue et total | `file` : `pending` + `sending`, ordre d'envoi (comme `listPending`), sans limite ; `history` : états finaux ; `dlq` : `rejected`, `unknown`, `expired` ; ces deux-là triés par fin décroissante, `limit` lignes (R3). `filter` non vide : `LIKE` insensible à la casse sur `number`, `alias`, `group_name`. Total = nombre de lignes correspondantes sans limite |
| `stateCounts() (map[string]int, error)` | compteurs du bandeau | un `GROUP BY state` sur la file `default` |
| `messageIDOf(id) (*string, error)` | message API d'origine (détail) | `sms.message_id`, nul pour un SMS de la CLI |
| `dataVersion(conn) (int64, error)` | détection des changements | `PRAGMA data_version` sur la connexion dédiée de la console (R2) |

Le nom du contact affiché (détail, confirmation) vient de `getContact(alias)` quand l'alias
figé existe encore ; un contact supprimé ou renommé n'empêche rien, seul le nom manque.

## Entités de la console (en mémoire)

### Vue (`tuiView`)

| Champ | Type | Règle |
|-------|------|-------|
| `kind` | `file` \| `history` \| `dlq` | vue `file` à l'ouverture |
| `rows` | `[]queuedSMS` | relues selon R2 |
| `total` | int | « n sur N » quand `len(rows) < total` |
| `filter` | texte | vide par défaut ; Échap l'efface ; conservé par vue |
| `cursor` | int | index de la sélection, borné à `[0, len(rows)-1]` ; à la relecture, la sélection suit l'`id` du SMS s'il est encore présent, sinon reste à la même position bornée |
| `offset` | int | première ligne affichée ; garde la sélection visible (US2-4) |

### Bandeau (`tuiHeader`)

| Champ | Règle |
|-------|-------|
| base | chemin de la base (`st.path`) |
| file | `default` |
| traitement | `serve` avec envoi (`Poll=true`) / `serve` sans envoi / aucun / passe de la console en cours (avec progression `liveStatus`) |
| compteurs | en attente, en cours, envoyés, DLQ (rejetés + inconnus + expirés) |
| filtre | filtre actif de la vue courante |

### Action (`tuiAction`)

| Champ | Règle |
|-------|-------|
| `kind` | `cancel` (vue file), `priority` (vue file), `replay` (vue DLQ), `delete` (vues historique et DLQ) |
| `sms` | copie du SMS sélectionné au moment de la demande (affichage seulement) |
| `priority` | pour `priority` : `low`, `high` ou `urgent` |
| `reinforced` | vrai pour le rejeu d'un SMS `unknown` (R5) |
| `input` | saisie de la confirmation renforcée |

Transitions : `demandée → confirmée → exécutée (succès | refus avec raison)` ou
`demandée → abandonnée`. L'exécution appelle le store, qui décide sur l'état réel (FR-010) ;
l'affichage n'est jamais pris pour vrai.

### Passe de la console (`tuiPass`)

| Champ | Règle |
|-------|-------|
| `running` | une seule à la fois |
| `cancel` | annule son contexte (quitter, Ctrl-C) |
| `status` | dernier `liveStatus` publié |
| `summary` | `passSummary` final, affiché dans la ligne d'état |

Lancement : après un rejeu, ou par la touche `p`, seulement si aucun `serve` avec envoi n'est
détecté (R6).

### Mode d'écran

`liste` (vue courante) → `détail` (Entrée) → retour (Échap) ; superpositions : `filtre` (`/`),
`commande` (`:`), `aide` (`?`), `confirmation`, `choix de priorité`, `quitter pendant une passe`.
