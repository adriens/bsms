# Quickstart: valider `bsms setup`

## Automatique (sans Bluetooth)

```bash
task lint test          # go vet, gofmt, go test
go test -run 'Setup' -v .
```

Les tests couvrent, avec un faux Bluetooth : chaque condition manquante et sa consigne, l'allumage,
la recherche (liste, filtre téléphone, numéro tapé pendant la recherche, aucune trouvaille puis
relance), la confirmation du code (oui, non, Ctrl+C), l'annulation d'appairage, la confiance, la
connexion non bloquante, la suppression confirmée, le test d'accès avec réessai, le mode sans
terminal et `--json`, la démo refusée, l'absence de noms voisins dans `--verbose`, la présence ou
non de `bsms-serve`, avec et sans agent préexistant.

## Manuel (vrai téléphone, lecture seule côté messages)

Prérequis : `task build`, un téléphone Android, aucun SMS envoyé à aucun moment.

1. **Installation déjà faite** : `bin/bsms setup` → toutes les lignes ✓ en moins de 15 s, sans
   recherche (SC-003).
2. **Sans terminal** : `bin/bsms setup </dev/null; echo $?` → rapport, code 0 ; `--json` valide.
3. **Nouvel appairage** (accepter de réappairer son téléphone) :
   - Supprimer l'appairage depuis le téléphone et le PC (ou via l'assistant, étape `map`).
   - `bin/bsms setup` → « appairer un nouveau téléphone », rendre le téléphone visible, taper son
     numéro dès qu'il apparaît, vérifier que le code du terminal est celui du téléphone, « o ».
   - Sous KDE (ou autre bureau) : aucune fenêtre de bureau ne s'ouvre pendant l'appairage ; après
     l'assistant, appairer un autre appareil depuis le bureau fonctionne toujours (agent rendu).
   - Accepter la demande d'accès aux messages sur le téléphone → ✓ accès, succès.
4. **Ctrl+C pendant la recherche** : `bluetoothctl show` → `Discovering: no`.
5. **Adaptateur éteint** : `bluetoothctl power off`, puis `bin/bsms setup` → allumé automatiquement.
6. **Confidentialité** : `bin/bsms setup --verbose 2>trace.txt` pendant une recherche, puis
   vérifier que `trace.txt` ne contient aucun nom ni adresse d'appareil voisin.
7. **Sans bureau** : refaire 1 depuis une session SSH (aucun bureau) → même résultat.
