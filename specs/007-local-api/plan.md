# Implementation Plan: API locale d'envoi de SMS (`bsms serve`)

**Branch**: `007-local-api` | **Date**: 2026-12-31 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/007-local-api/spec.md`

## Summary

Nouvelle commande `bsms serve` : un seul processus qui expose une API HTTP sur la boucle locale
(127.0.0.1 et ::1, port 8080 par défaut) et traite la file en continu avec la boucle existante
`pass.watch`. L'API reprend le contrat de « SMS Gateway for Android » (`POST /messages`,
`GET /messages/{id}`, `GET /messages`, `DELETE /messages/{id}`, `GET /health`, alias `/message`),
avec authentification Basic, et accepte en plus alias et groupes du carnet. Un message API est
une ligne `api_message` qui regroupe un SMS de la file par numéro (migration 3).

La validation des destinataires et du texte est extraite de `send` pour être partagée (principe
III). Une requête acceptée est commitée en base, puis réveille la boucle (canal interne). Quand
`serve` tourne, `send --queue` le détecte (verrou `serve.lock` + fichier d'état), le réveille par
dépose ses SMS (pris en moins de 0,5 s par le sondage de `serve`) et suit l'état de ses propres SMS jusqu'à `--timeout`, sans HTTP (décision B).
`serve --no-poll` expose l'API sans envoyer. OpenAPI 3.1 écrit à la main et Swagger UI
(fichiers statiques épinglés) sont embarqués dans le binaire et servis hors ligne.

Aucune nouvelle dépendance Go : `net/http` (routage par motifs), `crypto/rand`,
`crypto/subtle`, `embed`.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`)

**Primary Dependencies**: existantes (cobra, fang, lipgloss v2, `modernc.org/sqlite`) ;
bibliothèque standard pour HTTP ; Swagger UI (`swagger-ui-dist` 5.x, Apache-2.0) embarqué comme
fichiers statiques, pas comme module Go (R10)

**Storage**: SQLite existant ; migration 3 : table `api_message`, colonne `sms.message_id` ;
identifiants de l'API dans la table `setting` (R4)

**Testing**: `go test` ; `httptest` sur le `http.Handler` de l'API (sans port réel), bases
temporaires, `fakePhone`, verrous et fichier d'état dans des dossiers temporaires ; un test
démarre `serve` sur un port éphémère de 127.0.0.1 pour vérifier l'écoute (R1) ; client Go
officiel testé manuellement (quickstart)

**Target Platform**: Linux (BlueZ, obexd)

**Project Type**: CLI mono-binaire avec un mode démon

**Performance Goals**: requête de création < 100 ms hors attente du téléphone ; SMS accepté
par le téléphone < 10 s après la requête (SC-001) ; CLI réveille `serve` en < 1 s

**Constraints**: `CGO_ENABLED=0` ; écoute boucle locale uniquement (principe I) ; aucun
numéro, alias, nom ou texte dans les journaux (principe II) ; codes de sortie stables ; corps
de requête ≤ 64 Kio ; messages d'erreur en français

**Scale/Scope**: ~900 lignes de Go + tests, `openapi.json`, ~1,5 Mo d'actifs Swagger UI, README

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth (v1.2.0) | port ouvert uniquement par `bsms serve`, lancé explicitement, sur 127.0.0.1 et ::1, sans option d'adresse ; authentification exigée ; en-tête `Host` vérifié contre le DNS rebinding (R3) ; aucune autre commande n'ouvre de port ni ne démarre `serve` | ✅ |
| II. Données protégées | identifiants dans la base 0600 ; journal de `serve` : événements de la file (sans numéro ni texte) et requêtes (méthode, motif de route, statut, durée) ; mot de passe masqué dans `config list` | ✅ |
| III. Envoi sûr (NN) | validation partagée avec `send` (R12) ; requête refusée en entier si un destinataire est invalide ; `id` client → 409, jamais de double mise en file (R5) ; un seul envoyeur (verrou de transfert + `claimNext`) ; « accepté par le téléphone » → `Processed`, jamais `Sent`/`Delivered` ; résultat inconnu → `Processed` + `error` « ne pas renvoyer » (R8) | ✅ |
| IV. Tests sans effet réel (NN) | `httptest`, `fakePhone`, bases et dossiers temporaires ; démo réelle manuelle avec accord | ✅ |
| V. CLI simple et stable | une commande `serve` (`--port`, `--no-poll`) ; `send` inchangé en surface ; codes 0/1/2 pour `serve` ; aucune dépendance Go ; actifs Swagger UI justifiés (R10) | ✅ |
| VI. Envoi dès que possible | `serve` envoie par défaut, réveillé à chaque message (API ou CLI) ; `--no-poll` explicite, signalé au démarrage et dans `/health` | ✅ |
| Qualité | `gofmt`, `go vet`, `go test` ; migration versionnée sans perte ; README dans le même changement | ✅ |

Re-vérification post-design : ✅ inchangé ([data-model.md](./data-model.md),
[contracts/http.md](./contracts/http.md), [contracts/cli.md](./contracts/cli.md)).

## Project Structure

### Documentation (this feature)

```text
specs/007-local-api/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── http.md          # routes, corps, états, erreurs
│   └── cli.md           # bsms serve, send --queue avec serve, réglages api.*
├── checklists/requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
serve.go          # commande serve : écoute 127.0.0.1/::1, serve.lock + état, sondage 500 ms, arrêt propre
serve_test.go     # écoute locale, instance unique, --no-poll, arrêt
api.go            # http.Handler : routes, auth Basic, Host, JSON, correspondance des états
api_test.go       # contrat HTTP via httptest
openapi.json      # OpenAPI 3.1, embarqué
web/docs/         # Swagger UI épinglé (index.html, bundle, css, LICENSE, VERSION), embarqué
assets.go         # go:embed openapi.json et web/docs
store.go          # migration 3, enqueueMessage, getMessage, listMessages, cancelMessage
queue.go          # watch : canal de réveil en plus du sondage de la base
cli.go            # prepareRecipients extrait de send ; send --queue suit serve s'il tourne
contacts.go       # réglages api.user / api.password, masquage
README.md         # section « API locale (bsms serve) », unité systemd, httpie/curl
```

**Structure Decision**: nouveaux fichiers `serve.go` et `api.go` (+ tests) pour isoler la
couche HTTP ; le cœur (file, passe, validation) reste partagé.

## Complexity Tracking

| Écart | Pourquoi | Alternative plus simple rejetée |
|-------|----------|---------------------------------|
| ~1,5 Mo d'actifs Swagger UI dans le binaire | documentation interactive hors ligne demandée (US5, Q2 → A) | `/openapi.json` seul : écarté par l'utilisateur |
