# Contract: CLI et journal

## `bsms config set inbox.live_window <durée>`

- Accepté : `0`, ou une durée de `1h` à `365d` (`24h`, `36h`, `3d`…). Défaut (non réglé) : 24h.
- Refusé : code 2, « fenêtre de déclenchement invalide : "<valeur>" (de 1h à 365d, ex. 24h, 3d ; 0 = toujours) ».
- `config get`/`unset`, complétion et aide de `config` comme les autres `inbox.*`.

## `bsms about`

- JSON : `inbox.live_window` (valeur telle que réglée, ex. `"3d"` ou `"0"`) présent seulement
  si la réception est active et le réglage posé (absent = défaut 24h).
- Humain : « fenêtre de déclenchement <valeur> » (ou « déclenchement toujours » pour 0) ajouté
  à la ligne des SMS reçus dans ce cas.

## Journal

- Nouvel événement `inbox_late` (voir data-model.md), dans `events`, `events --follow`,
  `--name inbox_*`, `/events`, l'enum d'`openapi.json`.
- `sms_received` n'est plus émis pour un SMS en retard.
