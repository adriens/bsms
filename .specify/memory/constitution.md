<!--
Sync Impact Report
- Version : 1.4.0 → 1.5.0 (MINOR : exception Meshtastic du principe I élargie)
- Principe modifié : I. Local et Bluetooth uniquement — pendant `bsms serve`, avec le transfert
  actif et au moins un nœud de confiance, la connexion sortante au nœud de `mesh.node` MAY rester
  ouverte en permanence pour recevoir les messages directs ; toujours vers ce seul nœud, jamais
  d'écoute ni de clé de canal ; bsms MAY stocker les clés publiques des nœuds de confiance.
- Gabarits : plan, spec et tâches inchangés (aucune section dépendante).
- Suivi : specs/027-mesh-reply (research.md R4, R13).
-->
# bsms Constitution

## Core Principles

### I. Local et Bluetooth uniquement

- `bsms` MUST échanger avec le téléphone uniquement en Bluetooth, via BlueZ.
- `bsms` MUST NOT utiliser de service cloud ni émettre de télémétrie.
- `bsms` MUST NOT ouvrir de port réseau, à deux exceptions : `bsms serve` et `bsms demo`, lancés
  explicitement par l'utilisateur, MAY ouvrir un port HTTP qui MUST écouter uniquement sur la
  boucle locale (127.0.0.1 et ::1), sans option pour une autre adresse, et MUST exiger une
  authentification. `bsms demo` MUST NOT envoyer de SMS ni contacter de téléphone.
- Les autres commandes MUST NOT ouvrir de port ni démarrer `serve` ou `demo` implicitement.
- Exception Meshtastic : bsms MAY ouvrir une connexion **sortante** vers un nœud Meshtastic
  désigné explicitement par l'utilisateur (`mesh.node` : port série USB, ou adresse TCP, la
  boucle locale étant recommandée), le temps d'un échange. Pendant `bsms serve`, quand le
  transfert est actif et qu'au moins un nœud de confiance est déclaré, cette connexion MAY rester
  ouverte en permanence pour recevoir leurs messages directs. Sans ce réglage, aucune connexion
  n'est ouverte. bsms MUST NOT écouter de port pour le mesh, MUST NOT se connecter à un autre
  nœud, MUST NOT lire ni stocker les clés des canaux (il MAY retenir les clés publiques des nœuds
  de confiance), et `bsms demo` MUST NOT émettre vers un nœud réel.

Justification : c'est la raison d'être de l'outil ; il doit fonctionner sans Internet ni Wi-Fi.
L'API locale sert les scripts de la même machine sans exposer l'envoi de SMS au réseau. Le nœud
Meshtastic est un périphérique local (USB) ou un service local (TCP) : il relaie sur la radio,
sans Internet.

### II. Données personnelles protégées

- Les contacts MUST être stockés uniquement en local, dans une base SQLite dédiée sous
  `~/.config/bsms`.
- Le dossier MUST être en mode `0700` et la base, avec ses fichiers annexes, en mode `0600`.
- Le dépôt, les tests et les exemples MUST NOT contenir de nom, numéro ou adresse Bluetooth réels.
- Les journaux (sortie de `queue poll --watch`, étapes `--verbose`, fichiers) et les rapports
  d'erreur enregistrés MUST NOT contenir de contact ni de texte de SMS. Afficher à l'utilisateur
  le résultat qu'il a demandé reste permis, y compris dans un message d'erreur interactif de la
  commande qu'il vient de lancer (ex. alias proches d'un alias introuvable).

Justification : un carnet d'adresses contient les données d'autres personnes, et le dépôt est public.

### III. Envoi sûr (NON-NEGOTIABLE)

- Un SMS MUST NOT être envoyé si le destinataire est ambigu, introuvable ou invalide.
- Un envoi au résultat inconnu MUST NOT être relancé automatiquement.
- Le numéro retenu MUST être affiché, ainsi que le nom quand il est connu.
- Un succès MUST être présenté comme une acceptation par le téléphone, jamais comme une livraison.

Justification : un SMS parti ne se rattrape pas, et un doublon dérange une vraie personne.

### IV. Tests sans effet réel (NON-NEGOTIABLE)

- Les tests automatiques MUST NOT envoyer de SMS, contacter un téléphone ni toucher à la vraie base
  de l'utilisateur.
- La logique de validation, de recherche et de synchronisation MUST être testable sans Bluetooth.
- Tout envoi réel de vérification MUST être manuel et explicitement accepté par l'utilisateur.

Justification : `go test ./...` doit pouvoir être lancé partout, à tout moment, sans risque.

### V. CLI simple et stable

- Les résultats MUST aller sur la sortie standard, les erreurs sur la sortie d'erreur.
- Les messages MUST être en français et indiquer quoi faire quand une action est possible.
- Les codes de sortie MUST rester stables : 0 succès, 1 échec, 2 erreur d'usage, 3 résultat inconnu,
  4 SMS encore en attente dans la file.
- Toute nouvelle dépendance MUST être justifiée dans le plan de la fonctionnalité ; la bibliothèque
  standard est préférée.

Justification : l'outil sert dans des scripts, et chaque dépendance est du code à maintenir.

### VI. Envoi dès que possible

- Par défaut, tout SMS soumis, quel que soit le canal (CLI, fichier, API locale), MUST être envoyé
  dès que possible : mis en file, puis traité aussitôt par une passe ou par le traitement en cours.
- Ne faire que mettre en file MUST être un choix explicite de l'utilisateur (`--no-poll` ou
  équivalent).
- Un SMS qui ne peut pas partir tout de suite (téléphone injoignable, autre transfert en cours,
  interruption) MUST rester en file pour une passe suivante, sans être perdu.
- Ce principe MUST NOT prévaloir sur le principe III : la rapidité ne justifie jamais un envoi
  ambigu ni une relance d'un résultat inconnu.

Justification : le but de `bsms` est d'envoyer des SMS au plus vite ; la file sert à résister aux
coupures Bluetooth, pas à retarder l'envoi.

## Contraintes techniques

- Langage : Go. Plateforme : Linux avec BlueZ et `obexd`, pilotés par D-Bus.
- Téléphone : Android appairé, avec accès aux messages et aux contacts autorisé par l'utilisateur.
- Tout changement de schéma de la base MUST passer par une migration versionnée, sans perte de données.

## Développement et contrôles qualité

- Toute fonctionnalité MUST suivre le cycle Spec Kit : spécification, plan, tâches, implémentation.
- Avant chaque commit, `gofmt -l .` MUST ne rien lister, et `go vet ./...` et `go test ./...` MUST
  réussir.
- Le README MUST être mis à jour dans le même changement que le comportement qu'il décrit.

## Governance

- Cette constitution prévaut sur les autres pratiques du projet.
- Un amendement MUST être décrit dans un commit dédié, avec sa justification, et approuvé par le
  mainteneur.
- Les versions suivent SemVer : MAJOR pour un principe retiré ou redéfini, MINOR pour un ajout,
  PATCH pour une clarification.
- Chaque plan MUST vérifier sa conformité aux principes ; tout écart MUST y être justifié. Aucun
  écart n'est admis pour les principes marqués NON-NEGOTIABLE.

**Version**: 1.5.0 | **Ratified**: 2026-12-31 | **Last Amended**: 2027-01-02
