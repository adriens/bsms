# Quickstart: Transfert des SMS vers un réseau Meshtastic

Automatique : `go test -p 1 -count=1 .` (faux nœud en mémoire ou sur 127.0.0.1:0, faux
téléphone, numéros fictifs ; aucun nœud réel, aucun SMS réel).

## Banc sans matériel (TCP)

Prérequis : le banc décrit dans [`docs/mesh-banc.md`](../../docs/mesh-banc.md) : `mesh-mqtt`,
`mesh-a` (127.0.0.1:4404, pour bsms), `mesh-b` (4403, pour l'appli Meshtastic du téléphone).

1. `bsms config set mesh.node 127.0.0.1:4404`
2. `bsms mesh status` : nœud `!0000000a` joignable, canaux `pub (LongFast)` et `bsms-prive`.
3. `bsms mesh send --channel pub "Hello world from github.com/adriens/bsms"` : « remis au
   nœud », code 0 ; le message apparaît sur LongFast dans l'appli (SC-001, < 10 s).
4. `bsms mesh send --channel bsms-prive --dry-run "$(seq -s ' ' 1 200)"` : 3 messages prévus,
   rien d'émis ; sans `--dry-run` : `1/3`, `2/3`, `3/3` dans l'ordre (SC-006).
5. `bsms mesh send --channel inconnu "x"` : code 2 et liste des canaux.
6. `podman stop mesh-a` puis `bsms mesh send --channel pub "x"` : code 4, message en file ;
   `podman start mesh-a` puis `bsms serve` : le message part, événements `mesh_node_lost`
   puis `mesh_node_back` (`bsms events --name 'mesh_*'`).

## Transfert d'un SMS (démo, sans téléphone)

1. `bsms demo` : base de démo, nœud simulé ; transfert actif, `@equipe` permis sur `famille`,
   `demo-02` sur `pub` (semés par la démo).
2. Le générateur dépose des SMS fictifs `mesh:famille …` : ceux d'un membre d'`equipe` donnent
   `mesh_enqueued` puis `mesh_sent` ; ceux des autres contacts `mesh_refused` avec la cause
   (SC-003). Suivre avec `bsms console --demo` (journal) ou l'API.
3. `curl -u demo:demo http://127.0.0.1:8090/mesh/rights` : droits hérités `via equipe` ; aucune clé
   dans `/mesh/channels`.

## USB série (matériel, par l'utilisateur)

1. Nœud branché en USB-C : `ls /dev/serial/by-id/`, puis
   `bsms config set mesh.node /dev/serial/by-id/<nœud>`.
2. Sans le groupe `dialout` (ou `uucp`) : `bsms mesh send --channel pub "x"` → code 4 et la
   correction à faire ; après ajout au groupe et reconnexion : « remis au nœud ».
3. L'appli Meshtastic reste connectée en Bluetooth au même nœud pendant l'envoi.

## Réel de bout en bout (par l'utilisateur, constitution IV)

`bsms serve` actif, transfert actif, un proche autorisé envoie `mesh:famille …` au téléphone de
bsms : le message `Nom : …` apparaît sur `famille` en moins de 2 minutes (SC-002).
