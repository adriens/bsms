# Quickstart : valider `bsms tui`

Prérequis : `go build -o bsms .`, un terminal d'au moins 80×24, base jetable et faux téléphone
(rien ne part). Contrat : [contracts/cli.md](./contracts/cli.md).

```sh
export BSMS_DB=$(mktemp -d)/bsms.db BSMS_DEVICE=00:11:22:33:44:55   # faux téléphone
./bsms contact add maman +687000001
./bsms group create famille maman
./bsms send --queue --no-poll --priority urgent famille "Rappel rendez-vous"
./bsms send --queue --no-poll +687000002 "Bonjour"
./bsms send --queue --no-poll --ttl 1s +687000003 "Trop tard"; sleep 2
./bsms queue poll --timeout 3s     # expire #3 (DLQ), échoue à joindre le faux téléphone
```

1. **Refus hors terminal** : `./bsms tui | cat` et `./bsms tui --json` → code 2, message qui
   propose `bsms queue list`.
2. **Ouverture** (US1) : `./bsms tui` → vue file : #1 (urgent, `famille/maman (+687000001)`)
   avant #2 ; bandeau « traitement : aucun », compteurs en attente 2 · DLQ 1.
3. **Mise à jour seule** (SC-001) : dans un autre terminal,
   `./bsms send --queue --no-poll +687000004 "Salut"` → #4 apparaît en moins de 2 s.
4. **Vues et filtre** (US2) : `3` ou `:dlq` → #3 « expiré » ; `1` ; `/famille` Entrée → seul #1,
   filtre dans le bandeau ; Échap → filtre effacé.
5. **Détail** : Entrée sur #1 → texte complet, numéro, nom « maman », groupe, échéance ; Échap.
6. **Annuler** (US3) : sur #2, `c` → confirmation avec `+687000002` ; `n` → rien ; `c` puis `o`
   → `#2 annulé`, #2 quitte la vue file et apparaît en historique (`2`).
7. **Refus sur état réel** (FR-010) : sélectionner #4, dans l'autre terminal
   `./bsms queue cancel 4`, puis `c` `o` dans la console → « #4 n'est pas en attente (état :
   annulé) », rien de modifié.
8. **Priorité** : sur #1, `o` puis `l` puis `o` → `#1 : priorité low`, ordre mis à jour.
9. **Rejeu** (FR-012) : vue DLQ, sur #3, `r` `o` → `#3 rejoué en #5`, puis « passe lancée » et
   son résumé (faux téléphone : #5 reste en attente, cause affichée).
10. **Rejeu d'un résultat inconnu** (SC-003) : couvert par les tests automatiques (un résultat
    inconnu ne se produit pas avec un faux téléphone) : `r` → avertissement de doublon ; `o` seul
    ne suffit pas ; `oui` Entrée rejoue.
11. **Passe manuelle** (US4) : `p` → progression dans le bandeau puis résumé ; dans un autre
    terminal `./bsms serve --port 8099 &` → bandeau « serve (envoi) » en moins de 2 s, `p` →
    « bsms serve envoie déjà la file » ; arrêter `serve`.
12. **Effacer** : vue historique, sur #2, `Ctrl-D` `o` → `#2 effacé`.
13. **Taille** : réduire le terminal sous 80×24 → message d'agrandissement ; agrandir →
    console de retour.
14. **Fermeture** (SC-005) : `q` → code 0, terminal normal (invite, écho, curseur) sans `reset` ;
    relancer puis `kill -TERM <pid>` depuis un autre terminal → même résultat.

Envoi réel (manuel, avec accord explicite) : sans `BSMS_DB` ni `BSMS_DEVICE` factices, la touche
`p` envoie **toute** la vraie file en attente.
