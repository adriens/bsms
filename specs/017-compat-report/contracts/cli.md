# Contrat CLI : `bsms compat`

```text
bsms compat [--brand MARQUE] [--model MODÈLE] [--android VERSION] [--device ADRESSE] [--json]
```

- Short : « Prépare un retour de compatibilité pré-rempli, sans rien envoyer ».
- Exemples : `bsms compat`, `bsms compat --model "Pixel 8a" --android "Android 15" --json`.
- Options globales :
  - `--device`, `--timeout`, `--verbose` et `--json` s'appliquent ;
  - `--mask` est sans effet, car le rapport ne contient déjà rien de personnel.

## Questions (sortie d'erreur, terminal interactif seulement)

```text
Marque du téléphone : 
Modèle exact (Réglages → À propos) [Galaxy S23] : 
Version d'Android et surcouche (ex. Android 15, One UI 7) : 
```

La question de la marque n'apparaît que si la marque n'est pas déduite.

## Sortie texte (sortie standard), exemple fictif

```text
Retour de compatibilité bsms (rien n'a été envoyé)

  ✓ apparaît dans bsms devices   OK
  ✓ bsms check                   OK (dossiers : inbox, outbox, sent)
  ✓ boîte de réception           lisible (12 messages)

  marque        Samsung (0x0075)
  modèle        Galaxy S23
  android       Android 15, One UI 7
  type          smartphone
  profils       MAP, MAP notifications, PBAP, HFP, A2DP, AVRCP, +3 autres
  batterie      76 %
  bsms          0.21.0
  bluez         5.85
  distribution  Ubuntu 26.04 LTS
  bureau        GNOME

À compléter dans le formulaire : envoi d'un SMS à votre propre numéro
  (bsms send +687XXXXXX "test bsms"), et le nom du réglage « Accès aux messages ».

Ouvrez ce lien pour publier le retour (rien n'est envoyé sans vous) :
https://github.com/adriens/bsms/issues/new?template=compatibilite.yml&…
```

Règles d'affichage :
- Un échec s'affiche `✗ … Échec : <raison>`, suivi d'un conseil si la session est refusée.
- « Non testé » s'affiche `- …`.
- Les lignes de valeur vide sont omises.
- Pas de couleur hors terminal ni avec `NO_COLOR`.

## Sortie JSON (`--json`)

Un unique objet `compatReport`, décrit dans [data-model.md](../data-model.md) :

```json
{"checks":[{"name":"devices","result":"ok"},{"name":"check","result":"ok"},
 {"name":"inbox","result":"ok","count":12}],
 "facts":{"vendor_id":"0x0075","brand":"Samsung","device_type":"smartphone",
 "profiles":["MAP","PBAP"],"folders":["inbox","outbox","sent"],"battery":76,
 "bsms":"0.21.0","bluez":"5.85","distro":"Ubuntu 26.04 LTS","desktop":"GNOME"},
 "answers":{"brand":"Samsung","model":"Galaxy S23","android":"Android 15"},
 "link":"https://github.com/adriens/bsms/issues/new?…"}
```

## Codes de sortie

| Code | Cas |
|---|---|
| 0 | rapport produit, même si des vérifications échouent |
| 1 | mode démo ou base de démo (`errDemoStore`) |
| 2 | erreur d'usage : argument en trop, ou plusieurs téléphones sans `--device` hors terminal |

## Gabarit d'issue

`.github/ISSUE_TEMPLATE/compatibilite.yml` reçoit un champ facultatif, avant `details` :

```yaml
  - type: textarea
    id: rapport
    attributes:
      label: Rapport bsms compat
      description: Rempli par `bsms compat` (ou collez sa sortie)
      render: text
```
