# Contrat CLI : mode masqué

## Option globale

```text
--mask   masque noms de famille, numéros et champs personnels à l'affichage
         (défaut : $BSMS_MASK) ; le JSON reste complet
```

| Entrée | Effet |
|--------|-------|
| `BSMS_MASK=1` / `true` | masqué pour toutes les commandes de la séance |
| `BSMS_MASK=` (vide) ou absent | non masqué |
| `BSMS_MASK=peut-être` | `bsms: BSMS_MASK invalide : "peut-être" (1, true, 0 ou false)` — code 2 |
| `--mask` | masqué pour cette commande |
| `--mask=false` | non masqué, même si `BSMS_MASK=1` |

## Sorties

- **Humaines (stdout, stderr)** : règles de [data-model.md](../data-model.md) partout où un
  contact, un destinataire, un texte de SMS ou une adresse Bluetooth apparaît : `contact
  list/show`, `group show`, `queue list/history/dlq/show`, `send` (confirmation et résultat),
  envoi à un groupe, `devices`, `check`, messages d'erreur.
- **JSON (`--json`)** : inchangé, complet. En mode masqué, une ligne sur stderr :
  `bsms: affichage masqué : la sortie JSON reste complète`.
- **`--verbose`** en mode masqué : `bsms: affichage masqué : la trace --verbose reste complète`.
- **`version` / `about`** : ligne `affichage masqué (--mask / BSMS_MASK)` quand actif ; JSON :
  `"masked": true` seulement quand actif.
- **Sans `--mask`** : toutes les sorties strictement identiques à la version précédente.

## Exemple (données fictives)

```text
$ BSMS_MASK=1 bsms contact list
ALIAS   NOM        NUMÉRO          GROUPES
marie   Marie D.   +687 •••• 12    equipe
paul    Paul M.    +687 •••• 34

$ BSMS_MASK=1 bsms send marie "Rendez-vous demain à 10 h pour la réunion"
destinataire : Marie D. (+687 •••• 12)
…
```

Codes de sortie : inchangés (sauf `BSMS_MASK` invalide → 2).
