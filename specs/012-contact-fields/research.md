# Research: Fiche contact enrichie

Aucune inconnue technique bloquante : les décisions ci-dessous précisent le « comment » à partir
du code existant (`store.go`, `contacts.go`, `contacts_cli.go`, `vcard.go`, `cli.go`, `api.go`,
`queue.go`) et de SQLite (`modernc.org/sqlite` v1.64, SQLite ≥ 3.45).

## R1 — Migration 4 : renommer, ajouter, contraindre

- **Decision** : une seule migration versionnée (4ᵉ entrée de `migrations`) :
  `ALTER TABLE contact RENAME COLUMN name TO display_name`, puis un `ALTER TABLE contact ADD COLUMN`
  par champ, chacun avec sa contrainte `CHECK` ; index unique partiel sur `client_id` ; index
  partiel des numéros en refus ; colonne `sms.ignore_opt_out`.
- **Rationale** : `RENAME COLUMN` (SQLite ≥ 3.25) conserve les valeurs sans copier la table
  (FR-008) ; `ADD COLUMN` accepte `CHECK` et `NOT NULL DEFAULT`, et SQLite ≥ 3.37 vérifie ces
  contraintes sur les lignes existantes (toutes à `NULL` ou à la valeur par défaut, donc valides).
  `UNIQUE` n'est pas permis dans `ADD COLUMN` : l'index unique partiel
  `WHERE client_id IS NOT NULL` le remplace et autorise plusieurs contacts sans identifiant (FR-002).
- **Alternatives** : recréer la table `contact` (copie + renommage) : plus risqué pour les
  déclencheurs `contact_key_free*` et les clés étrangères de `group_member`, sans gain ; garder
  `name` et ajouter `display_name` (option C) : écartée en clarification.

## R2 — Validation à deux niveaux

- **Decision** : chaque champ est validé en Go (message en français, exemple de format valide,
  normalisation) **et** par une contrainte `CHECK` équivalente ou plus large en base (FR-004,
  FR-005). La contrainte n'est qu'un filet : une violation remonte comme erreur interne, la
  validation Go passe toujours avant.
- **Rationale** : la base garantit l'intégrité même en cas d'écriture directe (SC-004) ; Go
  garde des messages clairs (principe V).
- **Règles retenues** : voir [data-model.md](./data-model.md). E-mail : forme `local@domaine.tld`,
  sans espace, un seul `@`, domaine mis en minuscules, 254 caractères au plus ; pas de vérification
  DNS (hors ligne, principe I). Langue : sous-ensemble BCP 47 courant (`fr`, `fra`, `fr-NC`,
  `es-419`), normalisé (langue en minuscules, région en majuscules). Anniversaire : `AAAA-MM-JJ`
  (date réelle, pas dans le futur) ou `--MM-JJ` (jour valide pour une année bissextile, donc
  `--02-29` accepté) ; la base vérifie avec `date()` qui normalise `02-30` en `03-01`, donc rejette.
- **Alternatives** : validation Go seule (pas de garantie en écriture directe) ; `net/mail`
  seul pour l'e-mail (accepte `Nom <a@b>` et les adresses sans point de domaine, trop permissif
  pour un champ de carnet).

## R3 — Nom affiché calculé

- **Decision** : `contact.label()` renvoie `display_name`, sinon `prénom + " " + nom` (sans espace
  en trop si l'un manque), sinon l'alias. `recipient.Name` reçoit ce libellé sauf s'il se réduit à
  l'alias (comportement actuel conservé : « alias (+numéro) »). Aucune valeur dérivée n'est stockée.
- **Rationale** : une seule source par information (clarification A) ; les récapitulatifs, la
  file (`alias` figé à la mise en file) et la TUI passent tous par `recipient`/`label()`.

## R4 — Compatibilité CLI et JSON

- **Decision** : `--display-name` devient l'option documentée ; `--name` reste accepté comme
  synonyme (masqué de l'aide, même cible ; les deux ensemble → erreur d'usage). Le JSON d'un contact
  expose `display_name` **et** `name` (même valeur, `null` si vide) pour les scripts existants
  (FR-007, SC-005).
- **Rationale** : pas de rupture, donc version MINOR ; `name` pourra être retiré lors d'une
  version majeure.
- **Alternatives** : renommer sans compatibilité (option C de la clarification, rejetée).

## R5 — Où appliquer le refus des SMS

- **Decision** : trois points de contrôle, tous dans le code partagé :
  1. **Résolution des destinataires** (`prepareRecipients`, utilisé par `send` et l'API) : un
     alias ou un numéro en refus → erreur `optOutError` (code 1 en CLI, 400 avec `phoneNumber` en
     API) ; un groupe → membres en refus retirés et renvoyés à part pour le récapitulatif ; groupe
     entièrement exclu → erreur (FR-009, FR-009a, FR-010).
  2. **Mise en file** : la colonne `sms.ignore_opt_out` enregistre la dérogation (FR-009b).
  3. **Juste avant l'envoi** : la boucle de la file annule (état `cancelled`, `last_error` fixe
     « refus des SMS du destinataire ») les SMS en attente dont le numéro est en refus et sans
     dérogation, puis `claimNext` exclut ces SMS dans la même requête que la réservation, pour
     qu'aucun ne parte entre les deux (FR-009c).
- **Rationale** : le contrôle avant envoi couvre aussi `replay`, les SMS déjà en file et toute
  future voie d'entrée ; l'annulation réutilise l'état `cancelled` existant, déjà géré par la file,
  l'API (`Cancelled`) et le tableau de bord, sans migration de l'énumération d'états.
- **Numéros** : la comparaison se fait sur le numéro normalisé (E.164) ; un numéro local gardé
  tel quel n'est reconnu que s'il est écrit à l'identique. Plusieurs contacts peuvent partager un
  numéro : il suffit que l'un d'eux refuse pour bloquer le numéro.
- **Envoi direct par numéro sans file** : `send +687…` ouvre aujourd'hui le CLI sans la base. Il
  consultera la base **si elle existe déjà** (lecture seule du refus), sans la créer : pas de base,
  pas de contact, donc pas de refus.
- **Alternatives** : contrôle à la mise en file seulement (laisse partir les SMS déjà en file,
  rejeté en clarification) ; nouvel état `opted_out` (migration de la contrainte `state IN (…)`,
  impact sur API, tableau de bord, DLQ : disproportionné).

## R6 — Dérogation explicite

- **Decision** : `bsms send --ignore-opt-out` ; champ JSON facultatif `ignoreOptOut` (booléen,
  défaut `false`) dans `POST /messages`, extension propre à bsms documentée dans `openapi.json`.
  La dérogation s'applique à tous les destinataires de l'envoi, est conservée avec chaque SMS
  (`ignore_opt_out = 1`) et signalée dans le récapitulatif. `queue replay` ne la recopie pas :
  un rejeu est un nouvel envoi soumis aux règles du moment.
- **Rationale** : principe III : le refus prime sauf décision explicite et tracée.

## R7 — Retrouver un contact par identifiant client

- **Decision** : `bsms contact show --client-id <id>` (sans alias ; alias et `--client-id`
  ensemble → erreur d'usage) ; `contact list <fragment>` cherche aussi dans le prénom, le nom de
  famille, l'organisation et l'identifiant client (FR-003, FR-015).
- **Rationale** : `show` renvoie exactement un contact (correspondance exacte, sensible à la
  casse) ; `list` reste la recherche approximative.

## R8 — Pose et levée du refus

- **Decision** : `bsms contact edit <alias> --sms-opt-out` pose le refus (date = maintenant),
  `--sms-opt-out=false` le lève (date effacée) ; `contact add --sms-opt-out` est permis. Poser un
  refus déjà posé ne change pas sa date.
- **Rationale** : une seule option booléenne, cohérente avec cobra ; la date reste la preuve du
  premier refus (FR-011).

## R9 — Import vCard

- **Decision** : le parseur lit en plus `N` (nom;prénom séparés), `EMAIL` (préféré : `PREF=1`,
  `TYPE=pref` ou `PREF` nu, sinon le premier), `ORG` (premier composant), `TITLE`, `BDAY`
  (`AAAA-MM-JJ`, `AAAAMMJJ`, `--MMJJ`, `--MM-JJ`, partie heure ignorée). `display_name` reçoit `FN`
  seulement s'il diffère du nom calculé « Prénom Nom » (pas de doublon, R3). Un champ invalide est
  ignoré avec une note dans le rapport d'import, sans bloquer la fiche (FR-014). `--replace` ne
  met à jour que les champs issus du vCard et conserve identifiant client, langue, refus des SMS,
  note et groupes.
- **Rationale** : le refus des SMS et le lien CRM ne viennent jamais du téléphone ; un import ne
  doit pas les effacer.

## R10 — Journaux et sorties

- **Decision** : aucun nouveau champ dans les journaux (`serve`, `--verbose`, `queue poll`) ;
  l'annulation pour refus est journalisée comme les autres changements d'état (identifiant du SMS
  et cause fixe, sans numéro ni alias). Les fiches (`contact show`, `list --json`) affichent les
  champs demandés par l'utilisateur (permis par le principe II).

## R11 — Assistant interactif

- **Decision** : après le numéro, l'assistant demande prénom, nom de famille, nom affiché (avec le
  nom calculé proposé entre crochets), e-mail, identifiant client ; puis « Autres champs
  (organisation, fonction, anniversaire, langue) ? [o/N] ». Chaque question accepte Entrée pour
  passer (FR-013).
- **Rationale** : garder l'assistant court pour l'usage courant.
