# Contrat console et web : SMS reçus (013)

## Console (`bsms console`)

- Nouvel onglet **6 « Reçus »** (après groupes) ; titre avec compteur de non-lus :
  `6 reçus (2)`. Aussi `:reçus` / `:inbox`.
- Liste : plus récent en haut ; colonnes ID, reçu, expéditeur (alias — nom, ou numéro, ou nom
  alphanumérique, « ambigu »), début du texte ; `●` non lu, `⚑` demande de désinscription.
- `/` filtre par expéditeur (alias, nom, numéro) comme les autres onglets.
- `entrée` ouvre le détail (texte complet, expéditeur, identifiant client, date, état STOP) et
  marque lu. `esc` revient.
- Rafraîchissement par le tic existant : un SMS relevé par `serve` apparaît sans relancer.
- Mode masqué (014) : expéditeur et texte masqués comme dans la file.
- Lecture seule : aucune action d'écriture dans cet onglet (`inbox stop` reste en CLI).

## Tableau de bord web

- Carte **« SMS reçus 24 h »** : nombre de SMS reçus (`received_at`) sur les dernières 24 h et
  écart à la période précédente, même style que les cartes existantes.
- Aucun expéditeur ni texte de SMS reçu sur les pages web (FR-012b) — testé.
- Réception désactivée : la carte affiche « réception désactivée » au lieu du nombre.
