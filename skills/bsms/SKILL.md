---
name: bsms
description: Envoyer et lire des SMS depuis Linux avec la CLI bsms (téléphone appairé en Bluetooth, file d'attente, carnet d'adresses, journal d'événements, Meshtastic). À utiliser quand l'utilisateur veut envoyer un SMS, lire ses SMS reçus, suivre ou annuler un envoi en file, chercher un contact, diagnostiquer bsms, ou répondre à une question sur l'historique (qui, combien, quand) avec Rill ou en SQL, ou partager un secret par SMS (lien PrivateBin éphémère ou à lecture unique).
---

# bsms : SMS depuis Linux

bsms envoie et reçoit des SMS via un téléphone Android appairé en Bluetooth (profil MAP).
Tout envoi passe par une **file d'attente** locale (SQLite). Dépôt : https://github.com/adriens/bsms

## Règles (non négociables)

1. **Jamais d'envoi sans confirmation explicite.** Avant tout `bsms send` (ou `mesh send`),
   montrer le destinataire et le texte exacts, puis attendre le « oui » de l'utilisateur.
   Un envoi à un **groupe** demande une seconde confirmation (nombre de destinataires).
2. **Vérifier d'abord avec `--dry-run`** : `bsms send --dry-run --json <dest> "<texte>"`
   donne le numéro résolu, l'encodage et le nombre de segments, sans rien envoyer.
   Pour un groupe, il liste les destinataires (`recipients`) : les annoncer avant de confirmer.
3. **Vie privée** : ne pas recopier numéros, noms ni textes de SMS dans la réponse sans
   besoin. Pour une capture ou une démo, utiliser `--mask` (affichage texte seulement :
   la sortie `--json` reste complète).
4. **Code de sortie 3 = résultat inconnu : ne jamais relancer l'envoi.** Demander à
   l'utilisateur de vérifier sur le téléphone, sinon le SMS risque de partir deux fois.
5. **Ne jamais contourner** les refus (opt-out) : pas de `--ignore-opt-out` ni de
   `--force` sans demande explicite de l'utilisateur.
6. **Tests et démos** : données fictives uniquement (ex. `+687000001`), ou `bsms demo`
   (aucun téléphone, aucun SMS réel).
7. **Lecture** : `bsms inbox show <id>` marque le SMS comme lu ; ajouter `--keep-unread`
   si l'utilisateur ne l'a pas demandé.

## Toujours utiliser `--json`

Toutes les commandes acceptent `--json` : sortie sur stdout, **erreurs comprises**
(`{"error":"…","code":N}`). Lire le code de sortie :

| Code | Sens |
|---|---|
| 0 | Succès (`send` : accepté par le téléphone, pas forcément livré) |
| 1 | Échec (pas de téléphone, refus, SMS rejeté…) |
| 2 | Erreur d'usage (option, numéro ou texte invalide) |
| 3 | Résultat inconnu : **ne pas relancer**, vérifier sur le téléphone |
| 4 | Encore en attente (téléphone injoignable) : le SMS reste en file et partira plus tard |

## Envoyer

```bash
bsms send --dry-run --json +687000001 "Bonjour"      # vérifier, rien n'est envoyé
bsms send --json +687000001 "Bonjour"                # met en file puis traite la file
bsms send --json rastadidi "Bonjour"                 # alias du carnet
bsms send --json famille "Repas dimanche" --force    # groupe (après double confirmation)
bsms send --json --no-poll rastadidi "Plus tard"     # mise en file seule
bsms send --json --priority urgent --ttl 2h rastadidi "Alerte"
echo "texte" | bsms send --json +687000001 -         # texte depuis stdin
bsms send --json +687000001 -- "-1 °C ce matin"      # texte commençant par -
```

- Destinataire : numéro international (`+687…`, espaces et tirets acceptés), alias de
  contact ou nom de groupe. Sans destinataire : envoi à soi-même (`phone.number`).
- `send` **traite toute la file** (par priorité), pas seulement le nouveau SMS.
- Priorités : `low` (défaut), `high`, `urgent`. Validité : `--ttl` (défaut 24h).
- Réponse : `{"queued":true,"sms":{"id":…,"state":"pending",…}}`, puis l'issue de la passe.

Plusieurs SMS d'un coup, décrits en JSON (un objet ou une liste d'objets) :

```bash
bsms send --input-json sms.json --dry-run --json     # tout valider d'abord, rien n'est envoyé
bsms send --input-json sms.json --json               # puis envoyer (après confirmation)
bsms send --input-json-schema                        # schéma JSON du format
```

- Champs : `text` (obligatoire), `to` (absent : à soi-même), `priority`, `ttl`, `force`,
  `ignoreOptOut` ; tout autre champ est refusé.
- Tout ou rien : une entrée invalide et rien n'est mis en file (code 2) ; `errors` donne
  chaque erreur avec sa position (`sms[3].priority : …`).
- Le `--dry-run` liste les destinataires résolus de chaque entrée (`sms[].recipients`) :
  les annoncer avant de confirmer. Pas de `"force": true` sans double confirmation.

## Partager un secret (PrivateBin)

Un SMS n'est pas chiffré et reste dans les deux téléphones : **jamais de secret en clair
dans un SMS** (mot de passe, code, clé). Envoyer plutôt un lien [PrivateBin](https://privatebin.info/)
éphémère : le texte est chiffré dans le navigateur (AES-256), la clé est dans le lien
(après `#`) et n'atteint jamais le serveur. Qui a le lien peut lire : d'où la lecture
unique (*burn after reading*) ou une courte durée de vie.

**1. Installer la CLI** [`privatebin`](https://github.com/gearnode/privatebin) (Go, si
`command -v privatebin` échoue) : `brew install privatebin-cli`, AUR `privatebin-cli-bin`,
ou le binaire des [releases](https://github.com/gearnode/privatebin/releases). Un paquet
système demande des droits root : l'utilisateur l'installe lui-même.

**2. Choisir l'instance** (une fois). Instance par défaut : https://privatebin.net. Pour une
autre, la choisir avec l'utilisateur dans l'[annuaire](https://privatebin.info/directory/) :
HTTPS imposé, CSP, note Observatory A ou mieux, bonne disponibilité, version récente, pays
de confiance. Son administrateur voit les accès (IP, heure), jamais le contenu.

```bash
privatebin init --host https://privatebin.net   # écrit ~/.config/privatebin/config.json
```

Plusieurs instances : ajouter des entrées `{"name":"…","host":"https://…"}` à la liste
`bin` de ce fichier, puis les choisir avec `privatebin -b <nom> create …`.

**3. Créer le lien : c'est l'utilisateur qui tape le secret.** L'agent ne doit ni le lire
ni le voir passer ; il prépare la commande, l'utilisateur la lance. Saisie masquée, hors
de l'historique du shell :

```bash
read -rs S && printf %s "$S" | privatebin create --burn-after-reading --expire 1day -o json | jq -r .paste_url; unset S
privatebin create --expire 10min -o json --filename secret.txt | jq -r .paste_url   # depuis un fichier
```

- Lecture unique : le premier qui ouvre le lien détruit le paste ; l'instance demande
  confirmation avant de l'afficher (les aperçus de lien ne le détruisent donc pas).
- Durées usuelles : `5min`, `10min`, `1hour`, `1day`, `1week` (selon l'instance ;
  `1day` par défaut). Choisir la plus courte qui convient.
- Mot de passe en plus (facultatif) : l'option `privatebin create --password` le fait
  apparaître dans la liste des processus. Surtout, le transmettre **par un autre canal**
  (appel, de vive voix), **jamais dans le même SMS** ni dans un second SMS.
- privatebin.net impose 60 s entre deux pastes : ne pas boucler en cas d'erreur.

**4. Envoyer le lien** avec les règles habituelles (dry-run, confirmation) :

```bash
bsms send --dry-run --json alice "Lien à usage unique, valable 24 h : <lien>"
bsms send --json alice "Lien à usage unique, valable 24 h : <lien>"
```

Le lien (environ 85 caractères) tient dans un SMS. Comme il contient la clé, ne pas le
recopier ailleurs (réponse, notes, journal) que dans la confirmation d'envoi.

## File d'attente

```bash
bsms queue list --json                      # en attente : {"queue":…,"sms":[…]}
bsms queue history --json --state sent --limit 5
bsms queue cancel <id> --json               # annule un SMS en attente
bsms queue poll --json                      # envoie ce qui peut l'être
```

États : `pending`, `sent`, `rejected`, `unknown`, `expired`, `cancelled`.
Champs utiles d'un SMS : `id`, `number`, `alias`, `group`, `text`, `priority`, `state`,
`attempts`, `last_error`, `enqueued_at`, `deadline`, `finished_at`.

## SMS reçus

```bash
bsms inbox fetch --json                     # relève les nouveaux SMS du téléphone
bsms inbox list --json --unread             # {"sms":[…],"total":N,"unread":N}
bsms inbox list --json --from rastadidi --since 7d
bsms inbox list --follow --json             # une ligne JSON par SMS reçu, en direct, jusqu'à Ctrl-C
bsms inbox show <id> --json --keep-unread
```

Champs d'un SMS reçu : `id`, `received_at`, `from.sender`, `from.number`,
`from.contact.alias`, `text`, `read`, `stop_request` (demande de désinscription).
Si le réglage `inbox.file` est actif (`bsms config get inbox.file`), chaque nouveau SMS reçu y
est aussi ajouté, une ligne JSON de ce format (`tail -F <fichier> | jq`).
Un SMS reçu plus de `inbox.live_window` (24h par défaut, 0 = toujours) avant sa relève est
rangé sans rien déclencher (ni `sms_received`, ni fichier, ni transfert mesh) ; l'événement
`inbox_late` les résume. L'import d'historique est donc silencieux.

Importer tout l'historique du téléphone (reçus et envoyés, vraie date, sans doublon ni
déclenchement) : `bsms import phone --json` (`--since 100d` pour limiter) →
`{"since","received","sent","matched","skipped","stops":[{"number","received_at"}]}`. Les STOP
importés ne sont jamais appliqués : les signaler à l'utilisateur. Code 1 = interrompu, relancer
reprend. Refusé quand `bsms serve` tourne : demander à l'utilisateur de l'arrêter le temps de l'import.
Les relèves lisent aussi les SMS envoyés depuis le téléphone (`sent`, `matched` dans
`inbox fetch --json`) ; `bsms queue history --origin phone|all --json` les liste (`origin`, `taken_at`).

```bash
while bsms inbox fetch --since 365d --json | jq -e .stopped_early >/dev/null; do :; done
```

## Reporting : questions sur l'historique

Pour toute question d'historique ou d'analyse (« à qui ai-je le plus écrit en 2026 ? »,
« combien de SMS par mois ? », « quels avertissements cette semaine ? »), jamais de script
ni de code, et seulement des agrégats (règle 3) :

1. **MCP Rill chargé** (outils `rill-developer`) : `list_metrics_views`, puis
   `get_metrics_view` et `query_metrics_view` (toujours avec un `time_range`). Vues métier :
   `messages` (SMS, envois, latence, segments), `events` (journal), `network` (signal,
   batterie), `mesh`, `contacts` ; leurs `ai_instructions` disent comment les lire.
2. **Sinon** : répondre tout de suite par **une seule requête SQL**, en lecture seule, sur les
   **vues de reporting** (ci-dessous), puis **proposer une fois Rill** (tableaux de bord dans
   le navigateur et MCP pour les questions suivantes en langage naturel). Ne le lancer que si
   l'utilisateur accepte (voir « Rill » en fin de section).

```bash
sqlite3 -readonly "$(bsms about --json | jq -r .database.path)" "<requête>"   # brew install sqlite si absent
```

Heures en UTC (`AAAA-MM-JJ HH:MM:SS`) : `datetime(at_utc, 'localtime')` pour l'heure locale.

| Vue | Une ligne par… | Colonnes utiles |
|---|---|---|
| `fact_message` | SMS reçu (`in`) ou envoyé (`out`) | `at_utc`, `direction`, `correspondent_key`, `state`, `priority`, `segments`, `latency_s`, `origin`, `queue`, `group_name`, `stop_request`, `is_read`, `chars`, `sent_by` (`bsms`/`phone`), `taken_utc`, `imported` |
| `fact_event` | entrée du journal (logs) | `at_utc`, `source`, `name`, `level`, `cause`, `queue`, `channel`, `node` |
| `fact_network` | relevé du téléphone | `at_utc`, `signal`, `battery`, `service`, `roaming`, `operator` |
| `fact_mesh` | paquet Meshtastic | `at_utc`, `direction`, `mode`, `channel`, `node`, `state`, `batch`, `acked` |
| `dim_correspondent` | numéro ou expéditeur | `correspondent_key`, `kind` (`contact`, `alphanumeric`, `short_code`, `unknown`), `name`, `organization`, `groups` |
| `dim_contact`, `dim_group`, `dim_queue` | contact, groupe, file | `opt_out`, `organization`, `language` ; `members`, `opted_out` |
| `dim_mesh_node`, `dim_mesh_channel`, `dim_mesh_trust`, `bridge_mesh_right` | nœud, canal, confiance, droit | |
| `bridge_group` | correspondant dans un groupe | `correspondent_key`, `group_name` |

`out` ne compte que les SMS envoyés **par bsms**, pas ceux tapés sur le téléphone : le dire
dans la réponse.

Questions fréquentes :

```sql
-- À qui ai-je le plus écrit en 2026 ?
SELECT d.name, count(*) AS sms FROM fact_message m JOIN dim_correspondent d USING (correspondent_key)
WHERE m.direction = 'out' AND m.at_utc >= '2026-01-01' AND m.at_utc < '2027-01-01'
GROUP BY m.correspondent_key ORDER BY sms DESC LIMIT 5;
-- Qui m'écrit le plus (30 derniers jours) ?
SELECT coalesce(d.name, d.kind) AS qui, count(*) AS sms FROM fact_message m JOIN dim_correspondent d USING (correspondent_key)
WHERE m.direction = 'in' AND m.at_utc >= datetime('now', '-30 days') GROUP BY m.correspondent_key ORDER BY sms DESC LIMIT 10;
-- Volume par mois et par sens
SELECT strftime('%Y-%m', at_utc, 'localtime') AS mois, direction, count(*) FROM fact_message GROUP BY 1, 2 ORDER BY 1;
-- Jours (0 = dimanche) et heures les plus chargés
SELECT strftime('%w', at_utc, 'localtime') AS jour, strftime('%H', at_utc, 'localtime') AS heure, count(*) AS sms
FROM fact_message GROUP BY 1, 2 ORDER BY sms DESC LIMIT 5;
-- Reçus : contacts, services, inconnus
SELECT d.kind, count(*) AS sms, count(DISTINCT m.correspondent_key) AS correspondants
FROM fact_message m JOIN dim_correspondent d USING (correspondent_key) WHERE direction = 'in' GROUP BY 1;
-- Envois : état, origine, segments facturés, latence
SELECT state, origin, count(*) AS sms, sum(segments) AS segments, round(avg(latency_s), 1) AS latence_s
FROM fact_message WHERE direction = 'out' GROUP BY 1, 2;
-- Taux de réussite des envois terminés
SELECT round(100.0 * sum(state = 'sent') / nullif(sum(state IN ('sent', 'rejected', 'unknown', 'expired')), 0), 1)
FROM fact_message WHERE direction = 'out';
-- Logs : avertissements et erreurs par jour
SELECT date(at_utc, 'localtime') AS jour, level, name, count(*) FROM fact_event WHERE level <> 'info'
GROUP BY 1, 2, 3 ORDER BY 1 DESC LIMIT 20;
-- Réseau : signal et batterie par jour
SELECT date(at_utc, 'localtime') AS jour, min(signal), round(avg(signal), 1), min(battery), sum(NOT service) AS sans_service
FROM fact_network GROUP BY 1 ORDER BY 1 DESC LIMIT 7;
-- Meshtastic : paquets et messages par état
SELECT direction, mode, state, count(*) AS paquets, count(DISTINCT batch) AS messages FROM fact_mesh GROUP BY 1, 2, 3;
-- Groupes : membres et STOP
SELECT group_name, members, opted_out FROM dim_group;
```

Avec DuckDB, lire les vues par `sqlite_scan('<base>', 'fact_message')` :
`ATTACH … (TYPE sqlite)` échoue sur `fact_message` et `fact_mesh`.

### Rill (sur accord de l'utilisateur)

Le projet Rill (tableau de bord « activité », explorations, MCP) est installé avec cette
skill, dans son dossier `rill/` (par ex. `~/.claude/skills/bsms/rill`). Rill n'est pas fourni
avec bsms : `brew install rilldata/tap/rill` s'il manque (`command -v rill`). Lancement :

```bash
R=~/.claude/skills/bsms/rill   # dossier rill/ de cette skill
printf 'bsms_db="%s"\nbsms_tz="%s"\n' "$(bsms about --json | jq -r .database.path)" \
  "$(timedatectl show -p Timezone --value 2>/dev/null || echo UTC)" > "$R/.env"
AWS_EC2_METADATA_DISABLED=true rill start --pull-env=false "$R"   # --no-open pour un agent ; en arrière-plan
```

Sans `AWS_EC2_METADATA_DISABLED=true`, Rill bloque de longues secondes par modèle. Prêt en une
dizaine de secondes sur http://localhost:9009 ; Rill copie les vues dans sa propre base
DuckDB et les relit chaque minute, sans gêner bsms. Son MCP se déclare ainsi :
`{"mcpServers":{"rill-developer":{"type":"http","url":"http://localhost:9009/mcp"}}}` ;
si l'agent ne peut pas le charger dans la session, continuer en SQL.

## Contacts et groupes

```bash
bsms contact list --json [fragment]         # {"contacts":[{"alias","number","name",…}]}
bsms contact show <alias> --json
bsms group list --json
bsms group show <groupe> --json
```

Ne créer ou modifier un contact (`contact add`, `contact edit`) qu'à la demande de l'utilisateur.

## Journal et diagnostic

```bash
bsms events --json --limit 20               # {"events":[{"time","event","source","level",…}]}
bsms events --json --sms <id>               # histoire d'un SMS envoyé
bsms events --json --level warn --since 24h
bsms config get events.file                 # si réglé : le même journal, une ligne JSON par événement
bsms about --json                           # version, système, Bluetooth, téléphone, file, service
bsms devices --json                         # téléphones appairés compatibles
bsms check --json                           # teste l'accès aux messages, sans rien envoyer
bsms network --json                         # relève réseau et batterie maintenant (.network.battery)
```

**Sans `bsms serve`, faire un relevé ponctuel, jamais lancer `serve`.** Une information
que `serve` tient à jour se relève une fois à la demande, et reste ensuite visible
partout (`about`, journal, API) :

| Information | Relevé ponctuel |
|---|---|
| Batterie, signal, opérateur, itinérance | `bsms network --json` |
| Nouveaux SMS reçus | `bsms inbox fetch --json` |
| Envoi de la file en attente | `bsms queue poll --json` |

Sauvegarde de la base (contacts, historique, files, réglages), même pendant `bsms serve` :

```bash
bsms backup --json                          # {"file":"…/bsms-AAAAMMJJ-HHMMSS.db","size":…,"removed":[…]}
```

`bsms serve` la sauvegarde aussi seul, toutes les 3 h par défaut (réglage `backup.schedule`,
en cron, `off` pour couper), et chaque nouvelle version de bsms la copie avant d'y écrire.

En cas de problème : `bsms about`, puis `bsms check`. Si le téléphone n'est pas prêt,
conseiller `bsms setup` (assistant interactif, à lancer par l'utilisateur lui-même).

## Meshtastic

```bash
bsms mesh send --channel <canal> --dry-run "texte"   # découpage, rien en file
bsms mesh send --channel <canal> "texte"             # après confirmation
bsms mesh status --json                              # transfert, réponses, nœud de confiance, plafonds
bsms events --name 'mesh_*' --json                   # accusés, refus, réponses (jamais de texte)
```

Les réponses par SMS depuis l'appli Meshtastic (`mesh trust`, `mesh allow`,
`mesh on --replies`) touchent à la sécurité : l'utilisateur les règle lui-même.
Un SMS commençant par `mesh:stop` les coupe.

## À ne pas faire

- Lancer `bsms setup`, `bsms console` ou `bsms serve` : interactifs ou permanents,
  ils sont pour l'utilisateur.
- Lancer `queue delete`, `queue purge`, `inbox purge`, `config set`, `mesh trust`,
  `mesh allow`, `mesh on` ou `bsms restore <fichier>` sans demande explicite :
  effacement, remplacement de la base, changement de réglage ou de confiance.
- Lire ou afficher `api.password`.
- Mettre un secret en clair dans un SMS, ou le manipuler soi-même : passer par
  PrivateBin, saisi par l'utilisateur.
