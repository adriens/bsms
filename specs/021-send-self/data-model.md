# Data Model: Envoi à soi-même

Aucune nouvelle donnée ni migration.

- **Réglage `phone.number`** (table `setting`, existant) : lu par `bsms send` pour la forme
  courte ; jamais écrit par cette fonctionnalité.
- **Arguments de `send` réécrits** (en mémoire) : `[texte]` → `[phone.number, texte]`, drapeau
  `self` pour la ligne d'annonce.
- **`setupReport.numberSet`** (en mémoire, hors JSON) : `phone.number` réglé à la fin de setup.
