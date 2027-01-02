# Banc de test Meshtastic sans matériel

Ce banc permet de tester `bsms mesh` de bout en bout, **sans aucune radio LoRa** : bsms
envoie un message à un nœud simulé, et il arrive dans l'appli Meshtastic de ton téléphone.

Le banc n'est **pas obligatoire** :

| Cas | Il faut | Réglage |
|---|---|---|
| Nœud réel (T-Beam, Heltec, Cardputer…) | la carte en USB ou sur le réseau | `bsms config set mesh.node /dev/ttyACM0` (ou `hôte:4403`) |
| Démo | rien | `bsms demo` : nœud simulé intégré, aucune ouverture réseau ni série |
| **Ce banc** | podman (rootless) | `bsms config set mesh.node 127.0.0.1:4404` |

Origine : [#82](https://github.com/adriens/bsms/issues/82). Aucune commande ne demande
`sudo`, sauf l'ouverture du port dans le pare-feu (étape 4), à faire toi-même.

## Architecture

```text
 bsms ──► nœud A (mesh-a)        broker MQTT            nœud B (mesh-b)          téléphone
          meshtasticd sim   ──►  NanoMQ           ──►   meshtasticd sim    ──►  appli Meshtastic
          !0000000a              mesh-mqtt:1883         !0000000b               (Wi-Fi, TCP)
          127.0.0.1:4404         réseau podman          0.0.0.0:4403
          (local seul)           meshnet                (ouvert au LAN)
```

**Pourquoi deux nœuds ?** Un nœud ne « reçoit » jamais ses propres paquets, et en mode
simulé ce qu'il émet n'est renvoyé à ses clients qu'en `SIMULATOR_APP`, que l'appli
ignore. Le MQTT joue le rôle de la radio entre A et B.

**Pourquoi `Lora: Module: sim` et pas `-s` ?** Avec `meshtasticd -s`, le firmware
n'utilise **jamais le chiffrement par clé publique à l'envoi** : les messages directs
partent chiffrés par canal et le nœud destinataire les jette (« Rejecting legacy DM »).
Les réponses par SMS (`bsms mesh trust`, `mesh on --replies`) exigent des messages
directs chiffrés par clé publique. Une config `Lora: Module: sim` garde la radio
factice et le pont MQTT, **et** chiffre par clé publique : les messages directs passent
par le broker sur `msh/EU_868/2/e/PKI/+`.

## 1. Conteneurs

```bash
mkdir -p ~/.config/mesh-banc
printf 'Lora:\n  Module: sim\n' > ~/.config/mesh-banc/sim.yaml
podman network create meshnet
podman run -d --name mesh-mqtt --network meshnet --restart=always docker.io/emqx/nanomq:latest
podman run -d --name mesh-a --network meshnet --restart=always -p 127.0.0.1:4404:4403 \
  -v ~/.config/mesh-banc/sim.yaml:/etc/sim.yaml:ro \
  docker.io/meshtastic/meshtasticd:latest meshtasticd -c /etc/sim.yaml -h AA:00:00:00:00:0A
podman run -d --name mesh-b --network meshnet --restart=always -p 0.0.0.0:4403:4403 \
  -v ~/.config/mesh-banc/sim.yaml:/etc/sim.yaml:ro \
  docker.io/meshtastic/meshtasticd:latest meshtasticd -c /etc/sim.yaml -h BB:00:00:00:00:0B
```

- `--restart=always` est **indispensable** : chaque écriture de config redémarre le nœud,
  ce qui arrête le conteneur.
- Les réglages et la **clé privée** du nœud sont stockés **dans le conteneur** (volume
  `/var/lib/meshtasticd`). Pour reprendre le banc, **redémarrer** (`podman restart`,
  `podman start`) plutôt que recréer : un conteneur recréé repart sans réglages et avec
  une **nouvelle clé**, et il faut refaire l'étape 2, `bsms mesh trust`, et supprimer
  l'ancien nœud de la liste de l'appli.
- Venant d'un banc en `-s` (025) : supprimer mesh-a et mesh-b (`podman rm -f`) et les
  recréer ainsi ; la config passe en ligne de commande, elle ne se change pas à chaud.
- NanoMQ plutôt que Mosquitto : ce dernier refusait de démarrer sans fichier de config.
- Podman rootless : lance ces commandes avec ton vrai `HOME`, sinon `podman ps` ne voit
  pas les conteneurs.

## 2. Configuration des nœuds

Avec la CLI Python Meshtastic, **pour le banc uniquement** (bsms n'en dépend pas). Attendre
environ 12 s entre deux commandes : chaque réglage redémarre le nœud.

```bash
M="uvx --from meshtastic meshtastic"
for H in localhost:4404 localhost:4403; do   # A puis B
  $M --host $H --set lora.region EU_868
  $M --host $H --set lora.config_ok_to_mqtt true
  $M --host $H --set mqtt.enabled true --set mqtt.address mesh-mqtt \
               --set mqtt.encryption_enabled true --set mqtt.root msh/EU_868
done

# ignore_mqtt : SEUL dans sa commande (groupé avec d'autres --set, il n'est pas
# appliqué), puis vérifié ; à True, tout ce qui arrive par MQTT est jeté.
for H in localhost:4404 localhost:4403; do
  $M --host $H --set lora.ignore_mqtt false
  sleep 12
  $M --host $H --get lora.ignore_mqtt          # attendu : lora.ignore_mqtt: False
done

# canal privé sur A, copié vers B par l'URL (elle contient la clé : ne pas la garder)
$M --host localhost:4404 --ch-add bsms-prive
$M --host localhost:4404 --info | grep -o 'https://meshtastic.org/e/#[^ ]*' > /tmp/meshurl
$M --host localhost:4403 --seturl "$(cat /tmp/meshurl)" && rm -f /tmp/meshurl

# envoi et réception MQTT sur chaque canal, sur A et sur B
for H in localhost:4404 localhost:4403; do for I in 0 1; do
  $M --host $H --ch-index $I --ch-set uplink_enabled true --ch-set downlink_enabled true
done; done

podman restart mesh-a mesh-b   # force la connexion MQTT
```

Contrôle : `podman logs mesh-b | grep -E "MQTT connected|Subscribe"` doit montrer
`msh/EU_868/2/e/LongFast/+`, `msh/EU_868/2/e/bsms-prive/+` et `msh/EU_868/2/e/PKI/+`.

### Échange des NodeInfo (clés publiques)

Un nœud n'apprend la clé publique d'un autre qu'en recevant son NodeInfo : diffusé au
démarrage, puis toutes les 3 h. Après la config, redémarrer les deux nœuds **ensemble**
pour qu'ils s'annoncent l'un à l'autre, puis vérifier :

```bash
podman restart mesh-a mesh-b
sleep 30
$M --host localhost:4404 --nodes   # B y figure, colonne Pubkey remplie
$M --host localhost:4403 --nodes   # A y figure, colonne Pubkey remplie
```

Si la colonne Pubkey reste vide, refaire un `podman restart` du nœud qui manque (ou
« Échanger les infos » depuis l'appli, sur B). Sans clé, un message direct échoue
(`PKI_SEND_FAIL_PUBLIC_KEY`) et `bsms mesh trust` refuse le nœud.

## 3. Brancher bsms sur le nœud A

```bash
bsms config set mesh.node 127.0.0.1:4404
bsms mesh status
```

Attendu : nœud `tcp 127.0.0.1:4404 · !0000000a · joignable`, canaux `#0 pub (LongFast)` et
`#1 bsms-prive`.

## 4. Connecter le téléphone au nœud B (Wi-Fi)

1. Le téléphone et le PC sont sur le même réseau Wi-Fi. IP du PC : `hostname -I`.
2. Si un pare-feu est actif (`systemctl is-active ufw`), ouvrir le port **au LAN seulement**,
   par exemple `sudo ufw allow from 192.168.1.0/24 to any port 4403 proto tcp` (adapter le
   sous-réseau).
3. Appli Meshtastic → connexion → **+** (réseau / IP) → `<IP du PC>:4403`.
4. L'appli affiche le nœud B et les canaux `LongFast` (0) et `bsms-prive` (1).

## 5. Test de bout en bout

Une fois l'appli connectée (le nœud ne rejoue pas ce qui a été émis avant) :

```bash
bsms mesh send --channel pub "Bonjour depuis bsms 👋, si tu lis ceci c'est gagné !"
```

Attendu : `remis au nœud !0000000a`, code 0, puis le message sur **LongFast** dans l'appli
en quelques secondes.

Texte long (découpe en messages `k/n` de 233 octets au plus) :

```bash
T="Test de longueur bsms."; for i in $(seq 1 30); do T="$T [$i] abcdefghij"; done
bsms mesh send --channel pub "$T"
podman logs --since 2m mesh-b | grep 'Received text msg'   # 1/3, 2/3, 3/3 complets
```

Les autres scénarios (canal inconnu, nœud arrêté puis relancé, transfert d'un SMS
`mesh:<canal>`) sont dans
[`specs/025-mesh-forward/quickstart.md`](../specs/025-mesh-forward/quickstart.md).

## 6. Messages directs et réponses par SMS

B joue le nœud de poche : bsms (sur A) lui envoie les SMS `mesh: …` en direct, et
accepte ses réponses. Numéros fictifs uniquement pour les essais.

```bash
bsms mesh trust !0000000b          # l'empreinte doit être celle de l'appli (Nœuds › B)
bsms contact add maman +687000001
bsms mesh allow maman direct
bsms mesh on --replies --until 1d
bsms serve                         # les réponses ne sont reçues que pendant serve
```

Contrôles sans téléphone de bsms (aucun SMS ne part) :

- message direct libre de B vers A (`$M --host localhost:4403 --dest '!0000000a'
  --sendtext "essai"`) : `bsms events --name 'mesh_*'` montre `mesh_rx_refused`
  (« réponds à un SMS transféré, dans les 24 h ») puis `mesh_ack_sent`, et B reçoit la
  réponse chiffrée par clé publique (`podman logs mesh-b | grep 'PKI Decryption worked'`) ;
- message de canal de B : ignoré, aucun événement ;
- `bsms mesh status` : `lien permanent (serve)` tant que serve tourne.

Le bout en bout avec un vrai SMS (réponse dans l'appli, ⏳ puis ✅, SMS reçu) est
l'étape 5 de [`specs/027-mesh-reply/quickstart.md`](../specs/027-mesh-reply/quickstart.md) :
à faire toi-même, vers ton propre numéro.

Après le test : `bsms config set mesh.node ""` si tu ne gardes pas le banc.

## Pièges

| Symptôme | Cause | Correctif |
|---|---|---|
| Logs « MQTT not connected, queue packet » | après un changement MQTT, le nœud ne retente pas | `podman restart` du conteneur |
| B ne reçoit rien alors que A publie | `mqtt.root` différent entre A et B | `msh/EU_868` partout |
| B déchiffre (« Msg came in via MQTT »), l'appli ne voit rien | `lora.ignore_mqtt=true`, activé par l'appli au premier branchement | `--set lora.ignore_mqtt false` puis restart |
| Canal 0 muet après `--seturl` | l'URL ne transporte pas uplink/downlink du canal primaire | `--ch-index 0 --ch-set uplink_enabled true …` |
| L'appli ne se connecte pas | pare-feu (ufw) | étape 4.2 |
| Messages envoyés avant la connexion de l'appli absents | pas de rejeu à la reconnexion | renvoyer une fois connecté |
| Messages du téléphone marqués « fail » | diffusion sans voisin radio, pas d'ack implicite | normal en simulation |
| Accents affichés `##` dans les logs | rendu des logs seulement | l'appli affiche bien les accents |
| `mesh send --timeout 5s` : code 4 juste après un autre envoi | espacement entre messages (`mesh.spacing`) | attendre, ou laisser `bsms serve` envoyer |
| Logs « Rejecting legacy DM », le message direct n'arrive pas | un des nœuds tourne en `-s` : pas de chiffrement par clé publique à l'envoi | recréer les nœuds avec `-c /etc/sim.yaml` (étape 1) |
| `lora.ignore_mqtt` revenu à `True` | réglé avec d'autres `--set`, ou activé par l'appli au branchement | le régler seul, puis `--get` (étape 2) |
| `bsms mesh trust` : « pas de clé publique », ou message direct `PKI_SEND_FAIL_PUBLIC_KEY` | NodeInfo pas encore échangé | `podman restart mesh-a mesh-b`, puis `--nodes` |
| Clé changée après une reprise (`mesh status` : « clé changée ») | conteneur recréé au lieu de redémarré | comparer l'empreinte, `bsms mesh trust` ; dans l'appli, supprimer l'ancien nœud |
| Réponse de l'appli sans effet, aucun événement `mesh_rx_*` | `bsms serve` arrêté, ou aucun nœud de confiance (pas de lien permanent) | lancer `bsms serve`, `bsms mesh trust` |

## Sécurité

- L'API TCP 4403 de Meshtastic n'a **ni chiffrement ni authentification**. Le nœud A (celui
  de bsms) n'écoute que sur `127.0.0.1` ; B n'est ouvert qu'au LAN, le temps du test.
- La clé du canal privé reste dans les nœuds ; bsms ne la lit ni ne l'écrit jamais.

## Arrêt, reprise, suppression

```bash
podman stop mesh-a mesh-b mesh-mqtt      # arrêt
podman start mesh-mqtt mesh-a mesh-b     # reprise (config et clés conservées dans les conteneurs)
podman rm -f mesh-a mesh-b mesh-mqtt && podman network rm meshnet   # suppression
```
