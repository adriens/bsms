# Implementation Plan: État réseau du téléphone

**Branch**: `019-phone-network` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

## Summary

`bsms serve` relève toutes les 5 minutes l'état du téléphone retenu (service, signal 0-5,
itinérance, opérateur, batterie) par une connexion mains-libres brève : profil HFP HF enregistré
auprès de BlueZ le temps du relevé, dialogue AT sans liaison de service ni audio, fermeture
(research R1-R2). Les changements notables deviennent six nouveaux événements du journal, qui
portent l'état dans une nouvelle colonne `network` (migration 7, R5-R7). `bsms about` affiche une
ligne « réseau » (dernier état, âge) et une ligne « audio » (PipeWire/WirePlumber/PulseAudio et
versions, profil mains-libres libre ou réservé) (R9). `bsms setup` ajoute une condition
facultative « réseau » et propose, avec confirmation, de libérer le profil mains-libres réservé
par WirePlumber (configuration utilisateur réversible, R10).

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`), `CGO_ENABLED=0`

**Primary Dependencies**: existantes uniquement : godbus/dbus v5 (export `Profile1`,
`dbus.UnixFD`), modernc SQLite (base existante), cobra, fang, lipgloss v2, bibliothèque standard
(`os`, `bufio` pour le dialogue AT). Ajout (FR-020) : `github.com/nyaruka/phonenumbers`, voir
Complexity Tracking.

**Storage**: base SQLite existante ; migration 7 : colonne `event.network` (JSON). Réglages
`network.*` dans la table `setting`. Fichier utilisateur WirePlumber écrit seulement par
`bsms setup` après confirmation.

**Testing**: `go test` ; interface optionnelle `netReader` simulée ; dialogue AT testé sur des
transcriptions ; `probes` pour `/proc`, `HOME` et `systemctl` (R12). Aucun téléphone contacté.

**Target Platform**: Linux (amd64, arm64, armv7), BlueZ 5 ; tout bureau ou aucun ; PipeWire ≥ 1
avec WirePlumber ≥ 0.5 pour la libération automatique, consigne sinon.

**Project Type**: CLI Go, un seul paquet `main` à la racine.

**Performance Goals**: relevé ≤ 10 s ; `about` toujours < 1 s (SC-003) ; quelques dizaines
d'événements d'état par jour au plus (SC-002).

**Constraints**:
- jamais d'audio, de SLC, d'action sur un appel ; état d'appel jamais conservé (R2) ;
- le téléphone n'est jamais déconnecté par un relevé (FR-003b) ;
- aucune donnée personnelle dans le journal, l'API ou les sorties (SC-005) ;
- configuration audio modifiée seulement par `setup`, après « o » (FR-011b).

**Scale/Scope**: `network.go` (NetworkState, détection de changement, `networkLoop`, rendu),
`network_at.go` (dialogue AT), `network_bluez.go` (Profile1, RegisterProfile, ConnectProfile),
`audio.go` (pile audio pour `about`, configuration WirePlumber pour `setup`), tests associés ;
modifications de `journal.go`, `store.go`, `queue.go` (event), `serve.go`, `api.go`,
`openapi.json`, `about_snapshot.go`, `about_render.go`, `setup.go`, `contacts.go` /
`contacts_cli.go` (réglages), `demo_phone.go`, `events_cli.go`, README.

## Constitution Check

| Principe | Vérification | État |
|---|---|---|
| I. Local et Bluetooth uniquement | HFP via BlueZ/D-Bus ; aucun port nouveau ; `/health` existant | ✓ |
| II. Données personnelles | ni numéro, ni nom/adresse du téléphone, ni état d'appel ; opérateur non personnel ; données fictives dans les tests | ✓ |
| III. Envoi sûr | aucun envoi ; relevé repoussé pendant un envoi | ✓ |
| IV. Tests sans effet réel | `netReader` simulé, transcriptions AT fictives, `HOME` temporaire ; validation réelle manuelle (quickstart) | ✓ |
| V. CLI simple et stable | sorties et codes inchangés ; messages français avec consigne ; une dépendance nouvelle, justifiée (Complexity Tracking) | ✓ |
| VI. Envoi dès que possible | le relevé cède la place aux envois (`yield`) | ✓ |
| Contraintes techniques | schéma modifié par migration versionnée 7, sans perte | ✓ |
| Qualité | cycle Spec Kit, gofmt/vet/test, README dans le même changement | ✓ |

Réévaluation après conception : aucun écart.

## Project Structure

### Documentation (this feature)

```text
specs/019-phone-network/
├── spec.md
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/cli.md
├── contracts/api.md
├── checklists/requirements.md
└── tasks.md            # /speckit-tasks
```

### Source Code (repository root)

```text
network.go          # NetworkState, netReader, règles R6/R7, networkLoop, health
network_at.go       # dialogue AT sur io.ReadWriter (R2)
network_bluez.go    # dbusPhone.readNetwork : Profile1, RegisterProfile, ConnectProfile (R1, R3)
audio.go            # pile audio (about) et libération WirePlumber (setup) (R9, R10)
network_test.go, network_at_test.go, audio_test.go
journal.go / queue.go / store.go   # 6 événements, champ network, migration 7
serve.go / api.go / openapi.json   # boucle, /health, schémas
about_snapshot.go / about_render.go # lignes réseau et audio
setup.go            # condition network (warn) et proposition de libération
contacts.go / contacts_cli.go      # réglages network.*
demo_phone.go / demo_traffic.go    # état fictif
README.md
```

**Structure Decision**: paquet `main` unique ; la partie D-Bus/HFP est isolée derrière
`netReader` comme `btSetup` en 018, pour tester toute la logique sans Bluetooth.

## Complexity Tracking

| Écart | Pourquoi | Alternative écartée |
|---|---|---|
| Dépendance `github.com/nyaruka/phonenumbers` (MIT, Go pur, compatible `CGO_ENABLED=0`, portage de libphonenumber de Google) | FR-020 : afficher le numéro au format de son pays (`+687 00.00.42`, `+33 6 39 98 00 42`, `+1 415-555-0123`) et trouver son pays ISO, y compris pour les indicatifs partagés (+1 Canada/États-Unis, +7, +44) ; elle donne aussi l'indicatif d'un pays pour `setup` (FR-019). Coût : binaire +5 Mo (30,3 → 35,3 Mo). | Table écrite à la main (~15 pays, groupes de 2 sinon) : formats approximatifs, à maintenir, indicatifs partagés devinés. |
