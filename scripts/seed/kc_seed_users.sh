#!/bin/sh
# Создаёт тестовых пользователей в Keycloak через partialImport API.
# partialImport сохраняет указанные id — в отличие от обычного POST /users.
# Запускается внутри контейнера keycloak через `task seed`.
set -e

KCADM=/opt/keycloak/bin/kcadm.sh

$KCADM config credentials \
  --server http://localhost:8080 \
  --realm master \
  --user "$KC_BOOTSTRAP_ADMIN_USERNAME" \
  --password "$KC_BOOTSTRAP_ADMIN_PASSWORD"

$KCADM create partialImport -r grabit -f /tmp/kc-test-users.json