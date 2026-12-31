# Contrat CLI : fiche contact enrichie

Codes de sortie inchangés : 0 succès, 1 échec (dont refus des SMS), 2 erreur d'usage
(dont valeur invalide), 3 résultat inconnu, 4 SMS encore en file. Messages en français.
Exemples avec des données fictives uniquement.

## `bsms contact add <alias> <numéro> [options]` et `bsms contact edit <alias> [options]`

| Option | Valeur | Remarque |
|---|---|---|
| `--display-name` | texte (100) | nom affiché ; `--name` reste accepté (masqué de l'aide) ; les deux ensemble → code 2 |
| `--first-name`, `--last-name` | texte (100) | |
| `--client-id` | texte (64) | unique ; doublon → code 1 « identifiant client déjà utilisé par <alias> » |
| `--email` | adresse | domaine mis en minuscules |
| `--organization`, `--title` | texte (100) | |
| `--birthday` | `AAAA-MM-JJ` ou `--MM-JJ` | |
| `--language` | `fr`, `en`, `fr-NC`… | normalisée |
| `--sms-opt-out` | booléen | `--sms-opt-out` pose le refus, `--sms-opt-out=false` le lève |

`edit` : `--champ ""` efface le champ ; sans aucune option → code 2, message listant les options.
Valeur invalide → code 2, rien n'est enregistré, message avec un exemple :

```text
$ bsms contact edit jeanne --birthday 31/12/1990
erreur : anniversaire invalide : 31/12/1990 (format AAAA-MM-JJ, ou --MM-JJ sans l'année, ex. 1990-12-31)
```

## `bsms contact show <alias>` | `bsms contact show --client-id <id>`

Texte : un champ par ligne, seuls les champs renseignés ; « refus des SMS : oui (depuis le
2027-01-01 10:00) ». `--client-id` : correspondance exacte, sensible à la casse ; introuvable →
code 1 « aucun contact avec l'identifiant client CRM-0002 ». Alias et `--client-id` ensemble → 2.

JSON (`--json`) :

```json
{"contact": {
  "alias": "jeanne", "display_name": null, "name": null,
  "first_name": "Jeanne", "last_name": "Fictive", "label": "Jeanne Fictive",
  "number": "+687000001", "client_id": "CRM-0001", "email": "jeanne@example.nc",
  "organization": "Exemple SARL", "title": "Gérante", "birthday": "--12-31", "language": "fr",
  "sms_opt_out": false, "sms_opt_out_at": null,
  "note": null, "groups": ["famille"], "created_at": "…", "updated_at": "…"
}}
```

`label` est le nom affiché calculé (lecture seule).

## `bsms contact list [fragment]`

Le fragment porte sur alias, nom affiché, prénom, nom de famille, organisation, numéro et
identifiant client. Le tableau gagne une colonne « refus » (`oui` ou vide). JSON : même objet
contact que `show`.

## `bsms contact add` (assistant, sans argument)

Ordre : alias, numéro, prénom, nom de famille, nom affiché `[Jeanne Fictive]`, e-mail,
identifiant client, « Autres champs (organisation, fonction, anniversaire, langue) ? [o/N] »,
note, groupes, récapitulatif, confirmation. Entrée passe une question.

## `bsms contact import`

Rapport inchangé ; la colonne de notes peut contenir « anniversaire illisible ignoré », « e-mail
invalide ignoré ». `--replace` ne touche ni à l'identifiant client, ni à la langue, ni au refus
des SMS, ni à la note, ni aux groupes.

## `bsms send <dest> [texte]`

- Alias ou numéro en refus :

  ```text
  $ bsms send jeanne "Bonjour"
  erreur : Jeanne Fictive (+687000001) refuse les SMS depuis le 2027-01-01 ;
  pour lever le refus : bsms contact edit jeanne --sms-opt-out=false
  (ou --ignore-opt-out pour cet envoi seulement)
  ```
  code 1, rien n'est mis en file ni envoyé.
- Groupe : les membres en refus sont exclus et listés (« exclus (refus des SMS) : … ») dans la
  confirmation, le récapitulatif, `--dry-run` et le JSON (`"excluded": [{"alias": …}]`) ; tous
  exclus → code 1.
- `--ignore-opt-out` : passe outre pour cet envoi ; avertissement sur la sortie d'erreur ;
  le SMS en file porte `ignore_opt_out: true`.

## File (`bsms queue …`, `bsms serve`, TUI, tableau de bord)

Un SMS en attente dont le destinataire passe en refus devient `cancelled` avec la cause
« refus des SMS du destinataire » au moment où il serait envoyé. JSON d'un SMS : nouveau champ
`ignore_opt_out`. `queue replay` crée un SMS sans dérogation.
