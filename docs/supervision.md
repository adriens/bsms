# Superviser bsms

`bsms serve` publie ses mesures au format Prometheus sur `GET /metrics` : SMS envoyés et
en échec, file d'envoi, DLQ, SMS reçus, état de l'envoi, batterie et signal du
téléphone, sauvegardes, taille de la base. La liste complète est dans le README,
section « Supervision (`/metrics`) ».

Cette page donne la recette de bout en bout pour suivre ces mesures dans le temps,
avec un tableau de bord **dans le terminal**.

Origine : [#81](https://github.com/adriens/bsms/issues/81).

## Quelle solution choisir ?

`/metrics` ne donne que les valeurs **de l'instant**. Pour avoir des courbes, il faut une
base de séries temporelles qui lit `/metrics` à intervalle régulier et garde
l'historique.

| Besoin | Solution | À installer |
|---|---|---|
| Un coup d'œil, sans rien installer | le tableau de bord web de `bsms serve` (`/dashboard`) | rien |
| Les valeurs brutes en direct | `watch` + `curl` (voir plus bas) | rien |
| **Des courbes dans le terminal** | **Prometheus + grafatui** (recette ci-dessous) | 2 binaires |
| Variante plus légère | VictoriaMetrics + grafatui | 2 binaires |
| Une supervision existante | Prometheus, VictoriaMetrics, Grafana : ajouter la cible | rien de plus |

[Prometheus](https://prometheus.io/) est la référence : il garde l'historique, a une
interface web et évalue lui-même les règles d'alerte.
[grafatui](https://github.com/fedexist/grafatui) affiche des tableaux de bord Grafana
dans le terminal, en interrogeant l'API de Prometheus.

## Pourquoi `/metrics` est sans mot de passe

Comme `/health`, `/metrics` répond **sans authentification**, et c'est voulu :

- `bsms serve` n'écoute que sur `127.0.0.1` et `[::1]` : seule ta machine y accède ;
- les mesures ne sont que des compteurs et des jauges, sans numéro, contact, texte de SMS
  ni opérateur (c'est vérifié par les tests) ;
- Prometheus n'a donc aucun secret à stocker.

Les routes qui touchent aux SMS (`/messages`, `/inbox`, `/events`…) restent protégées
par le mot de passe de l'API.

## Recette : Prometheus + grafatui

Rien ne demande `sudo`, et tout reste dans un seul dossier.

### 0. Vérifier que bsms publie ses mesures

Avec `bsms serve` lancé (port 8080 par défaut) :

```bash
curl -s localhost:8080/metrics | grep -v '^#' | head
```

### 1. Installer

```bash
mkdir -p ~/bsms-monitoring && cd ~/bsms-monitoring
curl -sL https://github.com/prometheus/prometheus/releases/download/v3.17.0/prometheus-3.17.0.linux-amd64.tar.gz | tar xz
curl -sLO https://raw.githubusercontent.com/adriens/bsms/main/docs/bsms-grafana.json
brew install fedexist/grafatui/grafatui
```

- Prometheus : un seul binaire, à prendre sur
  [la page des versions](https://github.com/prometheus/prometheus/releases) pour un
  autre système ou une autre architecture.
- grafatui existe aussi en `.deb`, en `.rpm` et en binaire sur
  [ses versions](https://github.com/fedexist/grafatui/releases).
- [`bsms-grafana.json`](bsms-grafana.json) est le tableau de bord bsms au format Grafana.

### 2. Dire à Prometheus de lire bsms toutes les 5 s

```bash
cat > prometheus.yml <<'EOF'
scrape_configs:
  - job_name: bsms
    scrape_interval: 5s
    static_configs:
      - targets: ["localhost:8080"]
EOF
prometheus-3.17.0.linux-amd64/promtool check config prometheus.yml
```

### 3. Lancer Prometheus (terminal 1)

```bash
cd ~/bsms-monitoring && prometheus-3.17.0.linux-amd64/prometheus \
  --config.file=prometheus.yml --storage.tsdb.path=./data \
  --storage.tsdb.retention.time=7d --web.listen-address=127.0.0.1:9090
```

- `--web.listen-address=127.0.0.1:9090` : Prometheus n'écoute qu'en local, comme bsms.
- Pour vérifier, ouvre <http://127.0.0.1:9090/targets> : la cible `bsms` doit être
  **UP**.

### 4. Ouvrir le tableau de bord (terminal 2, en grand)

```bash
cd ~/bsms-monitoring && grafatui --grafana-json bsms-grafana.json \
  --prometheus-url http://127.0.0.1:9090 --range 30m --scrape-interval 5s --theme tokyo-night
```

| Rangée | Panneaux |
|---|---|
| Chiffres | Envoyés, Échecs, En file, DLQ, Reçus |
| Téléphone | jauges Batterie et Signal, courbe de l'état de l'expéditeur |
| Activité | SMS terminés par minute, par état |
| File | File et DLQ, SMS reçus par minute |

| Touche | Action |
|---|---|
| `+` / `-` | élargir ou réduire la période |
| `[` / `]` | remonter ou avancer dans le temps |
| `0` | revenir au direct |
| `v` | lire les valeurs point par point |
| `f` | plein écran sur un panneau |
| `e` | exporter la vue en SVG |
| `q` | quitter |

Autres thèmes : `dracula`, `catppuccin`, `gruvbox`…

### Connecter grafatui

grafatui ne lit pas `/metrics` de bsms : il interroge **l'API de Prometheus**, avec
l'adresse donnée par `--prometheus-url` (`http://localhost:9090` par défaut).

**Pour ne plus retaper la commande**, mets les réglages dans
`~/.config/grafatui/grafatui.toml`, le fichier lu par défaut :

```toml
prometheus_url = "http://127.0.0.1:9090"
grafana_json = "~/bsms-monitoring/bsms-grafana.json"
time_range = "30m"
scrape_interval = "5s"
theme = "tokyo-night"
```

Il suffit alors de lancer `grafatui`. Les options de la ligne de commande passent avant
le fichier ; avec VictoriaMetrics, mets `http://127.0.0.1:8428`.

**Prometheus sur une autre machine** : grafatui ne sait envoyer ni identifiant et mot
de passe, ni jeton. Deux façons de s'y connecter :

- **tunnel SSH**, le plus simple : Prometheus reste en écoute locale sur le serveur,
  et grafatui le voit comme s'il tournait sur ta machine.

  ```bash
  ssh -N -L 9090:127.0.0.1:9090 moi@serveur   # laisser tourner
  grafatui --prometheus-url http://127.0.0.1:9090 --grafana-json bsms-grafana.json
  ```

- **HTTPS avec certificats**, si Prometheus est déjà exposé en TLS : `--ca-cert` pour
  une autorité privée, `--client-cert` et `--client-key` pour le TLS mutuel (ou la
  section `[tls]` du fichier de config). Voir la
  [configuration de grafatui](https://fedexist.github.io/grafatui/configuration.html).

### 5. Voir bouger les courbes

Envoie un SMS : il apparaît dans « SMS terminés par minute » quelques secondes plus tard.
Pour tester sans téléphone, `bsms demo` génère du trafic fictif.

### Explorer dans le navigateur

Prometheus a sa propre interface, par exemple pour les envois par état sur une heure :
<http://127.0.0.1:9090/query>, requête
`sum by (bsms_sms_state) (increase(bsms_sms_finished_total[1h]))`.

## Alertes

Prometheus évalue lui-même les règles. Pour recevoir les alertes (courriel, ntfy…), il
faut en plus [Alertmanager](https://prometheus.io/docs/alerting/latest/alertmanager/).
Sans lui, les alertes s'affichent sur <http://127.0.0.1:9090/alerts>.

```bash
cat > alerts.yml <<'EOF'
groups:
  - name: bsms
    rules:
      - alert: TelephoneInjoignable
        expr: bsms_sender_retry_in_seconds > 0
        for: 10m
      - alert: SmsEnEchec
        expr: increase(bsms_sms_finished_total{bsms_sms_state!="sent"}[1h]) > 0
      - alert: FileEngorgee
        expr: sum(bsms_sms_queued) > 50
        for: 15m
      - alert: PasDeSauvegarde
        expr: time() - bsms_backup_last_timestamp_seconds > 86400
      - alert: RotationEnPanne
        expr: bsms_backup_keep > 0 and bsms_backup_files > bsms_backup_keep + 5
      - alert: BaseQuiEnfle
        expr: delta(bsms_db_size_bytes[1h]) > 100e6
EOF
prometheus-3.17.0.linux-amd64/promtool check rules alerts.yml
```

Puis ajoute en tête de `prometheus.yml` :

```yaml
rule_files: ["alerts.yml"]
```

et relance Prometheus.

## Variante : VictoriaMetrics

[VictoriaMetrics](https://victoriametrics.com/) remplace Prometheus avec un seul
binaire, plus léger en mémoire et en disque ; grafatui l'interroge de la même façon.
Pour une seule cible comme bsms, la différence est négligeable.

```bash
cd ~/bsms-monitoring
curl -sL https://github.com/VictoriaMetrics/VictoriaMetrics/releases/download/v1.159.0/victoria-metrics-linux-amd64-v1.159.0.tar.gz | tar xz
./victoria-metrics-prod -httpListenAddr=127.0.0.1:8428 -storageDataPath=./vm-data \
  -promscrape.config=prometheus.yml -retentionPeriod=7d
```

- Sans `-httpListenAddr=127.0.0.1:8428`, VictoriaMetrics écoute sur toutes les
  interfaces.
- Les dernières valeurs arrivent avec environ 30 s de retard.
- Cibles : <http://127.0.0.1:8428/targets>. Interface : <http://127.0.0.1:8428/vmui>.
- Tableau de bord : même commande grafatui avec `--prometheus-url http://127.0.0.1:8428`.
- Les alertes demandent `vmalert` en plus.

## Avec Grafana

Si tu as déjà un Grafana branché sur Prometheus ou VictoriaMetrics, importe
`bsms-grafana.json` (*Dashboards → New → Import*), puis choisis ta source de données
Prometheus.

## Sans rien installer

```bash
watch -n1 -d "curl -s localhost:8080/metrics | grep -v '^#'"
```

`-d` surligne ce qui change à chaque seconde. Pour vérifier le format, avec `promtool`
fourni avec Prometheus :

```bash
curl -s localhost:8080/metrics | prometheus-3.17.0.linux-amd64/promtool check metrics
```

## Dépannage

| Symptôme | Cause probable |
|---|---|
| Cible `bsms` **DOWN** | `bsms serve` n'est pas lancé, ou écoute sur un autre port (`--port`) : adapte `targets` |
| Batterie ou Signal vides | aucun relevé du téléphone encore lu : ces mesures n'existent qu'après une connexion |
| Courbes vides avec VictoriaMetrics | attendre 30 s : les nouvelles valeurs arrivent avec ce décalage |
| grafatui refuse le fichier | vérifier avec `grafatui --grafana-json bsms-grafana.json --prometheus-url http://127.0.0.1:9090 --validate --strict` |
