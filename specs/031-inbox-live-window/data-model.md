# Data Model: Fenêtre de déclenchement des SMS rattrapés

Aucun changement de schéma.

## Réglage `inbox.live_window` (table `setting`)

| Champ | Règle |
|---|---|
| valeur | vide → 24h ; `0` → désactivé (tout déclenche) ; sinon durée `parseDays` de 1h à 365d |
| lecture | `inboxConfig.LiveWindow` (`time.Duration`, 0 = désactivé) |

## SMS reçu « en retard » (non stocké)

| Champ | Règle |
|---|---|
| late | `LiveWindow > 0 && now − received_at > LiveWindow` au moment de l'enregistrement |

Un SMS en retard est une ligne `inbox` ordinaire (non lue, `stop_request` calculé) ; seule
différence : aucun événement `sms_received`, aucun transfert mesh, aucune ligne `inbox.file`.

## Événement `inbox_late`

| Champ | Valeur |
|---|---|
| event | `inbox_late` ; niveau info ; libellé « SMS anciens rangés » |
| count | nombre de SMS en retard rangés par la relève (≥ 1) |
| cause | fenêtre et âge du plus ancien, ex. « reçus plus de 24h avant la relève ; le plus ancien il y a 3j » |
| jamais | numéro, nom, texte |
