# Research: Fenêtre de déclenchement des SMS rattrapés

## R1 — Où décider « en retard »

- **Decision**: dans `fetcher.run`, par SMS, avec l'horloge du store (`st.now()`), avant
  l'enregistrement ; passé à `saveReceived(…, late)`.
- **Rationale**: `fetcher` est le seul chemin de relève (serve, `inbox fetch`, `--watch`,
  démo) ; il lit déjà `inboxConfig` une fois par relève et gère `inbox.file`.
- **Alternatives**: décider dans `insertReceived` en relisant le réglage dans la transaction —
  rejeté : `fetcher` doit aussi savoir (fichier, récapitulatif), donc double lecture.

## R2 — Ce que « silencieux » coupe

- **Decision**: pas de `sms_received` ; `meshRoute` exécute la protection STOP
  (`meshRouteStop`) puis s'arrête ; pas de ligne `inbox.file`. Le drapeau `stop_request` est
  posé comme d'habitude (colonne, pas un déclencheur).
- **Rationale**: spec FR-002/FR-004. Sans `sms_received`, `events --follow`, la console,
  `inbox list --follow` et les logs n'en parlent pas, sans code à toucher chez eux.
- **Alternatives**: garder `sms_received` avec un attribut `late` — rejeté : les scripts qui
  suivent le journal se déclencheraient quand même.

## R3 — Événement récapitulatif

- **Decision**: `inbox_late`, niveau info, libellé « SMS anciens rangés », `count` = nombre,
  `cause` = « reçus plus de 24h avant la relève ; le plus ancien il y a 3j » (durée lisible
  arrondie). Consigné dans le `defer` de `fetcher.run`, à côté de `inbox_file_failed`, même si
  la relève s'arrête en erreur après en avoir rangé.
- **Rationale**: un seul événement par relève (SC-002), aucune donnée personnelle.

## R4 — Format et bornes du réglage

- **Decision**: `parseDays` (accepte `24h`, `3d`, `90m`…) ; vide = 24h ; `0` = désactivé ;
  sinon 1h ≤ d ≤ 365d, sinon usage (code 2) « fenêtre de déclenchement invalide : %q (de 1h à
  365d, ex. 24h, 3d ; 0 = toujours) ».
- **Rationale**: même format que `retention` et `inbox.retention`.

## R5 — Âge négatif et égalité

- **Decision**: `late` seulement si `now − reçu > window` (strict) ; un âge négatif (horloge du
  téléphone en avance) n'est jamais en retard.
