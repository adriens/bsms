# Quickstart : vérifier le journal d'événements (015)

Tout se fait sur une base temporaire avec un téléphone simulé ou la démo : aucun SMS réel,
aucun téléphone contacté (principe IV). Données fictives seulement (+6870000xx).

## Prérequis

```bash
go build -o /tmp/bsms .
export HOME=$(mktemp -d) XDG_CONFIG_HOME=   # jamais la vraie base
export BSMS_DB=$HOME/.config/bsms/demo/bsms.db   # pour viser la base de démo depuis la CLI
```

## 1. Tests automatiques

```bash
gofmt -l . && go vet ./... && go test ./... && go test -race ./...
```

Couvrent : atomicité fait + événement (erreur injectée → ni l'un ni l'autre, FR-002) ; un
événement attendu par action et par origine (SC-001) ; `AUTOINCREMENT` (table vidée → `seq`
suivant > dernier) ; curseur API sans trou ni doublon pendant des écritures concurrentes
(SC-003) ; `missed` après conservation ; aucune donnée personnelle dans `event` (SC-004) ;
réveil inotify entre deux processus et filet d'1 s sans inotify (SC-002) ; nettoyage horaire
(SC-007, horloge simulée) ; reprise unique à la migration 6 (FR-018) ; benchmark d'envoi avec
et sans journal (SC-005, écart ≤ 5 %).

## 2. Démo : diffusion homogène (US1, US2)

```bash
/tmp/bsms demo &                      # base de démo, port 8090, trafic et reçus simulés
/tmp/bsms events --follow             # terminal 2 : suit le journal
/tmp/bsms queue cancel <id en attente> # terminal 3 : origine cli
```

Attendu : en moins de 2 s, « annulé #id » apparaît dans `events --follow` **et** dans le journal
de la démo avec `(cli)` ; le fil du tableau de bord le montre au rafraîchissement suivant.

## 3. Consultation (US3)

```bash
/tmp/bsms events --sms <id>            # mise en file → issue, en une commande (SC-006)
/tmp/bsms events --level warn --since 1h
curl -su demo:demo "http://127.0.0.1:8090/events?after=0&limit=5" | jq .
```

Attendu : pages croissantes, `last_seq` à repasser en `after`, `"simulation": true` en démo.
Console : `bsms console`, touche `7`, `/annul`, `Entrée` ouvre le SMS.

## 4. Redémarrage (US2 sc. 2–3)

Arrêter la démo (Ctrl-C), lancer `bsms queue cancel` sur un autre SMS, relancer la démo :
le fil web montre les derniers événements (dont l'annulation) ; le journal de la démo ne
réécrit pas ce qui précède son démarrage.

## 5. Mise à jour d'une base existante (FR-018)

Copier une base de la version 0.18 (ex. base de démo créée avec `v0.18.0`), l'ouvrir avec la
nouvelle version : `bsms events` liste les issues des SMS terminés, origine `reprise`, une seule
fois (relancer : pas de doublon).

## 6. Vérification réelle (facultative, avec accord explicite)

Avec `serve` sur le vrai téléphone : envoi d'un SMS de test **uniquement si le mainteneur
l'accepte**, puis `bsms events --sms <id>` : `mis en file` → `envoyé`, origine `cli` ou `api`.
