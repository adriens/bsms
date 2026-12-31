# Data Model: Mode démo

Aucune migration : la base de démo a exactement le schéma d'une vraie base (migrations 1 à 4).
Les entités ci-dessous sont soit des lignes de cette base, soit des structures en mémoire.

## Base de démo (fichier)

| Élément | Valeur |
|---------|--------|
| Dossier | `~/.config/bsms/demo/` (0700) ; injectable dans les tests (`app.demoDir`) |
| Base | `bsms.db` (+ `-wal`, `-shm`), 0600 |
| Préparation | `bsms.db.new`, renommé en `bsms.db` une fois complet (research R2) |
| Verrou de serve | `bsms.db.serve.lock` (existant, une démo par base) |
| Verrou de transfert | dans le dossier de démo (R4) |

Réglages écrits à la création (table `setting`) :

| name | value | Visible par `bsms config` |
|------|-------|---------------------------|
| `demo` | `1` | non (hors `knownSettings`) |
| `api.user` | `demo` | oui |
| `api.password` | `demo` | oui |

Règles :

- `store.demo` (bool) est chargé à l'ouverture : vrai si et seulement si le réglage `demo` vaut `1`.
- Une base existante sans ce réglage MUST être refusée par `bsms demo`, `bsms demo --reset` et
  `bsms console --demo`.
- Sur une base `demo`, `pass.run` MUST refuser tout téléphone autre que `simPhone` (R3).

Cycle de vie :

```text
absente ──bsms demo──▶ préparée (bsms.db.new) ──renommage──▶ active ◀──bsms demo (réutilisée, complétée)
   ▲                                                            │
   └───────────────────── bsms demo --reset (démo arrêtée) ─────┘
```

## Carnet fictif (lignes `contact`, `contact_group`, `group_member`)

- 30 contacts, clés `demo-01` à `demo-30`, numéros `+687000001` à `+687000030` (plage
  fictive du projet), nom affiché, prénom, nom, identifiant client `CRM-0001` à
  `CRM-0030`, e-mail `prenom.nom@example.nc`, organisation et fonction fictives, langue `fr`.
- 3 contacts avec `sms_opt_out = 1` (date de refus dans les 30 derniers jours).
- 4 groupes : `equipe` (6), `clients` (12), `astreinte` (3), `tous` (30) ; au moins un groupe
  contient un contact ayant refusé les SMS.
- Les contacts et groupes ajoutés ou modifiés par l'utilisateur restent (base permanente).

## Historique fictif (lignes `sms`, `api_message`)

| Champ | Règle |
|-------|-------|
| `enqueued_at` | réparti sur les 7 jours avant la création, courbe horaire et hebdomadaire (R5) |
| `finished_at` | `enqueued_at` + 2 s à 10 min (plus long pour les SMS passés par une coupure) |
| `deadline` | `enqueued_at` + 1 h (45 s pour les expirés) ; toujours > `enqueued_at` |
| `state` | `sent` ≈ 85 %, `rejected` ≈ 6 %, `unknown` ≈ 3 %, `expired` ≈ 4 %, `cancelled` ≈ 2 % |
| `priority` | 0/1/2 ≈ 75/18/7 % |
| `segments`, `encoding` | calculés par `segments.go` sur le texte tiré |
| `alias`, `group_name` | renseignés quand le destinataire est un contact ou un groupe fictif |
| `device` | `02:00:00:00:00:00` pour les SMS passés par le téléphone |
| `attempts` | 1, ou 2–4 pour une partie des SMS ayant connu une coupure |

Volume : 150 à 400 SMS par jour, ≈ 2 000 lignes ; insertion en une transaction (< 1 s).

## Téléphone simulé (`simPhone`, mémoire)

| Champ | Rôle |
|-------|------|
| `rand` | source `math/rand/v2` injectable (graine fixe en test) |
| `delay` | fonction de délai d'envoi (1–3 s ; 0 en test) |
| `outages` | prochaine fenêtre de coupure [début, fin) ; recalculée après chaque fenêtre |
| `now` | horloge injectable |

Comportement de `Send` : accepté ≈ 91 %, `errRefused` ≈ 6 %, `errUnknown` ≈ 3 % ; un envoi pris
dans le début d'une coupure donne `errUnknown` (transfert interrompu). Pendant une coupure, `Open`
échoue (téléphone injoignable) : la passe applique son délai avant nouvel essai.

## Générateur de trafic (`demoTraffic`, mémoire)

| Champ | Rôle |
|-------|------|
| `pace` | `calme` (moyenne 20 s), `normal` (6 s), `charge` (1,5 s) |
| `rand`, `now`, `sleep` | injectables |
| `wake` | réveil de la passe après chaque mise en file |

Chaque tirage produit un message au format de l'API (destinataires, texte, priorité, échéance)
soumis par `apiRecipients` + `enqueueMessage` (R6).

## Démo en cours (`demoRun`, mémoire)

| Champ | Rôle |
|-------|------|
| `dir` | dossier de démo |
| `port` | 8090 par défaut |
| `pace` | rythme |
| `history`, `traffic` | désactivables (`--no-history`, `--no-traffic`) |
| `reset` | remise à zéro avant démarrage |
| `console` | console plein écran à la place du journal |
