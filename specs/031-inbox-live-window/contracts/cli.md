# Contract: CLI et journal

## `bsms config set inbox.live_window <durée>`

- Accepté : `0`, ou une durée de `1h` à `365d` (`24h`, `36h`, `3d`…). Défaut (non réglé) : 24h.
- Refusé : code 2, « fenêtre de déclenchement invalide : "<valeur>" (de 1h à 365d, ex. 24h, 3d ; 0 = toujours) ».
- `config get`/`unset`, complétion et aide de `config` comme les autres `inbox.*`.

## `bsms about`

- JSON : `inbox.live_window` (chaîne, ex. `"72h0m0s"` ou `"0s"`) présent seulement si réglé
  et différent du défaut.
- Humain : « fenêtre <durée> » ajouté à la ligne « reçus » dans ce cas.

## Journal

- Nouvel événement `inbox_late` (voir data-model.md), dans `events`, `events --follow`,
  `--name inbox_*`, `/events`, l'enum d'`openapi.json`.
- `sms_received` n'est plus émis pour un SMS en retard.
