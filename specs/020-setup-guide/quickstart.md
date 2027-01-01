# Quickstart: Setup guidé jusqu'au bout

Validation manuelle (constitution IV : l'envoi réel est accepté par l'utilisateur lui-même).

## Prérequis

- Téléphone appairé et accès aux messages autorisé (`bsms check` réussi).
- `task build` → `bin/bsms`.

## 1. Numéro proposé et enregistré

```sh
bsms config get phone.number        # noter la valeur, puis la vider :
bsms config unset phone.number
bin/bsms setup                      # Entrée à « Numéro de ce téléphone : … Le garder ? [O/n] »
bsms config get phone.number        # le numéro est enregistré
bsms about                          # la ligne numéro montre le numéro masqué
```

## 2. Saisie manuelle et passage

Avec un téléphone qui ne donne pas son numéro (ou « n » à la proposition) : taper un numéro
invalide (message, la question revient), puis Entrée vide → ligne `! Numéro du téléphone : non
réglé`. Relancer setup : la question revient.

## 3. SMS de test

`bin/bsms setup`, numéro réglé : Entrée à « Envoyer un SMS de test à … ? [O/n] » → `✓ SMS de test
accepté par le téléphone` puis `✓ Réception du SMS de test (N s)` en moins de 90 s. Le SMS reste
non lu sur le téléphone. Avec `bsms config set inbox.enabled false`, la réception est tout de
même vérifiée et le réglage reste `false`.

## 4. Animations et sorties non interactives

- Terminal : chaque étape d'attente montre l'indicateur animé, effacé à la fin de l'étape.
- `bin/bsms setup | cat` et `bin/bsms setup --json < /dev/null` : aucune question, aucun SMS,
  aucune séquence `\r` ni `\x1b[` dans la sortie (`bin/bsms setup 2>&1 | cat -v`).

## 5. Tests automatiques

```sh
go test -p 1 -count=1 -run 'Setup|Live' .
task lint
```
