# Research: Carnet d'adresses, groupes et envoi par alias

Toutes les décisions réutilisent la base SQLite de la 002 (`bsms.db`, `modernc.org/sqlite`) et
le package `main` plat. **Aucune nouvelle dépendance.**

## R1 — Identité et unicité des contacts et groupes

- **Decision** : `id INTEGER PRIMARY KEY` pour `contact` et `contact_group` ; l'alias saisi est
  gardé tel quel (`alias`, `name`) et sa forme de comparaison dans une colonne
  `key TEXT NOT NULL UNIQUE` (minuscules Unicode, `strings.ToLower`). Un même nom ne peut pas
  être à la fois contact et groupe (FR-014) : deux paires de triggers `BEFORE INSERT` /
  `BEFORE UPDATE OF key` lèvent `RAISE(ABORT, 'alias déjà utilisé')` si la clé existe dans
  l'autre table. Les appartenances (`group_member`) référencent les `id`.
- **Rationale** : l'unicité est garantie par la base, même en cas d'accès direct ; renommer ne
  touche qu'une ligne ; `COLLATE NOCASE` de SQLite ne replie que l'ASCII (`Élodie`/`élodie`
  seraient distincts). Validé avec le mainteneur (identifiant + `key UNIQUE`).
- **Alternatives** : alias en clé primaire (renommage en cascade, casse ASCII seulement) ;
  table unique contacts + groupes (colonnes inutiles selon le type) ; unicité vérifiée en Go
  seulement (contournable).

## R2 — Distinguer un numéro d'un alias

- **Decision** : un destinataire dont le premier caractère est `+`, un chiffre ou `(` est un
  numéro (règles de `normalizeNumber`, inchangées) ; sinon c'est un nom (alias ou groupe). Un
  alias suit `^\p{L}[\p{L}\p{N}._-]{0,31}$` (FR-003) ; il ne peut donc jamais ressembler à un
  numéro ni à une option.
- **Rationale** : décision locale, sans base, donc `send <numéro>` n'ouvre toujours pas la base
  (comportement 001 inchangé, et possible même si la base est illisible).
- **Alternatives** : chercher d'abord dans le carnet puis tenter un numéro (ambigu, ouvre la base
  à chaque envoi) ; préfixe obligatoire `@michele` (lourd à taper).

## R3 — Indicatif par défaut et normalisation du numéro d'un contact

- **Decision** : réglage `country` dans une table `setting(name PRIMARY KEY, value)`, géré par
  `bsms config get|set|unset`. Valeur valide : `^\+[1-9][0-9]{0,2}$`. Normalisation d'un numéro
  de contact (ajout, modification, import), après `normalizeNumber` :
  1. commence par `+` → inchangé ;
  2. commence par `00` → `+` + reste (préfixe international ; `00` suivi de `0` → numéro invalide) ;
  3. sinon, si `country` est défini → `country` + numéro privé d'**un** `0` initial ;
  4. sinon → inchangé, avec avertissement « numéro local : configure l'indicatif avec
     `bsms config set country +687` ».
  Le numéro littéral passé à `send` n'est **pas** converti (FR-021).
- **Rationale** : un réglage en base est identique en shell, cron et service (même leçon que le
  verrou de la 002) ; le retrait d'un seul `0` couvre les préfixes nationaux (France, Belgique…)
  et ne change rien là où il n'y en a pas (Nouvelle-Calédonie : 6 chiffres sans `0`). Exemples locaux fictifs : plage ARCEP réservée
  à la fiction `06 39 98 xx xx` (la forme locale de `+687000xxx` commencerait par `00`).
- **Alternatives** : variable `BSMS_COUNTRY` (absente sous cron) ; fichier YAML (fichier et
  format de plus) ; `libphonenumber` (dépendance lourde, inutile pour ce besoin).

## R4 — Import vCard

- **Decision** : parseur maison (~150 lignes) couvrant les exports réels : vCard 2.1 (Android :
  `ENCODING=QUOTED-PRINTABLE`, `CHARSET=UTF-8`, lignes douces `=` en fin de ligne, paramètres nus
  `TEL;CELL:`), 3.0 (repli des lignes commençant par espace/tabulation, `TYPE=cell`) et 4.0
  (`TYPE="cell,voice"`, valeur `tel:+33…`). Décodage QP par `mime/quotedprintable` (stdlib).
  Échappements `\,` `\;` `\n` `\\`. Propriétés lues : `NICKNAME`, `FN`, `N`, `TEL` ; le reste
  est ignoré. Alias : `NICKNAME` s'il est valide, sinon dérivé de `FN` (à défaut `N`) :
  minuscules, espaces → `-`, caractères hors FR-003 retirés, 32 caractères max, doit commencer
  par une lettre. Numéro : premier `TEL` de type `cell`, sinon le premier `TEL` ; plusieurs
  numéros → mention dans le résumé. Source `-` = entrée standard.
- **Rationale** : les bibliothèques Go connues (`emersion/go-vcard`) ne décodent pas le
  quoted-printable 2.1 d'Android ; le sous-ensemble utile est petit et testable sur des fichiers
  fictifs.
- **Alternatives** : `emersion/go-vcard` + pré-traitement QP (dépendance pour peu) ; CSV (pas le
  format d'export du téléphone).

## R5 — Import : conflits, transaction, essai à blanc

- **Decision** : l'import est calculé d'abord (plan : ajouter / remplacer / ignorer + cause par
  fiche), puis appliqué dans **une** transaction. Conflit d'alias avec un contact existant ou
  avec une fiche précédente du même fichier → ignorée, sauf `--replace` (met à jour le numéro
  et le nom du contact existant ; un conflit avec un **groupe** est toujours ignoré).
  sans conflit d'alias, dont le numéro normalisé appartient déjà à un **autre** contact → ignorée
  (« numéro déjà présent : paul ») ; l'ajout manuel du même numéro sous un autre alias reste
  permis. Nom d'affichage de plus de 100 caractères → tronqué à 100, mentionné dans le résumé.
  `--dry-run` affiche le plan sans écrire.
- **Rationale** : tout ou rien en cas d'erreur de base ; l'essai à blanc et l'import réel
  partagent le même calcul, donc affichent la même chose.

## R6 — Résolution d'un destinataire et suggestions

- **Decision** : `resolve(nom)` cherche `key = lower(nom)` dans `contact` puis `contact_group` ;
  un groupe donne ses membres triés par alias, dédoublonnés par numéro (premier alias gardé).
  Introuvable → `usageError` (code 2) : « contact ou groupe introuvable : michel » + jusqu'à 3
  suggestions (préfixe commun, sous-chaîne, puis distance de Levenshtein ≤ 2, calculées en Go
  sur les clés) + « ajoute-le : bsms contact add michel <numéro> ».
- **Rationale** : pas de recherche floue à l'envoi (constitution III) ; suggestions seulement
  dans l'erreur. 1 000 clés en mémoire : < 10 ms (SC-004, SC-009).

## R7 — Envoi à un groupe

- **Decision** :
  - **Confirmation** (FR-020) : sauf `--force` ou `--dry-run`, si stdin **et** stderr sont des
    terminaux, la liste des destinataires est écrite sur stderr puis
    `Envoyer à ces N destinataires ? [o/N]` ; seule « o »/« oui » (casse ignorée) continue ;
    sinon « envoi annulé », code 1. Si stdin n'est pas un terminal : code 2, « envoi à un
    groupe hors terminal : ajoute --force ». Le texte doit donc venir de l'argument, ou d'un
    pipe avec `--force`.
  - **En file** : une transaction insère N SMS (même texte, priorité, échéance), avec `alias`
    et `group_name` figés.
  - **Immédiat** : un seul `pick` et une seule session (verrou de transfert compris), envoi
    dans l'ordre des destinataires ; `errRefused` → « rejeté », on continue ; tout autre échec
    → « résultat inconnu » et arrêt, les suivants « non envoyés » (même règle que la passe de
    file corrigée en 002). Code : 3 si un inconnu, sinon 1 si un rejet, sinon 0.
- **Rationale** : la confirmation sur le terminal ne gêne pas les scripts (qui passent
  `--force`) ; l'arrêt au premier inconnu évite d'envoyer N SMS dans une session perdue.

## R8 — Complétion shell

- **Decision** : `ValidArgsFunction` cobra sur `send` (1er argument), `contact show|edit|rm`,
  `group show|add|remove|rename|rm` (noms de groupe puis alias de contacts selon la position),
  `config get|set|unset` (noms de réglage). Elle ouvre la base en lecture
  (`BSMS_DB` respecté), propose `alias\tnom` (description affichée par zsh/fish), filtrée par
  préfixe, avec `ShellCompDirectiveNoFileComp` ; toute erreur → liste vide, aucun message
  (FR-017). Le script vient de la commande `bsms completion bash|zsh|fish` déjà fournie par cobra.
- **Rationale** : mécanisme existant, rien à installer de plus ; `__complete` ne lance pas
  `PersistentPreRunE`, donc ni D-Bus ni minuterie.

## R9 — Assistant interactif

- **Decision** : prompts ligne à ligne en bibliothèque standard (`bufio.Reader` sur stdin,
  questions sur stderr), dans une petite structure `prompter{in, out, ctx}` injectable en test.
  Lancement : `bsms contact add` **sans argument** et `bsms group create` **sans argument** ;
  hors terminal (stdin non TTY) → code 2 avec la forme non interactive. Chaque réponse est
  validée par les mêmes fonctions que la ligne de commande et redemandée en cas d'erreur
  (avec la règle) ; réponse vide = valeur par défaut affichée entre crochets ou champ
  facultatif omis. Membres d'un groupe : alias séparés par des espaces ; `?texte` liste les
  contacts correspondants. Récapitulatif puis `Enregistrer ? [O/n]`. Ctrl+D (EOF) ou Ctrl+C
  (contexte annulé ; la lecture tourne dans une goroutine) → « abandon, rien n'est enregistré »,
  code 1. L'écriture se fait en une transaction à la fin (un membre supprimé entre-temps →
  erreur explicite).
- **Rationale** : la constitution préfère la stdlib ; `charm.land/huh` apporterait une UI plus
  riche mais une dépendance et des tests plus difficiles pour 2 formulaires courts.
- **Alternatives** : `huh` (rejeté ci-dessus) ; option `--interactive` (le cas sans argument est
  plus naturel et ne crée pas de combinaison d'options).

## R10 — Journaux et affichage

- **Decision** : les événements de `queue poll --watch` restent inchangés (identifiants
  seulement : FR-010, SC-006) ; les étapes `--verbose` (stderr) ne citent ni alias, ni nom, ni
  numéro : l'étape existante « envoi à +687… » de `send` devient « envoi (gsm7, 1 SMS) », et un
  envoi à un groupe indique le rang (« destinataire 2/3 ») (constitution II, v1.0.1). Les **résultats** demandés (sortie de `send`, `contact list`,
  `queue list`, confirmation) affichent alias, nom et numéro (constitution II, permis). Dans
  `queue list|history|dlq`, le destinataire s'écrit `michele (+687000001)` quand un alias est
  connu, `famille/michele (+687000001)` pour un envoi à un groupe.

## R11 — Migration 2

- **Decision** : deuxième entrée de `migrations` : tables `contact`, `contact_group`,
  `group_member` (`ON DELETE CASCADE` des deux côtés), `setting`, triggers d'espace de noms,
  et `ALTER TABLE sms ADD COLUMN alias TEXT` / `ADD COLUMN group_name TEXT`. Pas de
  réécriture de `sms` : les SMS existants sont conservés tels quels (SC-005).
