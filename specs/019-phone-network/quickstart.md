# Quickstart: validation de l'état réseau

## Automatique (sans Bluetooth)

```bash
task lint test build
go test -run 'Network|AT|Audio|About|Setup|Events' .
```

Couvre : dialogue AT (transcriptions fictives, appel en cours, `ERROR`, délai), détection de
changement (R6/R7), migration 7, lignes `about` (réseau, audio, variantes), condition `setup` et
écriture WirePlumber dans un `HOME` temporaire, mode démo.

## Manuel (vrai téléphone, aucun SMS envoyé)

1. **Avant libération** : `bin/bsms about` → ligne audio `PipeWire … · WirePlumber …` ; lancer
   `bin/bsms serve` → un seul `network_unavailable` (`reserved`) dans `bin/bsms events`.
2. **Libération** : `bin/bsms setup` → condition réseau en avertissement, proposition, « o » →
   fichier écrit, téléphone reconnecté, ✓ réseau.
3. **Relevé** : `bin/bsms serve` → `network_state` ; `bin/bsms about` → ligne réseau avec âge.
4. **Connexion gardée** : pendant 30 min de `serve`, lire de la musique du téléphone vers le
   poste : aucune coupure, téléphone jamais déconnecté (SC-004b).
5. **Appels** : avec `serve` lancé, passer puis recevoir un appel : le son reste sur le téléphone
   (SC-004).
6. **Perte de réseau** : mode avion quelques minutes → `network_lost` puis `network_back`.
7. **Retour arrière** : supprimer le fichier indiqué, `systemctl --user restart wireplumber` →
   `about` : mains-libres réservé ; `serve` : `network_unavailable` une fois.
8. **Sans bureau** : refaire 3 depuis une session SSH.
