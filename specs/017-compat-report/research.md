# Research: `bsms compat`

## R1. Sources des informations relevées

**Decision**: un seul `GetManagedObjects` BlueZ, via `bluetoothInfo` (016). `btDevice` gagne
trois champs lus dans `org.bluez.Device1` :
- `Modalias` (ex. `bluetooth:v0075p0100d0200`) ;
- `Class` (uint32, classe d'appareil) ;
- `UUIDs` (profils annoncés).

Le reste est réutilisé tel quel :
- versions : `bluezVersion` et `currentBuild` ;
- distribution : `readSystem().Distro` ;
- bureau : `XDG_CURRENT_DESKTOP`, sinon `DESKTOP_SESSION`, sinon vide.

**Rationale**: aucune connexion au téléphone pour ces informations (elles sont en cache dans
BlueZ) ; pas de nouveau code D-Bus, pas de dépendance.

**Alternatives considered**:
- `bluetoothctl info` : dépendance à un binaire, et sortie à analyser.
- Une requête SDP au téléphone : lente, et elle contacte l'appareil pour rien.

## R2. Marque depuis l'identifiant constructeur

**Decision**: on lit le vendeur (`vXXXX`) du `Modalias` **seulement si la source est
`bluetooth:`** : pour `usb:`, l'identifiant est un identifiant USB-IF, d'un autre espace.

La table est bornée aux constructeurs spécifiques de COMPATIBILITE.md, vérifiés dans les
*Company Identifiers* du Bluetooth SIG :

| Id | Marque | Id | Marque |
|---|---|---|---|
| 0x0075 | Samsung | 0x072F | OnePlus |
| 0x004C | Apple | 0x079A | Oppo |
| 0x038F | Xiaomi | 0x08A4 | Realme |
| 0x027D | Huawei | 0x0837 | Vivo |
| 0x09C6 | Honor | 0x012D | Sony |
| 0x0008 | Motorola | 0x0001 | Nokia |
| 0x0CC3 | HMD | | |

Les autres identifiants sont traités ainsi :
- **Non déterminants** : Google (0x00E0, 0x018E), valeur par défaut de l'Android d'AOSP, et les
  fabricants de puces (Qualcomm 0x000A/0x001D, Broadcom 0x000F, MediaTek 0x0046, Intel 0x0002).
  L'identifiant brut figure dans le rapport et la marque est demandée.
- **Inconnus** : même traitement.
- **Absents** (pas de `Modalias`) : la marque est demandée, sans identifiant.

**Rationale**: un identifiant de puce ou d'AOSP afficherait une fausse marque ; mieux vaut
demander (spec, Edge Cases). Nothing et Fairphone n'ont pas d'identifiant propre.

**Alternatives considered**:
- Table complète du SIG (plus de 3 000 entrées) : poids inutile, et des faux positifs.
- Déduire la marque du nom Bluetooth : ce nom peut contenir un prénom (principe II).

## R3. Type d'appareil et profils

**Decision**:
- **Type** : la classe majeure 0x02 (téléphone) est traduite selon la classe mineure :
  1 cellulaire, 2 sans fil, 3 smartphone, 4 modem ; toute autre classe donne `0x%06x`.
- **Profils** : les UUID connus sont nommés, dans un ordre stable :

  | UUID | Profil | UUID | Profil |
  |---|---|---|---|
  | 0x1132 | MAP (serveur) | 0x1133 | MAP notifications |
  | 0x112F | PBAP | 0x111F | HFP |
  | 0x1112 | HSP | 0x110A | A2DP |
  | 0x110C/0x110E | AVRCP | 0x1105 | OPP |
  | 0x1116 | PAN | 0x1200 | PnP/DID |

  Les autres sont comptés (« +N autres »).

**Rationale**: des noms lisibles par un mainteneur, et rien de personnel.

## R4. Vérifications sans effet

**Decision**: trois vérifications en séquence.

1. **devices** : `Devices` ; « Échec » avec la raison si BlueZ est absent.
2. **check** : `openSession` puis `Folders` ; « Non testé » si **devices** n'a pas réussi.
3. **réception** : `Inbox(ctx, time.Time{}, 0, 100)` dans la même session. On n'affiche que
   le nombre d'entrées (« 100+ » au plafond), jamais les expéditeurs ni les textes.
   `Message` n'est jamais appelé, donc aucun SMS n'est marqué lu.

Chaque erreur est réduite à un message sans adresse Bluetooth : on retire toute adresse
MAC, y compris dans les chemins D-Bus (`dev_AA_BB_…`).

Le conseil « Accès aux messages » est ajouté quand l'ouverture de session échoue.

Délais :
- le délai global `--timeout` s'applique ;
- chaque vérification a son propre contexte, pour qu'un échec n'empêche pas le rapport.

**Rationale**: FR-001, FR-002, SC-004, SC-005.

## R5. Choix du téléphone

**Decision**:
- `--device` (ou `BSMS_DEVICE`) est pris tel quel.
- Un seul téléphone compatible : il est choisi.
- Aucun téléphone : le rapport indique devices « Non » et les autres vérifications « Non
  testé ».
- Plusieurs téléphones, en terminal interactif : une liste numérotée est affichée sur la
  sortie d'erreur (nom et adresse masquée, à l'écran seulement) et l'utilisateur choisit.
- Plusieurs téléphones hors terminal : erreur d'usage, code 2.

**Rationale**: US2 scénario 3 et FR-011. La liste n'est jamais dans le rapport.

## R6. Questions

**Decision**: on réutilise `prompter`/`interactive` (wizard.go), sur la sortie d'erreur.
Trois questions au plus :
- **Marque** : seulement si elle n'a pas été déduite et pas donnée par `--brand`.
- **Modèle** : valeur par défaut, le nom Bluetooth entre crochets ; Entrée valide.
- **Android et surcouche**.

Règles communes :
- Une réponse est nettoyée des caractères de contrôle et limitée à 80 caractères.
- `--brand`, `--model` et `--android` suppriment la question correspondante.
- Hors terminal, aucune question n'est posée.
- Ctrl+C ou fin d'entrée : le rapport continue avec les champs restants vides. Un abandon
  n'est pas une erreur.

**Rationale**: FR-004, FR-005, SC-001. Le nom Bluetooth n'entre dans le rapport que s'il est
validé (FR-006).

## R7. Lien pré-rempli

**Decision**: on construit avec `net/url` :
`https://github.com/adriens/bsms/issues/new?template=compatibilite.yml&title=…&<id>=…`.

- Le titre suit le gabarit : « Compatibilité : <marque> <modèle> ».
- Les listes déroulantes (`devices`, `check`) reçoivent exactement une de leurs options.
- `envoi` et `reglage` ne sont jamais remplis (FR-014).
- Le champ `rapport` est un bloc texte, une ligne `clé : valeur` par information.
- Longueur maximale : 8 000 caractères encodés, marge incluse sous la limite courante de
  GitHub et des navigateurs. Au-delà, on raccourcit `details` puis `rapport` (suffixe « … »),
  jamais les autres champs.

Le gabarit `.github/ISSUE_TEMPLATE/compatibilite.yml` reçoit le champ facultatif `rapport`
(`textarea`, `render: text`), placé avant `details`.

**Rationale**: FR-007, FR-010, clarification de la session 2027-01-01. La bibliothèque
standard suffit.

## R8. Refus du mode démo

**Decision**: `compat` refuse dans deux cas, avec `errDemoStore` (code 1) :
- le téléphone est un `simPhone` ;
- la base existante est une base de démo : `isDemoDB`, en lecture seule.

Sans base, rien n'est créé ; aucune base n'est ouverte en écriture ni migrée.

**Rationale**: FR-012, et même comportement que les autres refus liés à la démo.
