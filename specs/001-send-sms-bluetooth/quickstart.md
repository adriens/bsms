# Quickstart: valider bsms

## Prérequis

- Linux, BlueZ, `bluez-obexd`, Go 1.27, go-task (`task`)
- Pour les scénarios réels : téléphone appairé avec l'accès aux messages autorisé

## Build et tests automatiques

```bash
task            # lint + test + build → bin/bsms
task test       # tests unitaires et CLI (téléphone simulé)
bin/bsms --version
```

## Release (GoReleaser)

```bash
task release:check       # configuration GoReleaser valide
task release:snapshot    # artefacts locaux dans dist/, rien n'est publié
gh api repos/adriens/bsms/immutable-releases   # {"enabled":true,...}
git tag v0.2.0 && git push origin v0.2.0        # le workflow release publie
gh release view v0.2.0 --json isImmutable,assets   # isImmutable: true, 3 archives + checksums
```

Relancer le workflow sur un tag déjà publié doit échouer sans modifier la release.

## Scénarios sans téléphone

| Commande | Attendu |
|---|---|
| `bin/bsms` | aide, code 2 |
| `bin/bsms send 12+34 hi` | `numéro invalide`, code 2 |
| `bin/bsms send +687123456 "hi" --dry-run` | bMessage brut, code 0 (option après les arguments acceptée) |
| `bin/bsms send --dry-run --json +687123456 "$(printf 'x%.0s' {1..200})"` | JSON `segments: 2`, stderr vide (en `--json`, l'avertissement est porté par `segments`) |
| `uptime \| bin/bsms send --dry-run +687123456` | bMessage contenant la sortie d'`uptime`, code 0 |
| `seq 1 500 \| bin/bsms send --dry-run +687123456` | `texte trop long : N SMS (maximum 3)`, code 2 |
| `true \| bin/bsms send --dry-run +687123456` | `texte vide`, code 2 |
| `bin/bsms send --dry-run +687123456` (dans un terminal) | erreur d'usage, code 2, sans attente |
| `bin/bsms send --dry-run -- +687123456 -texte` | texte `-texte` accepté |
| `bin/bsms send --json 12+34 hi` | `{"error":…,"code":2}` sur stdout, code 2 |
| `NO_COLOR=1 bin/bsms --help \| cat -v` | aucune séquence `^[[` |

## Scénarios avec téléphone

| Commande | Attendu |
|---|---|
| `bin/bsms devices` | téléphone listé, état coloré en TTY |
| `bin/bsms check --verbose` | dossiers listés ; étapes + trace D-Bus sur stderr |
| `bin/bsms send +687XXXXXX "hello"` | « accepté par le téléphone », code 0, SMS visible dans « envoyés » |
| `bin/bsms send --timeout 1ms +687XXXXXX "hello"` | code 1 ou 3 selon l'étape atteinte ; si 3, vérifier le téléphone |

Contrats détaillés : [contracts/cli.md](./contracts/cli.md), [contracts/json-output.md](./contracts/json-output.md). Entités : [data-model.md](./data-model.md).
