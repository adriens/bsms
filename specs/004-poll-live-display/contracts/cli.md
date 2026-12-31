# Contract: `bsms queue poll` (affichage)

## Option

`--plain` : journal brut même dans un terminal (sortie de la v0.3.2).

## Mode choisi

| Condition | stderr | stdout |
|-----------|--------|--------|
| `--json` | rien de neuf (inchangé) | objet résumé / JSON Lines (inchangé) |
| `--plain`, `TERM=dumb` ou stderr hors terminal | inchangé (`--watch` : une ligne par événement ; `--verbose` : étapes) | inchangé (une passe : `file default : …`) |
| sinon (animé) | ligne animée + lignes d'événements | récapitulatif : tableau si stdout est un terminal, sinon la ligne actuelle |

## Ligne animée (stderr, une ligne, redessinée)

```text
⠹ connexion au téléphone…  0,8 s
⠼ envoi #12 (urgent)  2/5  3,1 s
⠧ en attente de SMS  depuis 1 min 12 s
⠏ téléphone injoignable, nouvel essai dans 8 s
```

## Lignes d'événements (stderr, définitives)

```text
11:52:03  ✓ envoyé  #12 urgent
11:52:05  ✗ rejeté  #13 low  refusé par le téléphone
11:52:09  ⚠ connexion impossible  #14 low  téléphone injoignable (délai dépassé)  nouvel essai dans 4s
11:52:13  ↻ téléphone de retour
```

## Récapitulatif (stdout, terminal)

```text
╭──────────────────┬────────╮
│ RÉSULTAT         │ NOMBRE │
├──────────────────┼────────┤
│ envoyés          │ 4      │
│ rejetés          │ 1      │
│ résultat inconnu │ 0      │
│ expirés          │ 0      │
│ en attente       │ 0      │
╰──────────────────┴────────╯
file default traitée en 6,2 s
```

Jamais de numéro, d'alias, de nom ni de texte de SMS. Codes de sortie inchangés.
