# Contract: CLI

## `bsms about`

Deux lignes ajoutées (exemples fictifs) :

```text
réseau     Démo Télécom · ▂▄▆█ 4/5 · il y a 2 min
audio      PipeWire 1.6.2 · WirePlumber 0.5.13 · mains-libres libre
```

Variantes de « réseau » :

| Cas | Affichage |
|---|---|
| itinérance | `Opérateur · ▂▄▆_ 3/5 · itinérance · il y a 1 min` |
| pas de service | `pas de réseau · il y a 4 min` |
| ancien (> 3 périodes) | `Opérateur · ▂▄▆█ 4/5 · ancien : il y a 3 h` |
| aucun état | `lance bsms serve pour relever le réseau` |
| réservé | `indisponible : profil mains-libres réservé (bsms setup)` |
| refusé | `indisponible : le téléphone refuse (Réglages → Bluetooth → appels)` |
| relevé désactivé | `relevé désactivé (bsms config set network.enabled true)` |

Audio sans serveur : `aucun serveur audio`. `--mask` ne masque ni l'opérateur ni l'audio.

`--json` : parties `network` (NetworkState + `stale`, `reason`) et `audio` (AudioStack), même
forme `part` que les autres domaines.

## `bsms setup`

Condition ajoutée après « Accès aux messages » :

```text
✓ Réseau du téléphone (Démo Télécom, 4/5)
! Réseau du téléphone : profil mains-libres réservé par le service audio
```

Interactif, cas R10 :

```text
Le service audio (WirePlumber) réserve le profil mains-libres : bsms ne peut pas lire le réseau.
Le libérer : le poste ne servira plus de kit mains-libres pour les appels, et le téléphone se
déconnecte quelques secondes. Retour arrière : supprimer
~/.config/wireplumber/wireplumber.conf.d/51-bsms-reseau.conf.
Libérer le profil mains-libres ? [o/N]
```

Cette condition ne change ni `complete` ni le code de sortie.

## `bsms config`

Clés `network.enabled`, `network.interval`, `network.battery_low` (data-model), listées et
complétées comme les autres.

## `bsms events`

Six événements de plus (28) dans `--help` ; ligne texte : symbole, libellé, puis résumé de l'état
(ex. `⊗ réseau perdu`, `⇄ réseau changé  signal 2/5`). `--json` : champ `network`.
