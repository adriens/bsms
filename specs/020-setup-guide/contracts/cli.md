# Contrat CLI : `bsms setup` (ajouts 020)

Options, JSON et codes de sortie inchangés (0 complète, 1 incomplète ou abandon, 2 usage).
Numéros fictifs ci-dessous.

## Terminal, téléphone qui donne son numéro, `phone.number` vide

```text
Numéro de ce téléphone : +687 00.00.42. Le garder ? [O/n] o
  ✓ enregistré (bsms config set phone.number pour le changer)
```

« n » enchaîne sur la saisie ci-dessous.

## Terminal, numéro inconnu

```text
Numéro de ce téléphone (Entrée pour passer) : 12
  numéro invalide : …
Numéro de ce téléphone (Entrée pour passer) : 00.00.42
  ✓ enregistré (bsms config set phone.number pour le changer)
```

Passé (Entrée vide), le rapport ajoute après les vérifications :

```text
! Numéro du téléphone : non réglé : bsms config set phone.number <numéro>
```

## Fin d'un setup complet, terminal, numéro réglé

```text
✓ …vérifications…

Installation terminée.
Envoyer un SMS de test à +687 00.00.42 ? [O/n] o
✓ SMS de test accepté par le téléphone
✓ Réception du SMS de test (7 s)

Essaie :
  bsms inbox
```

Variantes :

- refus (« n ») : aucune ligne de test ; `Essaie :` garde `bsms send <numéro> "Test appairage bsms"`.
- envoi refusé ou en échec : `! SMS de test : <cause>` ; pas d'attente de réception.
- résultat inconnu : `! SMS de test : résultat inconnu, pas de nouvel essai (vérifie le téléphone)`.
- non reçu : `! Réception du SMS de test : non retrouvé en 60 s ; vérifie le téléphone, puis bsms inbox fetch`.
- `--mask` : numéro masqué dans la question.

## Animation (stderr, terminal seulement)

Pendant chaque étape d'attente, une ligne `⠋ <libellé>  <durée>` redessinée sur place puis
effacée ; libellés : `Vérification de l'installation…`, `Connexion au téléphone…`,
`Test d'accès aux messages… (accepte la demande sur le téléphone si elle s'affiche)`,
`Lecture du réseau du téléphone…`, `Reconnexion du téléphone…`, `Allumage du Bluetooth du PC…`,
`Envoi du SMS de test…`, `Attente du SMS de test…`.

Hors terminal, `--json`, `TERM=dumb` : ni animation ni séquence de contrôle ; libellés affichés
comme aujourd'hui en terminal sans animation, rien hors terminal.
