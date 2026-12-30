# Contract: interface en ligne de commande (file d'attente)

Complète [001 contracts/cli.md](../../001-send-sms-bluetooth/contracts/cli.md). Options globales
inchangées : `--device`, `--timeout`, `--json`, `--verbose`, à n'importe quelle position.
Variables : `BSMS_DEVICE`, `BSMS_DB` (chemin de la base), `BSMS_RETENTION` (défaut `30d`).
Exemples avec numéros fictifs uniquement.

## send --queue

```text
bsms send --queue [--priority low|high|urgent] [--ttl DURÉE|DATE] <numéro> [texte|-]
```

- Valide comme `send` (code 2 si invalide), enregistre, **aucun accès Bluetooth** (< 1 s).
- `--ttl` : `30m`, `2h`, `3d`, ou RFC 3339 ; défaut `24h`. `--priority` : défaut `low`.
- `--ttl`/`--priority` sans `--queue`, ou `--queue` avec `--dry-run` : code 2.
- stdout : `en file #12 (file default, priorité urgent) pour +687000001, échéance 2026-12-31 18:00`
- stderr, si `urgent` et hors `--json` : `rappel : ce SMS urgent partira au prochain traitement
  de la file : lance « bsms queue poll » (ou « bsms queue poll --watch » en continu)`.
- stderr, si plus d'un SMS : même avertissement que `send`.
- Codes : 0 enregistré, 1 base inaccessible, 2 usage.

## queue list

```text
bsms queue list
```

SMS en attente/en cours dans l'ordre d'envoi, une ligne chacun :
`#12  urgent  +687000001  « Alerte porte… »  échéance 18:00  tentatives 2  (dernière erreur)`.
File vide : `file default : vide` (code 0).

## queue history

```text
bsms queue history [--state sent|rejected|unknown|expired|cancelled] [--limit N]
```

SMS terminés, du plus récent au plus ancien (`--limit` défaut 20) :
`#9  envoyé  2026-12-31 09:40  +687000001  « Bonjour… »`.

## queue dlq

```text
bsms queue dlq [--state rejected|unknown|expired] [--limit N]
```

Une ligne par SMS (plus récent d'abord), puis le total par état :

```text
#11  résultat inconnu  2026-12-31 09:42  urgent  +687000002  « Alerte… »  tentatives 1  interrompu pendant le transfert  → rejoué #14
#10  expiré            2026-12-31 08:00  low     +687000001  « Bonjour… »  tentatives 6  téléphone injoignable
DLQ file default : 2 SMS (résultat inconnu 1, expiré 1, rejeté 0)
```

## queue poll

```text
bsms queue poll [--watch]
```

- Sans `--watch` : une passe. Expire les SMS échus, puis envoie un par un, ordre réévalué avant
  chaque SMS (`urgent` > `high` > `low`, puis plus ancien). S'arrête au premier échec de
  connexion. Bilan final sur stdout :
  `file default : 2 envoyés, 0 rejeté, 0 inconnu, 1 expiré, 0 en attente`.
- `--watch` : traitement continu jusqu'à Ctrl-C/SIGTERM ; une ligne de journal par événement
  (stderr en mode humain, stdout en `--json`), sans numéro ni texte :
  `2026-12-31T09:30:00+11:00  envoyé  #12  urgent`.
- `--timeout` s'applique à chaque étape (session, envoi d'un SMS), pas à la passe.
- Codes (passe) : 3 si un inconnu ; sinon 1 si un rejeté ou erreur de base/téléphone ; sinon 4
  s'il reste des SMS en attente ; sinon 0. `--watch` : 0 à l'arrêt demandé, 1 erreur de base.

## queue cancel

```text
bsms queue cancel <id>
```

`pending` → `cancelled` : `#12 annulé`. Inexistant, terminé ou en cours : code 1.

## queue priority

```text
bsms queue priority <id> low|high|urgent
```

`pending` seulement : `#12 : priorité low → urgent`. Niveau invalide : code 2 ; id inexistant,
terminé ou en cours : code 1.

## queue replay

```text
bsms queue replay <id> [--priority low|high|urgent] [--ttl DURÉE|DATE]
```

SMS de la DLQ seulement → nouveau SMS en attente : `#11 rejoué en #14 (priorité urgent,
échéance …)` ; rappel `urgent` comme `send --queue`. Hors DLQ ou inexistant : code 1.

## Erreurs communes

- Base illisible, corrompue, dossier non inscriptible : message explicite, code 1, rien envoyé.
- Identifiant non entier : code 2. `#12` et `12` sont acceptés.
- Aide (`bsms --help`) : codes de sortie mis à jour avec 4 (SMS encore en attente).
