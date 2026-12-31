# Quickstart: valider le mode démo

Aucun téléphone n'est nécessaire. Aucune étape n'envoie de SMS.

## Prérequis

```sh
task build                      # bin/bsms
export DEMO_HOME=$(mktemp -d)   # isole ~/.config pour l'essai
export XDG_CONFIG_HOME=$DEMO_HOME
```

## 1. Démarrage et historique (US1, SC-001)

```sh
bin/bsms demo
```

Attendu : bandeau « SIMULATION : aucun SMS ne sera envoyé », adresses en :8090, identifiants
`demo / demo` (voir [contracts/cli.md](./contracts/cli.md)). Ouvrir `http://127.0.0.1:8090/dashboard`
(demo/demo) en moins de 30 s : barres 24 h et 7 j non vides, cartes avec écart, bandeau SIMULATION.

```sh
curl -s -u demo:demo http://127.0.0.1:8090/health   # "simulation": true
```

## 2. Trafic et états (US2, SC-002, SC-003)

Laisser tourner 5 minutes. Attendu : ≥ 5 nouveaux SMS par minute dans le fil d'activité ; au
moins une coupure « téléphone injoignable » avec délai avant nouvel essai ; des SMS envoyés,
rejetés, inconnus, expirés et annulés (refus des SMS). Le journal ne montre ni numéro ni texte,
chaque ligne commence par « démo · ».

## 3. SMS de l'utilisateur (US3)

```sh
curl -s -u demo:demo -H 'Content-Type: application/json' \
  -d '{"textMessage":{"text":"Essai démo"},"phoneNumbers":["+687000099"]}' \
  http://127.0.0.1:8090/messages
BSMS_DB=$DEMO_HOME/bsms/demo/bsms.db bin/bsms queue list --all | tail -3
BSMS_DB=$DEMO_HOME/bsms/demo/bsms.db bin/bsms send +687000099 "x"   # refus, code 1
```

## 4. Console (US5)

Dans un autre terminal : `bin/bsms console --demo` → bandeau SIMULATION, la file bouge seule.
Arrêter la démo (Ctrl-C), puis `bin/bsms demo --console` → console, et le tableau de bord reste
servi ; `q` arrête tout, code 0.

## 5. Réglages (US4)

```sh
bin/bsms demo --pace charge          # nettement plus de SMS par minute
bin/bsms demo --no-traffic           # seul l'historique
bin/bsms serve --port 8090 &         # puis : bin/bsms demo → port occupé, propose --port
bin/bsms demo --reset                # base neuve
```

## 6. Garde-fous (FR-002 à FR-004, SC-004, SC-005)

```sh
bin/bsms contact add essai +687000050          # crée la « vraie » base de l'essai
sha256sum $DEMO_HOME/bsms/bsms.db              # à comparer après une démo : identique
export XDG_CONFIG_HOME=$(mktemp -d)            # dossier vierge
mkdir -p $XDG_CONFIG_HOME/bsms/demo && cp $DEMO_HOME/bsms/bsms.db $XDG_CONFIG_HOME/bsms/demo/
bin/bsms demo                                  # refus, code 1 : pas une base de démo
bin/bsms demo --reset                          # refus aussi : jamais d'effacement d'une base non marquée
```

Tests automatiques : `go test -run Demo ./...` (téléphone simulé, générateur, historique,
garde-fous, `newPhone` jamais appelé).

## Nettoyage

```sh
rm -rf "$DEMO_HOME"
```
