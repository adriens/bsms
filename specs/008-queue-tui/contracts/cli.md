# Contract: `bsms console` (alias `bsms tui`)

**Feature**: [spec.md](../spec.md) | **Data model**: [data-model.md](../data-model.md)

## Commande

```text
bsms console [--device MAC] [--timeout 30s]
```

- Ouvre la console plein écran sur la file `default` de `BSMS_DB` (défaut
  `~/.config/bsms/bsms.db`).
- `--device` / `BSMS_DEVICE` : téléphone des passes lancées par la console.
- `--timeout` : délai de chaque étape d'une passe (connexion, envoi d'un SMS) et de l'attente du
  verrou de transfert ; ne limite pas la durée de la console.
- N'ouvre aucun port, ne démarre pas `serve`, n'écrit rien sur stdout/stderr pendant
  l'exécution, aucun journal.

### Refus (erreur d'usage, code 2)

| Cas | Message (stderr) |
|-----|------------------|
| stdin ou stdout n'est pas un terminal | `bsms console demande un terminal interactif : utilise bsms queue list, bsms queue history ou bsms queue dlq` |
| `--json` | même message, en JSON (`{"error": …}`) |
| `--verbose` | `--verbose n'est pas disponible avec bsms console : la trace brouillerait l'écran` |

### Codes de sortie

| Code | Cas |
|------|-----|
| 0 | fermeture par `q`, `:q`, Ctrl-C, SIGTERM |
| 1 | base absente, illisible ou d'un schéma plus récent ; erreur du terminal |
| 2 | erreur d'usage (tableau ci-dessus) |

## Écran

```text
bsms · base ~/.config/bsms/bsms.db · file default · traitement : serve (envoi)
en attente 3 · en cours 1 · envoyés 42 · DLQ 2                    filtre : famille
─ file · ordre d'envoi ──────────────────────────────────────────────── 2/4 ─
  RANG  SMS  PRIORITÉ  DESTINATAIRE                TEXTE                    ÉTAT ...
> 1     #18  urgent    famille/maman (+687000001)  « Rappel rendez-vous… »  en cours
  2     #19  high      +687000002                  « Bonjour »
─────────────────────────────────────────────────────────────────────────────
#17 annulé                                       ?:aide  :vue  /:filtre  q:quitter
```

- Vue file : une colonne RANG (position dans l'ordre d'envoi) précède celles de `queue list`, et la
  priorité est en couleur (urgent rose gras, high violet, low gris).
- Colonnes et libellés : ceux de `queue list` (file), `queue history` (historique), `queue dlq`
  (DLQ).
- Ligne d'état : résultat de la dernière action ou passe, ou raison d'un refus.
- Sous 80×24 : `agrandis le terminal (80×24 minimum)`.

## Vues

| Vue | Commande | Raccourci | Contenu |
|-----|----------|-----------|---------|
| file | `:file` ou `:queue` | `1` | en cours puis en attente, ordre d'envoi |
| historique | `:history` ou `:hist` | `2` | SMS terminés, plus récents d'abord, 500 au plus (« 500 sur N ») |
| DLQ | `:dlq` | `3` | rejetés, résultats inconnus, expirés, avec cause |

`:q` ou `:quit` quittent. Une commande inconnue est signalée dans la ligne d'état.

## Touches

| Touche | Où | Effet |
|--------|----|-------|
| `↑`/`k`, `↓`/`j` | liste | sélection précédente / suivante |
| `PgUp`/`PgDn` | liste | page précédente / suivante |
| `g` / `G` | liste | début / fin |
| `Entrée` | liste | détail du SMS sélectionné |
| `Échap` | détail, superposition | retour ; dans la liste, efface le filtre |
| `/` | liste | saisie du filtre (numéro, alias, groupe) ; Entrée valide, Échap annule |
| `:` | partout | saisie d'une commande de vue |
| `?` | partout | aide des touches de la vue courante |
| `c` | file, détail d'un SMS en attente | annuler (confirmation) |
| `o` | file, détail d'un SMS en attente | priorité : choix `l` low, `h` high, `u` urgent (confirmation) |
| `r` | DLQ, détail d'un SMS de la DLQ | rejouer (confirmation ; renforcée pour un résultat inconnu) |
| `Suppr`, `Ctrl-D` | toutes les vues et le détail, sauf SMS en cours d'envoi | effacer définitivement (confirmation) |
| `p` | partout | lancer une passe (refusée si `serve` envoie ou si une passe tourne) |
| `q`, `Ctrl-C` | partout | quitter (confirmation si une passe tourne) |

Une touche d'action indisponible dans la vue courante affiche la raison dans la ligne d'état
(ex. « rejouer : seulement depuis la DLQ »).

## Confirmations

```text
Annuler #19 ?
  destinataire : famille/maman — Maman (+687000001)
  texte : « Rappel rendez-vous… »
o : oui · autre touche : non
```

Rejeu d'un résultat inconnu :

```text
Rejouer #12 ?  ⚠ résultat inconnu : le téléphone l'a peut-être déjà envoyé.
Le rejouer peut envoyer un doublon à +687000003.
Tape « oui » puis Entrée pour confirmer, Échap pour abandonner :
```

Messages de résultat (ligne d'état) : ceux des commandes `bsms queue` :
`#19 annulé`, `#19 : priorité urgent`, `#12 rejoué en #31 (priorité high, échéance …)`,
`#12 effacé`, ou l'erreur du store (`#19 n'est pas en attente (état : envoyé)`).
Après un rejeu sans `serve` qui envoie : `passe lancée : …` puis le résumé de la passe
(`envoyés 1 · rejetés 0 · …`).

## Détail

Texte complet (retours à la ligne conservés), numéro, nom du contact (s'il existe encore), alias,
groupe, priorité, état, tentatives, dernière erreur, appareil, soumission, échéance, fin,
message API d'origine, « rejeu de #n » / « rejoué en #m ». Relu comme la vue (R2).
