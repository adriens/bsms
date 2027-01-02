# Contract: commandes `bsms mesh` (ajouts de la 027)

Options globales et codes de sortie de la 025 : 0 succès, 1 échec, 2 usage ou réglage,
3 résultat inconnu, 4 en attente.

## `bsms mesh trust <!id>` · `bsms mesh untrust <!id>`

`<!id>` : `!abcd1234`, ou `abcd1234`, ou le numéro décimal. Jamais un nom (deux nœuds peuvent
porter le même).

`trust` :
1. Lit les nœuds connus : une session si le verrou est libre, sinon la copie `mesh_node` tenue à
   jour par `serve`.
2. Refuse avec le code 2 dans trois cas :
   - nœud inconnu : « nœud inconnu du nœud de bsms ; attends qu'il s'annonce, ou envoie-lui un
     message depuis l'appli » ;
   - nœud sans clé publique : « pas de clé publique (firmware < 2.5) » ;
   - le nœud de bsms lui-même.
3. Retient le numéro, le nom et la clé, affiche l'empreinte complète (base64, 44 caractères,
   comme dans l'appli), puis journalise `mesh_trusted`.

`untrust` : retire le nœud (code 0 s'il est absent, et le dit), journalise `mesh_untrusted`.
Les morceaux en attente vers ce nœud sont annulés.

```text
$ bsms mesh trust !0000000b
✓ nœud de confiance !0000000b « Poche » (Meshtastic 0b00)
  clé  q3Zk…(44 caractères)…=
  compare avec l'appli : Nœuds › Poche › Clé publique
⚠ les réponses sont désactivées : bsms mesh on --replies

$ bsms mesh trust !0000000b                  # clé changée depuis le dernier trust
⚠ la clé de !0000000b a changé
  ancienne  q3Zk…=
  nouvelle  Hf8a…=
✓ nouvelle clé retenue

$ bsms mesh trust !00000099
bsms: nœud !00000099 inconnu du nœud de bsms ; attends qu'il s'annonce, ou envoie-lui un message depuis l'appli
                                              # code 2
```

JSON : `{"node": "!0000000b", "name": "Poche", "public_key": "<base64>", "changed": false}`.

## `bsms mesh on [--replies] [--until <date|durée>]`

- `--replies` : `mesh.replies = true`, la cause est effacée, événement `mesh_replies_on`. Trois
  avertissements possibles :
  - « aucun nœud de confiance : bsms mesh trust <!id> » ;
  - « aucun contact autorisé au direct : bsms mesh allow <contact|groupe> direct » ;
  - « `bsms serve` ne tourne pas : les réponses ne sont reçues que pendant `serve` ».
- Sans `--replies` : `mesh.replies = false` (cause `manual` si elles étaient actives), et le dit.
- `--until` s'applique au transfert et aux réponses.
- `mesh on --replies` n'est **jamais** exposé par l'API ni déclenché par un SMS ou le mesh.

```text
$ bsms mesh on --replies --until 3d
✓ transfert mesh actif jusqu'au 2027-01-05 10:00
✓ réponses par SMS actives (10/h, 20/24 h, fenêtre 24 h)
```

## `bsms mesh off`

Comme en 025. Coupe aussi les réponses (`mesh.replies_cause = manual`) et annule les accusés en
attente.

## `bsms mesh status [--offline]`

Lignes ajoutées :

```text
transfert   actif jusqu'au 2027-01-05 10:00
réponses    coupées le 2027-01-03 18:42 par SMS mesh:stop de maman (+687 00 00 01)
            pour rallumer : bsms mesh on --replies
confiance   !0000000b Poche (q3Zk7x…) · !0000000c Voiture (Hf8aP2…, clé changée : refaire bsms mesh trust)
sms mesh    3 sur l'heure (10 max) · 7 sur 24 h (20 max) · fenêtre 24 h
derniers    #412 → maman (+687 00 00 01) accepté · #409 → papa (+687 00 00 02) en file
lien        permanent (serve) depuis 10:02 · !0000000a
nœud        tcp 127.0.0.1:4404 · !0000000a · joignable
canaux      #0 pub (LongFast) · #1 bsms-prive · #2 famille · ⚠ #3 direct (nom réservé)
droits      maman → direct, famille · @famille → famille
file        0 en attente · 0 inconnu · débit 3/20 sur l'heure
```

- `réponses` : `actives`, `désactivées` (cause `manual`), ou « coupées … par plafond du jour »,
  « coupées … par SMS mesh:stop de <contact> (<numéro>) », « arrêtées à l'échéance ». Le nom et
  le numéro sont affichés ici, et jamais dans le journal (principe II). Masqués avec `--mask`.
- `derniers` : les 5 derniers SMS nés du mesh, avec le numéro retenu (principe III).
- `lien` : `permanent (serve)` quand `serve` tient le verrou, sinon `à la demande`.

JSON ajouté :

```json
"replies": {"enabled": false, "cause": "stop", "by": "maman", "at": "…",
            "window": "24h", "rate": 10, "daily": 20, "last_hour": 3, "last_day": 7},
"trusted": [{"node": "!0000000b", "name": "Poche", "key_prefix": "q3Zk7x", "key_changed": false}],
"link": "permanent"
```

## `bsms mesh allow|deny <contact|groupe> direct`

- `direct` est un canal réservé : il donne le droit d'écrire `mesh:` / `mesh:direct` et d'être
  destinataire d'une réponse.
- `stop` est refusé (code 2, « nom réservé »).
- `deny … direct` bloque aussitôt les réponses en cours vers ce contact (FR-004).

## SMS reçus (routage, pas une commande)

| Texte du SMS | Effet |
|---|---|
| `mesh: Tu es bien arrivé ?` / `mesh:direct Tu es bien arrivé ?` | transfert direct à chaque nœud de confiance (droit `direct` requis) |
| `mesh:stop` (casse et espaces ignorés) | coupe les réponses si l'expéditeur a le droit `direct`, sinon `mesh_stop_refused` |
| `mesh:stop merci` | refus « nom réservé » (ni transfert, ni coupure) |
| `mesh:famille …` | canal, inchangé (025) |

Avertissements du transfert direct : « expéditeur sans droit au direct », « aucun nœud de
confiance », « transfert désactivé ».

## Accusés vus dans l'appli Meshtastic

| Situation | Réaction | Texte (réponse au message) |
|---|---|---|
| SMS mis en file | ⏳ | — |
| SMS accepté par le téléphone | ✅ | — |
| SMS refusé, inconnu, expiré, annulé | ❌ | `bsms : SMS à maman non envoyé (résultat inconnu, vérifier avant de renvoyer)` |
| refus de bsms | — | `bsms : <cause>` (ex. `réponses coupées (plafond du jour)`, `réponds à un SMS transféré, dans les 24 h`, `contact sans droit au direct`, `texte vide`, `plafond horaire atteint`) |
| nœud non de confiance, clé changée, non chiffré, canal | aucun | aucun |

Le nom du contact peut figurer dans un texte d'accusé. Ce texte part chiffré vers le nœud de
l'utilisateur ; ce n'est pas un journal.

## Réglages (`bsms config set`)

`mesh.reply_window` (1h–72h), `mesh.reply_rate` (1–60), `mesh.reply_daily` (1–200).
`mesh.replies`, `mesh.replies_cause`, `mesh.replies_by`, `mesh.replies_at` : refusés par
`config set` (code 2, « utilise bsms mesh on --replies »).

## Démo

Le nœud simulé déclare un nœud de confiance `!00de0001` « Poche (démo) », qui répond à un
transfert direct sur deux. Aucune ouverture réseau ni série.
