# Research: Réception des SMS (013)

Sources : spike MAP sur Galaxy S23 / Android 17 (2027-01-01, lecture seule, aucun contenu affiché),
code obexd (`obexd/client/map.c`, BlueZ master), code existant de bsms.

## R1 — Lister la boîte de réception sans la modifier

- **Decision** : `MessageAccess1.SetFolder("telecom/msg/inbox")` puis `ListMessages("", filtre)`
  avec `PeriodBegin` (point de départ, R5), `Fields` = `timestamp`, `sender-address`, `sender`,
  `type`, `read`, `size`, `MaxCount` 100 et `Offset` pour paginer. Seuls les types `sms-gsm` et
  `sms-cdma` sont gardés (MMS, e-mail ignorés).
- **Rationale** : vérifié sur S23 : le listing ne change jamais l'état lu (3 non-lus restés non
  lus après 6 listings). `PeriodBegin` borne la relève aux messages utiles.
- **Alternatives** : MNS (notifications) — aucun événement reçu en 3 min sur le S23 lors du
  spike : hors périmètre (spec) ; lister sans filtre de date — inutilement long sur une boîte de
  milliers de SMS.

## R2 — Obtenir le texte exact

- **Decision** : `Message1.Get(fichier temporaire, false)` sur chaque message jamais vu, analyse
  du bMessage (texte entre `BEGIN:MSG` et `END:MSG`, CRLF final retiré, UTF-8). Si le message
  était non lu au listing, relire `Read` après le `Get` ; s'il est passé à `true`, le remettre à
  `false` (`Properties.Set Message1.Read`) et compter l'événement dans le journal (sans contenu).
- **Rationale** : vérifié sur S23 : le « sujet » du listing (`SubjectLength` 255) est tronqué ou
  nettoyé pour 10 SMS sur 30 (jusqu'à vide) ; le `Get` donne le texte complet à chaque fois, et
  ne change pas l'état lu (testé avec accord sur un SMS non lu : non lu avant et après). La
  remise à non lu protège FR-002 sur les téléphones qui se comporteraient autrement.
- **Alternatives** : sujet seul (texte faux) ; `Get` sans contrôle (risque FR-002 sur d'autres
  téléphones).

## R3 — Date de réception

- **Decision** : `Timestamp` MAP (`20270101T081945`, heure locale sans fuseau) interprété dans le
  fuseau local de la machine ; stocké en UTC comme les autres dates ; non corrigé (spec).
- **Rationale** : constaté sur S23 ; le téléphone et l'ordinateur partagent normalement le fuseau.
- **Alternatives** : date d'enregistrement seulement — perd l'heure réelle après une coupure.

## R4 — Déduplication et renumérotation (FR-003)

- **Decision** : table `inbox_seen(device, handle, received_at, inbox_id)` : une poignée déjà vue
  n'est jamais retéléchargée. Un message à poignée inconnue est téléchargé, puis son empreinte
  `sha256(expéditeur brut | date | texte)` est cherchée dans `inbox` (index unique) : si elle
  existe (renumérotation, changement de téléphone), seule la poignée est ajoutée à `inbox_seen`.
- **Rationale** : la poignée MAP (S23 : 2^54 + compteur) est stable et unique par téléphone ;
  l'empreinte couvre la renumérotation. Deux SMS identiques du même expéditeur à la même seconde
  seraient confondus : cas jugé négligeable.
- **Alternatives** : empreinte seule — impose un `Get` de chaque message à chaque relève ;
  poignée seule — doublons après renumérotation.

## R5 — Point de départ et conservation

- **Decision** : activer `inbox.enabled` (false → true) écrit le réglage interne `inbox.since`
  (maintenant) ; le désactiver puis le réactiver le déplace (FR-016). `PeriodBegin` =
  max(`inbox.since`, maintenant − `inbox.retention`) ; `inbox fetch --since <durée>` remplace
  `inbox.since` pour cette relève (maintenant − durée), refusé (code 2) si la durée dépasse la
  conservation (sinon les SMS seraient effacés aussitôt). `inbox_seen` est élagué avec la même
  conservation que `inbox` (date de réception), et jamais par `inbox purge` (sinon les SMS
  effacés reviendraient). Conservation 0 = illimitée.
- **Rationale** : la fenêtre de listing et la fenêtre de mémoire des poignées coïncident, donc un
  SMS expiré n'est jamais réimporté.
- **Alternatives** : garder `inbox_seen` pour toujours — croissance sans fin.

## R6 — Ordonnancement dans `serve` (FR-006, SC-003)

- **Decision** : dans `pass.watch`, après chaque passe, si la réception est active, que la file
  est vide et que `inbox.interval` (60 s, de 10 s à 1 h) est écoulé : relève sous le verrou de
  transfert (attente bornée, sinon reportée), dans sa propre session MAP. La relève vérifie entre
  deux `Get` le signal `wake` (SMS mis en file) et s'arrête aussitôt, comme au-delà de 200
  nouveaux messages ou 60 s ; la suite vient à la relève suivante. Échec → journal, nouvel essai
  à l'intervalle suivant (FR-007), aucune influence sur le recul des envois.
- **Rationale** : le verrou existant garantit qu'aucun transfert n'est coupé ; la vérification
  de `wake` borne le retard d'un SMS urgent à un seul `Get` (< 2 s).
- **Alternatives** : goroutine de relève indépendante — concurrence sur la session et le verrou ;
  relève dans la même session que l'envoi — couple les erreurs des deux.

## R7 — Rapprochement du carnet (FR-011)

- **Decision** : à l'enregistrement, l'expéditeur brut est normalisé (`normalizeContactNumber`
  avec `country`) dans une colonne `number` (NULL si non numérique, ex. « INFO »). À l'affichage,
  jointure sur `contact.number` : 0 contact = numéro seul, 1 = alias/nom/identifiant client,
  plusieurs = « ambigu » avec tous les alias. Aucun lien figé (spec).
- **Rationale** : même normalisation que l'envoi ; le carnet modifié se reflète partout.

## R8 — Mots-clés de désinscription (FR-014a)

- **Decision** : normalisation maison : minuscules, accents retirés par une petite table (é è ê
  ë à â ä î ï ô ö ù û ü ç → lettre de base), ponctuation retirée, espaces réduits ; comparaison
  exacte à `stop`, `stop sms`, `arret`, `desabonner`, `unsubscribe`. Résultat stocké
  (`stop_request`) à l'enregistrement.
- **Rationale** : liste fermée de mots français/anglais ; pas besoin de `x/text` (principe V).

## R9 — Conservation des STOP non appliqués (hypothèse de la spec)

- **Decision** : confirmée : la conservation automatique garde un SMS `stop_request` non appliqué
  (`stop_applied_at` NULL) dont le numéro correspond à exactement un contact qui accepte encore
  les SMS ; `inbox purge` l'efface comme les autres (avec confirmation).
- **Rationale** : une demande de désinscription ne doit pas disparaître en silence avant d'être
  traitée ; elle cesse d'être protégée dès qu'elle est appliquée, sans objet ou effacée exprès.

## R10 — Lu / non lu local (FR-004a)

- **Decision** : colonne `read_at` (NULL = non lu) ; posée par `inbox show` (y compris avec
  `--json` : l'utilisateur a demandé le détail) et par l'ouverture du détail dans la console. `inbox list`, l'API et la carte web ne la changent pas. `inbox show --keep-unread`
  laisse non lu. Jamais reportée sur le téléphone.
- **Rationale** : FR-004a ; l'API sert les scripts et ne doit pas « lire » à la place de
  l'utilisateur.

## R11 — Démo (FR-020)

- **Decision** : `simPhone` gagne une boîte de réception en mémoire ; le générateur de trafic y
  dépose toutes les 30 à 90 s un SMS fictif : réponses de contacts du carnet fictif, quelques
  inconnus (+6870000xx), un expéditeur alphanumérique « INFO » et parfois « STOP ». La démo
  active la réception sur sa base et relève comme `serve`. Les SMS de démo portent la mention de
  simulation via la base de démo (même mécanisme que le reste).

## R12 — Erreurs d'accès (FR-019)

- **Decision** : un échec de `SetFolder inbox` ou `ListMessages` donne « lecture des SMS reçus
  impossible : sur le téléphone, autorise l'accès aux messages pour cet ordinateur (Bluetooth →
  appareil → Accès aux messages) ». L'envoi n'est pas touché (sessions distinctes, R6).
