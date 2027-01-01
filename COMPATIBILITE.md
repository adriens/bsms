# Compatibilité des téléphones

Cette page recense les téléphones testés avec **bsms**. Elle est complétée par
les utilisateurs : si vous avez essayé bsms avec votre téléphone, même sans
succès, votre retour est précieux (voir [Contribuer](#contribuer)).

## Ce qui est nécessaire

bsms n'utilise que le profil Bluetooth standard **MAP** (accès aux messages),
via BlueZ et obexd. Un téléphone convient s'il :

1. annonce le service d'accès aux messages : il apparaît dans `bsms devices` ;
2. autorise le PC à y accéder : réglage **Accès aux messages** activé et
   demande acceptée au premier `bsms check` ;
3. accepte qu'on dépose un SMS dans sa boîte d'envoi : `bsms send` réussit ;
4. pour la réception (facultative), laisse lire sa boîte de réception :
   `bsms inbox fetch --since 1d` relève les SMS récents, et ceux qui étaient non
   lus le restent sur le téléphone.

Android fournit ce service depuis la version 4.4 (2013). Depuis Android 12, la
partie Bluetooth est mise à jour par Google Play, ce qui rend le comportement
plus homogène d'une marque à l'autre. **Version recommandée : Android 10 ou
plus.**

## Téléphones testés

Résultat : ✅ SMS envoyé et reçu · ⚠️ fonctionne avec réserve (voir le retour) ·
❌ ne fonctionne pas

| Téléphone | Android | Linux | bsms | Résultat | Nom du réglage | Retour |
|---|---|---|---|---|---|---|
| Samsung Galaxy S23 | 17 (One UI) | Ubuntu 26.04 · BlueZ 5.85 | 0.16.0 | ✅ | Accès aux messages | @adriens, 2027-01-01 ; réception vérifiée (branche 013, future 0.18.0) : relève, sans doublon, non lus conservés |

Remarques sur le Galaxy S23 : la batterie du téléphone est visible ; un SMS
envoyé apparaît dans le dossier « envoyés » du téléphone en environ 1 s.

## Familles à tester

Estimation, à confirmer par vos retours (une issue par famille) :

| Niveau estimé | Téléphones | Issue |
|---|---|---|
| 🟢 très probable | Samsung Galaxy (hors S23) | [#29](https://github.com/adriens/bsms/issues/29) |
| 🟢 très probable | Google Pixel | [#30](https://github.com/adriens/bsms/issues/30) |
| 🟢 très probable | Fairphone 4 / 5 | [#31](https://github.com/adriens/bsms/issues/31) |
| 🟢 très probable | Motorola | [#32](https://github.com/adriens/bsms/issues/32) |
| 🟢 très probable | Nokia (HMD) | [#33](https://github.com/adriens/bsms/issues/33) |
| 🟢 très probable | Sony Xperia | [#34](https://github.com/adriens/bsms/issues/34) |
| 🟢 très probable | Nothing Phone | [#35](https://github.com/adriens/bsms/issues/35) |
| 🟢 probable | LineageOS, GrapheneOS, CalyxOS | [#36](https://github.com/adriens/bsms/issues/36) |
| 🟡 incertain | Xiaomi / Redmi / POCO | [#37](https://github.com/adriens/bsms/issues/37) |
| 🟡 incertain | OnePlus / Oppo / Realme | [#38](https://github.com/adriens/bsms/issues/38) |
| 🟡 incertain | Vivo | [#39](https://github.com/adriens/bsms/issues/39) |
| 🟡 incertain | Honor | [#40](https://github.com/adriens/bsms/issues/40) |
| 🟡 incertain | Huawei (EMUI) | [#41](https://github.com/adriens/bsms/issues/41) |
| 🔴 a priori non | iPhone (iOS) | [#42](https://github.com/adriens/bsms/issues/42) |

## Limites connues

- **iPhone** : iOS expose surtout les notifications de messages aux
  autoradios ; l'envoi semble très limité.
- **Téléphones Linux** (Librem 5, PinePhone) : pas de service d'accès aux
  messages, ils ne peuvent pas servir de téléphone à bsms. Ils peuvent en
  revanche faire tourner bsms (binaire arm64) avec un téléphone Android.
- **RCS** (Google Messages) : ces messages ne sont pas des SMS ; ils peuvent
  apparaître à part ou pas du tout.
- **Double SIM** : le SMS part de la SIM choisie par défaut pour les SMS.

## Contribuer

1. Suivez [Appairer le téléphone](README.md#appairer-le-téléphone), puis lancez
   **`bsms compat`** (recommandé) : il vérifie le téléphone sans rien envoyer,
   relève les versions, la marque et les profils Bluetooth, demande le modèle et
   la version d'Android, puis affiche un lien vers une issue pré-remplie, sans
   donnée personnelle.
2. *(Facultatif)* Envoyez un SMS **à votre propre numéro** avec `bsms send`, et
   indiquez le résultat dans le formulaire.
3. Donnez votre retour, au choix :
   - en ouvrant le lien affiché par `bsms compat`, ou une issue
     [« Retour de compatibilité »](https://github.com/adriens/bsms/issues/new?template=compatibilite.yml)
     remplie à la main (`bsms devices`, `bsms check`),
   - en commentant l'issue de la famille de votre téléphone (tableau ci-dessus),
   - ou en proposant une pull request qui ajoute une ligne au tableau
     « Téléphones testés ».

Le modèle exact et la version d'Android se trouvent dans Réglages → À propos du
téléphone. La distribution et sa version : `cat /etc/os-release` (ligne `PRETTY_NAME`) ; la version de BlueZ :
`bluetoothctl --version`.

> ⚠️ Ne publiez jamais de numéro de téléphone ni de contenu de SMS, et masquez
> l'adresse Bluetooth (ex. `AA:BB:CC:XX:XX:XX`).
