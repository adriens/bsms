# Implementation Plan: Mode masqué (affichage partiel des contacts pour démos et captures)

**Branch**: `014-masked-display` | **Date**: 2027-01-01 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/014-masked-display/spec.md`

## Summary

Une option globale `--mask` (défaut : `$BSMS_MASK`) active un affichage masqué pour les humains :
nom affiché réduit au premier mot + initiales (« Marie D. »), numéro réduit à l'indicatif et aux
deux derniers chiffres (« +687 •••• 12 »), e-mail « m•••@•••.nc », autres champs « ••• »,
adresse Bluetooth « AA:BB:CC:••:••:•• », texte de SMS coupé à 20 caractères. Les règles sont des
fonctions pures dans un nouveau fichier `mask.go`, appelées via un petit type `display` porté par
`app`, la console et le serveur web. Le JSON, l'API, la base, les envois et les journaux ne
changent pas ; un avertissement sur stderr rappelle que `--json` n'est pas masqué. La console
gagne la touche `m` (bascule + indicateur) et bloque les formulaires de contact en mode masqué.
Aucune nouvelle dépendance.

## Technical Context

**Language/Version**: Go 1.27 (module `github.com/adriens/bsms`)

**Primary Dependencies**: existantes (cobra, fang, lipgloss v2, bubbletea v2, `html/template`) ;
aucune nouvelle (table des indicatifs embarquée, R3)

**Storage**: aucun changement (le masquage n'est jamais enregistré)

**Testing**: `go test` : tests table des règles (`mask_test.go`), tests golden « sans masque =
identique » (sorties existantes), tests CLI/console/web en mode masqué sur données fictives,
`httptest` pour vérifier que l'API reste complète ; aucun Bluetooth

**Target Platform**: Linux (BlueZ, obexd)

**Project Type**: CLI mono-binaire avec un mode démon (`serve`) et une console (`console`)

**Performance Goals**: masquage en O(longueur de la valeur) ; bascule console < 1 s (simple
re-rendu)

**Constraints**: `CGO_ENABLED=0` ; sorties inchangées sans `--mask` (FR-015) ; JSON et API
complets (FR-009a) ; journaux inchangés (FR-016) ; messages en français ; découpe sûre des
caractères multi-octets (FR-008)

**Scale/Scope**: ~300 lignes de Go + tests ; README

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principe | Vérification | État |
|----------|--------------|------|
| I. Local et Bluetooth | aucun port ni service ajouté | ✅ |
| II. Données protégées | renforce le principe : moins de données à l'écran ; rien de nouveau journalisé ; tests et exemples fictifs (+6870000xx, `example.nc`) | ✅ |
| III. Envoi sûr (NN) | la confirmation montre toujours nom et numéro, sous forme masquée (FR-014) ; l'alias reste lisible pour identifier le contact ; l'envoi part vers le vrai numéro (SC-004) ; aucune règle de sûreté modifiée | ✅ |
| IV. Tests sans effet réel (NN) | bases temporaires, `fakePhone`, `httptest` | ✅ |
| V. CLI simple et stable | une option globale et une variable d'environnement ; sorties et JSON inchangés sans l'option ; JSON jamais masqué ; valeur invalide de `BSMS_MASK` → code 2 ; aucune dépendance | ✅ |
| VI. Envoi dès que possible | inchangé | ✅ |
| Qualité | README dans le même changement | ✅ |

Re-vérification post-design : ✅ inchangé ([data-model.md](./data-model.md),
[contracts/cli.md](./contracts/cli.md), [contracts/console-web.md](./contracts/console-web.md)).

## Project Structure

### Documentation (this feature)

```text
specs/014-masked-display/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── cli.md
│   └── console-web.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
mask.go            # NOUVEAU : règles pures (maskLabel, maskLastName, maskNumber, maskEmail,
                   # maskMAC, maskText, maskSecret, scrubNumbers) + table des indicatifs ;
                   # type display (masked bool) et ses méthodes, identité sans masque
mask_test.go       # NOUVEAU : tests table des règles et cas limites
output.go          # options.mask ; errorHandler : scrubNumbers sur le texte humain masqué
cli.go             # --mask (défaut $BSMS_MASK, R1) ; avertissements --json/--verbose (R6) ;
                   # app.display ; confirmation d'envoi masquée ; devices, check (MAC)
contacts_cli.go    # contact list/show, group show via display
queue_cli.go       # smsRecipient et preview via display (file, historique, DLQ)
wizard.go          # confirmGroupSend masqué
about.go           # version/about : ligne « affichage masqué » (US4)
tui.go, tui_*.go   # touche m, indicateur, blocage des formulaires a/e/x (R5)
serve.go, web.go,  # serve/demo : display transmis au serveur ; indicateur dans layout.html ;
web/ui/layout.html # causes d'événements filtrées par scrubNumbers ; API inchangée
web/ui/style.css   # style de l'indicateur
demo_cmd.go        # --mask transmis
README.md          # section « Mode masqué (démos, captures) »
*_test.go          # cli_test, contacts_cli_test, queue_test, tui_test, web_test, api_test
```

**Structure Decision**: projet Go à plat existant (package `main`) ; un seul nouveau fichier
source, `mask.go`, qui regroupe toutes les règles pour qu'elles soient testées une fois et
réutilisées partout.

## Complexity Tracking

Aucun écart à justifier.
