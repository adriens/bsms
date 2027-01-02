# Quickstart: Répondre par SMS depuis le réseau Meshtastic

Tests automatiques : `go test -p 1 -count=1 .`. Ils utilisent le faux nœud (paquets injectés :
message direct chiffré ou non, clé fausse, canal, doublon), le faux téléphone et des numéros
fictifs. Aucun nœud réel, aucun SMS réel.

## 0. Banc : passer au chiffrement par clé publique (une fois)

Les nœuds du banc de la 025 tournent avec `-s`, qui **désactive le chiffrement par clé publique à
l'envoi** (research R15). Il faut les recréer avec une config `Lora: Module: sim` ; la procédure
est dans [`docs/mesh-banc.md`](../../docs/mesh-banc.md), mise à jour par la 027.

Attendu :
- les deux nœuds se voient, avec une clé publique (`meshtastic --host localhost:4404 --nodes`) ;
- `--get lora.ignore_mqtt` vaut `False` sur A **et** B ;
- l'appli, reliée à B, voit A dans la liste des nœuds.

Les clés changent à la recréation : si l'appli avait déjà vu A, supprime A de sa liste des nœuds.

## 1. Déclarer le nœud de poche (B)

```sh
bsms config set mesh.node 127.0.0.1:4404
bsms mesh trust !0000000b
```

Attendu : nom et empreinte de 44 caractères, identiques à ceux de l'appli (Nœuds › B › Clé
publique). `bsms mesh trust !00000099` donne le code 2, « nœud inconnu ».

## 2. Contact autorisé et réponses actives

Numéros fictifs uniquement.

```sh
bsms contact add maman +687000001
bsms mesh allow maman direct
bsms mesh on --replies --until 1d
bsms mesh status
```

Attendu : `réponses actives`, `confiance !0000000b …`, `sms mesh 0 sur l'heure (10 max) · 0 sur
24 h (20 max)`.

## 3. Aller et retour (démo, sans téléphone ni nœud)

1. `bsms demo` : nœud simulé, nœud de confiance simulé `!00de0001`, et `@equipe` autorisé au
   direct.
2. Le générateur dépose des SMS `mesh: …`, transférés en direct, puis le nœud simulé répond à
   un sur deux. On observe alors, dans l'ordre : `mesh_sent` (`node` = `!00de0001`),
   `mesh_rx_queued`, `sms_enqueued`, `mesh_ack_sent` (`queued`), puis `sms_sent` et
   `mesh_ack_sent` (`accepted`).
3. `curl -u demo:demo http://127.0.0.1:8090/mesh/replies` : aucun champ texte.
   `/mesh/trusted` donne la clé en base64.

## 4. Refus (tests automatiques, et démo pour l'affichage)

| Cas | Attendu |
|---|---|
| message de canal d'un nœud de confiance | ignoré, aucun événement, aucun accusé |
| message direct d'un nœud non déclaré | `mesh_rx_rejected` (nœud non autorisé), aucun accusé |
| clé changée (`mesh_node` ≠ `mesh_trust`) | `mesh_rx_rejected` (clé changée), aucun accusé |
| `pki_encrypted` faux | `mesh_rx_rejected` (non chiffré) |
| message libre, pas une réponse | ❌ pas de SMS ; texte « réponds à un SMS transféré, dans les 24 h » |
| réponse après 25 h | refus « hors fenêtre » |
| contact supprimé, ou `mesh deny maman direct` | refus « contact introuvable » / « sans droit au direct » |
| même paquet deux fois, même après redémarrage de `serve` | un seul SMS, `mesh_rx_duplicate` |
| 11ᵉ réponse de l'heure | refus « plafond horaire » |
| 21ᵉ réponse sur 24 h | refus, `mesh_replies_off` (daily), les réponses suivantes reçoivent « réponses coupées » |
| SMS `mesh:stop` de maman | `mesh_replies_off` (stop) ; `bsms mesh status` : « coupées … par SMS mesh:stop de maman » |
| SMS `mesh:stop` d'un inconnu | `mesh_stop_refused`, rien ne change |
| `mesh:stop merci` | refus « nom réservé » |

## 5. Bout en bout : auto-test réel (manuel, par l'utilisateur)

But : envoyer un message depuis son téléphone, via Meshtastic, à lui-même. C'est le seul test qui
envoie un vrai SMS ; l'utilisateur le lance lui-même, vers son propre numéro (principe IV).

Prérequis :
- l'étape 0 ;
- `bsms serve` lancé, avec le téléphone relié et la réception active (`inbox.enabled`) ;
- l'appli Meshtastic reliée au nœud de poche (B sur le banc).

1. Contact `moi` avec **son propre numéro**, puis `bsms mesh allow moi direct`.
2. `bsms mesh trust !<id du nœud de poche>` (sur le banc : `!0000000b`).
3. `bsms mesh on --replies --until 2h`.
4. Depuis son téléphone, il s'envoie à lui-même (au numéro du téléphone de bsms) le SMS
   `mesh: test aller`. Après la relève (≤ `inbox.interval`), le message direct « moi : test
   aller » arrive dans l'appli.
5. Il **répond** à ce message dans l'appli (appui long › Répondre) : « test retour ». Attendu en
   moins de 15 s (SC-001) :
   - la coche d'accusé radio, puis la réaction ⏳, puis ✅ ;
   - le SMS « test retour » reçu sur son téléphone, envoyé par bsms depuis le même numéro ; il
     ne commence pas par `mesh:`, donc il n'y a pas de boucle ;
   - `bsms events --name 'mesh_*'` : aucun texte.
6. Un message écrit dans l'appli **sans** « Répondre » reçoit le texte d'usage, sans SMS.
7. Coupure : SMS `mesh:stop` depuis son téléphone. `bsms mesh status` montre « coupées … par
   SMS mesh:stop de moi », et une nouvelle réponse dans l'appli reçoit « réponses coupées ».
8. Nettoyer : `bsms mesh off`, `bsms mesh untrust !…`, `bsms mesh deny moi direct`.

À noter dans la PR : l'appli affiche-t-elle bien les réactions et la coche à travers le pont
MQTT du banc (research R9) ?
