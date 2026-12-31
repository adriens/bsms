# Contrat console et web : mode masqué

## Console (`bsms console`)

| Touche | Mode | Effet |
|--------|------|-------|
| `m` | tous les onglets, hors saisie | bascule le masquage ; re-rendu immédiat |
| `a`, `e`, `x` | onglet contacts, masqué | rien ne s'ouvre ; ligne d'état : « Affichage masqué : appuie sur m pour l'enlever avant de modifier un contact. » |
| `?` | tous | l'aide liste `m  masquer / démasquer` |

- Indicateur « ● masqué » dans l'en-tête tant que le masquage est actif.
- État initial : `--mask` / `BSMS_MASK`.
- Le filtre `/` cherche dans les vraies valeurs ; seuls les résultats affichés sont masqués.
- Les actions sur la file (priorité, annulation, rejeu) restent possibles.

## Web (`bsms serve`, `bsms demo`)

- Réglage fixé au lancement (`--mask` / `BSMS_MASK`), non modifiable depuis le navigateur.
- Badge « masqué » dans l'en-tête de chaque page (`layout.html`).
- Toute donnée de contact affichée sur une page suit [data-model.md](../data-model.md) ;
  causes d'événements filtrées par `scrubNumbers`.
- API (`/api/…`, OpenAPI) : **inchangée et complète**, masquage ou non.
- Ligne de démarrage en mode masqué : « pages web masquées, API complète ».
