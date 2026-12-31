# Data Model: Mode masqué

Aucun changement de schéma : le mode masqué n'est jamais enregistré.

## Réglage « Mode masqué » (en mémoire)

| Champ | Type | Origine | Règle |
|-------|------|---------|-------|
| `options.mask` | bool | `--mask`, défaut `BSMS_MASK` | `strconv.ParseBool` ; vide = faux ; invalide → code 2 (R1) |
| `display.masked` | bool | copie de `options.mask` | dans la console : basculé par `m` ; dans `serve`/`demo` : fixé au lancement |

## Règles de masquage (`mask.go`)

Caractère de masquage : `•` ; marqueur d'un champ entier : `•••`. Sans masque, chaque règle est
l'identité.

| Valeur | Règle | Exemple (fictif) |
|--------|-------|------------------|
| `contact.label` (nom affiché, « Prénom Nom ») | 1er mot gardé, mots suivants → initiale + « . » ; si label = alias : inchangé | « Marie Dupont » → « Marie D. » ; « Jean de la Fontaine » → « Jean d. l. F. » |
| `contact.FirstName` | inchangé | « Marie » |
| `contact.LastName` | initiale du 1er mot hors particule + « . » | « de la Fontaine » → « F. » ; « Martin-Dubois » → « M. » |
| `contact.Number`, `queuedSMS.Number`, `recipient.Number` | `+<indicatif> •••• <2 derniers>` ; local : `•••• <2 derniers>` ; < 3 chiffres : `••••` (R3) | +687000012 → « +687 •••• 12 » ; +33600000042 → « +33 •••• 42 » ; 36000012 → « •••• 12 » |
| `contact.Email` | 1re lettre + `•••@•••.` + extension | marie@example.nc → « m•••@•••.nc » |
| `contact.ClientID`, `Organization`, `Title`, `Birthday`, `Note` | `•••` | CRM-0001 → « ••• » |
| `contact.Alias`, `group.Name`, `contact.Groups` | inchangé (FR-007) | « marie », « equipe » |
| `contact.Language`, `SMSOptOut(At)`, dates | inchangé (non personnel) | |
| Texte de SMS | 20 runes + « … » si plus long (FR-008) | « Rendez-vous demain à 10 h » → « Rendez-vous demain à… » |
| Adresse Bluetooth | 3 premiers octets gardés | AA:BB:CC:DD:EE:FF → « AA:BB:CC:••:••:•• » |
| Nom du téléphone | inchangé | « Galaxy S23 » |
| Message d'erreur / cause d'événement | `scrubNumbers` : toute suite ≥ 6 chiffres (« + » et espaces internes admis) → règle numéro | « numéro invalide : "+687000012" » → « numéro invalide : "+687 •••• 12" » |

## États

Console : `non masqué ⇄ masqué` par la touche `m` ; état initial = `--mask`. Aucun autre état.
