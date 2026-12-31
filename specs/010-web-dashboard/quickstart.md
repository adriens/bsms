# Quickstart : vérifier l'accueil et le tableau de bord

Numéros fictifs uniquement. Aucun envoi réel : `serve --no-poll` ou base de test (principe IV).

## Prérequis

```sh
task build
export BSMS_DB="$(mktemp -d)/bsms.db" BSMS_DEVICE=00:11:22:33:44:55
bin/bsms config set api.password secret
```

## 1. Accueil sans identifiants (US1)

```sh
bin/bsms serve --no-poll --port 8080 &
curl -s http://127.0.0.1:8080/ | grep -c 'href="/dashboard"'     # ≥ 1
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/nimporte   # 404
curl -s -H 'Accept: text/html' http://127.0.0.1:8080/nimporte | grep -c 'href="/"'  # ≥ 1
```

Dans un navigateur : `http://[::1]:8080/` affiche logo, version, « envoi désactivé » et
`0` en attente ; mettre un SMS en file (`bin/bsms send +687000001 "test" --queue`) : le
nombre passe à 1 en moins de 3 s sans recharger.

## 2. Tableau de bord protégé (US2)

```sh
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/dashboard        # 401
curl -s -u "$(bin/bsms config get api.user):secret" -H 'Accept: application/json' \
  http://127.0.0.1:8080/dashboard                                                # résumé JSON
```

Le résumé montre `"queued":{"pending":1,…}` et `"sender":{"phase":"disabled",…}` ;
`bin/bsms queue` affiche les mêmes décomptes (SC-007).

## 3. Confidentialité (SC-005)

```sh
curl -s -u "…:secret" http://127.0.0.1:8080/dashboard | grep -c '687000001'      # 0
curl -s -u "…:secret" http://127.0.0.1:8080/dashboard | grep -c 'test'           # 0 (hors mots de l'interface)
```

## 4. Hors ligne (SC-006)

Ouvrir les outils de développement, onglet Réseau, recharger `/dashboard` : toutes les
requêtes vont vers `127.0.0.1:8080` ; aucune erreur CSP dans la console.

## 5. Sans JavaScript, thème, période (FR-016, US4)

- JavaScript désactivé : l'accueil et le tableau de bord s'affichent, à jour au chargement.
- Préférence système sombre puis claire : la page suit.
- Cliquer « 7 jours » : l'adresse devient `/dashboard?period=7d`, l'histogramme a 7 barres ;
  recharger garde la vue.

## 6. Service arrêté

Arrêter `serve` (Ctrl+C) page ouverte : bandeau « service injoignable » en moins de 3 s ;
relancer : le bandeau disparaît seul.

## 7. Tests automatiques

```sh
task lint test
```

Couvrent : routes et codes (`httptest`), 204 sur empreinte inchangée, décomptes par période
et écart, histogramme, ordre de la file, fil de 50, amorçage du fil, absence de numéro et de
texte dans toutes les réponses, en-têtes CSP, sondages non journalisés.
