# Quickstart : valider la réception des SMS (013)

Contrats : [cli.md](./contracts/cli.md), [api.md](./contracts/api.md),
[console-web.md](./contracts/console-web.md). Modèle : [data-model.md](./data-model.md).

## 1. Automatique (sans téléphone)

```bash
task lint && task test build && go test -race ./...
```

Doivent couvrir : relève et déduplication (100 relèves, SC-002), renumérotation, rapprochement du
carnet (inconnu, unique, ambigu, « INFO »), point de départ et `--since`, conservation et
exception STOP (R9), mots-clés STOP, lu/non lu, priorité des envois (SC-003), journaux sans
numéro ni texte (SC-004), téléphone simulé jamais modifié (SC-005), API, carte web, console, démo.

## 2. Démo (sans téléphone)

```bash
bsms demo &                       # ~2 min
BSMS_DB=~/.config/bsms/demo/bsms.db bsms inbox list
```

Attendu : SMS reçus fictifs (carnet fictif, inconnus +6870000xx, « INFO », un « STOP »),
onglet 6 « Reçus » de la console, carte « SMS reçus » (période du tableau de bord) sur `http://127.0.0.1:8090/dashboard`.

## 3. Téléphone réel (manuel, avec accord explicite — principe IV)

Prérequis : téléphone appairé, accès aux messages autorisé.

```bash
bsms inbox fetch                          # → code 1 : réception désactivée
bsms config set inbox.enabled true
bsms inbox fetch                          # → « aucun nouveau SMS » (anciens ignorés)
```

Puis, **avec l'accord de l'utilisateur**, s'envoyer un SMS depuis un autre appareil :

```bash
bsms inbox fetch                          # → « 1 nouveau SMS »
bsms inbox list --unread                  # le SMS, marqué ●
bsms inbox show <id>                      # texte exact ; passe lu dans bsms
```

Vérifier sur le téléphone que le SMS est **toujours non lu** et toujours présent (FR-002).

```bash
bsms inbox fetch --since 3d               # importe les 3 derniers jours, sans doublon
bsms inbox fetch --since 3d               # → « aucun nouveau SMS »
bsms serve                                # puis s'envoyer un 2e SMS : visible < 2 min
bsms inbox purge --force                  # base locale vidée, téléphone intact
```

Journal de `serve` : `inbox_fetched` / `sms_received` avec identifiants et nombres seulement.
