# Contrat console et tableau de bord web : journal d'événements (015)

## Console — onglet 7 « journal » (FR-012a)

- Accès : touche `7`, commandes `:events` et `:journal`. Lecture seule : aucune action ne
  modifie le journal.
- Colonnes : date (heure seule si aujourd'hui), niveau (couleur existante), origine, icône +
  libellé, SMS concerné (`#id` ou `reçu #id`), nombre ou cause. Les 200 derniers événements, plus
  récents en tête ; barre d'état : « n événements (200 affichés) ».
- Mise à jour : sur le rafraîchissement existant (`tuiTick` 500 ms, `PRAGMA data_version`) et
  après chaque action de la console : un événement consigné par un autre processus apparaît en
  moins de 2 s.
- `/` : filtre sur nom, libellé, origine, niveau ou n° de SMS (même comportement que les autres
  onglets) ; `Échap` l'efface.
- `Entrée` sur un événement lié à un SMS envoyé : ouvre l'onglet où se trouve ce SMS (file,
  historique ou DLQ selon son état actuel) curseur sur lui ; lié à un SMS reçu : onglet
  « Reçus ». SMS effacé depuis : message « #12 n'existe plus » dans la barre d'état.
- Aide (`?`) : ligne « 7 journal » ajoutée ; mêmes libellés, niveaux et icônes que partout.
- Actions de la console (annuler, priorité, rejouer, effacer, désinscription) : consignées avec
  l'origine `console`.

## Tableau de bord web — fil d'activité

- Le fil lit les 50 derniers événements de la table à chaque rafraîchissement (htmx, 2 s) ;
  il ne dépend plus d'une mémoire de `serve` : après redémarrage, il montre les mêmes
  événements, sans doublon (FR-008).
- Chaque ligne : heure, icône, libellé, SMS, cause — comme aujourd'hui ; l'origine est ajoutée en
  petit quand elle n'est pas `serve` (« cli », « console », « api », « démo », « reprise »).
- Pages masquées (`--mask`) : inchangé (les causes passent déjà par `scrubNumbers`).

## API — origine `api`

`POST /messages` (et `/message`) consigne `enqueued` par SMS ; `DELETE /messages/{id}` consigne
`cancelled` par SMS annulé ; origine `api`.
