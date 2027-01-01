# Contract: commandes `bsms mesh`

Options globales habituelles : `--json`, `--mask`, `--verbose`, `--timeout`. Codes : 0 succès,
1 échec, 2 usage ou réglage, 3 résultat inconnu, 4 message encore en attente (research R12).

## `bsms mesh send [--channel <nom>] [--dry-run] <texte|->`

1. Canal : `--channel`, sinon `mesh.channel`, sinon code 2 (« précise --channel ; le public
   n'est jamais choisi implicitement »). `pub` = public, explicite.
2. Validation du canal sur la copie `mesh_channel` ; nom absent de la copie → session pour la
   relire ; toujours absent → code 2 avec la liste des canaux. Copie vide et nœud injoignable →
   mis en file, vérifié à l'envoi.
3. `--dry-run` : rien en file, rien émis ; affiche canal, octets, découpage.
4. Mise en file (origine `send`, pas de droit requis), puis passe ou suivi de `serve` au plus
   `--timeout` (research R11).

```text
$ bsms mesh send --channel pub "Hello world from github.com/adriens/bsms"
✓ en file mesh #7 sur pub (LongFast), 1 message, 42 octets
✓ #7 remis au nœud !0000000a (réception radio non garantie)

$ bsms mesh send --channel famille --dry-run "$(cat long.txt)"
canal famille (#2) · 612 octets · 3 messages (233 + 233 + 146 octets)
  1/3 Le col est fermé depuis ce matin, la route…
  2/3 …
  3/3 …

$ bsms mesh send --channel pub "test"        # nœud injoignable
✓ en file mesh #8 sur pub, 1 message
bsms: nœud injoignable (127.0.0.1:4403 : connexion refusée) : #8 reste en file, nouvel essai par bsms serve
                                              # code 4

$ bsms mesh send --channel pub "test"        # port série sans droit
bsms: accès refusé au port série /dev/ttyACM0 : ajoute ton compte au groupe dialout (ou uucp), puis reconnecte-toi
                                              # code 4, #9 en file
```

JSON :

```json
{"id": 7, "channel": "pub", "channel_index": 0, "parts": 1, "bytes": 42,
 "messages": [{"id": 7, "part": 1, "state": "sent", "sent_at": "2027-01-01T10:00:02Z"}],
 "node": "!0000000a", "result": "sent"}
```

`result` : `sent`, `pending`, `unknown`, `refused`. En erreur : `error` et `code` en plus.

## `bsms mesh on [--until <date|durée>]` · `bsms mesh off`

- `on` : `mesh.enabled=true`, `mesh.since=maintenant`, `mesh.until` optionnel (durée `2d`, ou
  date). Avertit si aucun droit n'est configuré, si `mesh.node` manque. Événement
  `mesh_enabled`.
- `off` : désactive, annule les morceaux en attente venus de SMS (nombre affiché), événement
  `mesh_disabled`. Idempotents : déjà actif ou inactif → code 0, message qui le dit.

```text
$ bsms mesh on --until 3d
✓ transfert mesh actif jusqu'au 2027-01-04 10:00
⚠ aucun droit configuré : aucun SMS ne sera transféré (bsms mesh allow <contact|groupe> <canal>)
```

## `bsms mesh status [--offline]`

État, échéance, nœud (lien, adresse, locale ou non), résultat d'une session (sauf
`--offline` : copie en base seulement), canaux, droits effectifs résumés, file mesh (en
attente, inconnus, expirés sur 24 h), prochaine reprise si débit atteint.

```text
transfert   actif jusqu'au 2027-01-04 10:00
nœud        tcp 127.0.0.1:4403 · !0000000a · joignable
canaux      #0 pub (LongFast) · #1 bsms-prive · #2 famille
droits      @famille → famille · maman → bsms-prive, famille (via @famille)
file        2 en attente · 0 inconnu · débit 3/20 sur l'heure
```

Code 0 même si le nœud est injoignable (ligne `injoignable` + cause) ; 2 si `mesh.node` absent
et pas `--offline`.

## `bsms mesh allow|deny <contact|groupe> <canal>…` · `bsms mesh rights`

- Cible : alias de contact ou nom de groupe existant (sinon code 2). Jamais un numéro.
- Canal : clé (minuscules) ; `pub` accepté seulement explicitement. Un canal absent de la copie
  est accepté avec un avertissement (le nœud fait foi).
- `allow` déjà présent / `deny` absent : sans effet, signalé, code 0. Événement
  `mesh_rights_changed` (compte, canal ; pas d'alias).
- `rights` : une ligne par contact ou groupe ; droits hérités marqués `via @groupe` ; canaux
  absents du nœud marqués `(absent du nœud)` ; contacts ambigus (numéro partagé) signalés.

```text
$ bsms mesh rights
@famille   famille
maman      bsms-prive · famille (via @famille)
papa       famille (via @famille) · ⚠ numéro partagé avec mamie : jamais transféré
```

## Réglages (`bsms config set`)

`mesh.node`, `mesh.channel`, `mesh.max_parts`, `mesh.rate`, `mesh.spacing`, `mesh.ttl`
(data-model.md). `mesh.enabled`, `mesh.since`, `mesh.until` : refusés par `config set`
(code 2, « utilise bsms mesh on/off »).

## `bsms events`

`--name` accepte un `*` final : `bsms events --name 'mesh_*'`.

## Démo

`bsms demo …` : nœud simulé, `mesh.node` ignoré, aucune ouverture réseau ni série (FR-015).
