# Politique de sécurité

## Versions prises en charge

Seule la dernière version publiée de bsms reçoit des correctifs de sécurité.
Mets à jour avant de signaler un problème.

## Signaler une vulnérabilité

Ne publie pas de vulnérabilité dans une issue publique.

Signale-la en privé via
[« Report a vulnerability »](https://github.com/adriens/bsms/security/advisories/new)
(GitHub private vulnerability reporting). Indique la version (`bsms version`),
l'entrée concernée et une reproduction, **avec des numéros fictifs uniquement**
(+6870000xx), jamais de vrais numéros ni de vrais SMS.

Tu recevras une première réponse sous 7 jours. bsms est maintenu
bénévolement : le délai de correction dépend de la gravité.

## Périmètre

Le modèle de menace est décrit dans
[.oss-scanner/threat_model.md](.oss-scanner/threat_model.md) : API locale et
console web, SMS reçus, import vCard, base SQLite, masquage des données
personnelles.

## Analyse automatisée

bsms est inscrit à
[Anthropic oss-scanner](https://github.com/anthropics/oss-scanner) : ses
rapports, générés par un modèle, arrivent en privé par les GitHub Security
Advisories depuis le compte `oss-scanner`.
