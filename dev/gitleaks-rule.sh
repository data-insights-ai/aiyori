#!/usr/bin/env bash
# SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
# make secrets: proves .gitleaks.toml's aiyori-api-key rule. A token of
# each prefix, built here so no file holds one, must be found; the
# documentation's placeholders must not. Usage: gitleaks-rule.sh <gitleaks…>
set -euo pipefail

secret=$(printf 'A1b2C3d4E5%.0s' 1 2 3 4 5)
secret=${secret:0:43}
for prefix in aiyori omk; do
  token="${prefix}_0193a5d0-1c2e-7000-8000-00000000abcd_${secret}"
  if echo "Authorization: Bearer $token" | "$@" stdin --no-banner --log-level error --enable-rule aiyori-api-key >/dev/null; then
    echo "gitleaks-rule: a ${prefix}_ key was not found" >&2
    exit 1
  fi
done
placeholders='aiyori_<id>_<secret> aiyori_… omk_<id>_<secret> aiyori_x_y aiyori_0193a5d0-1c2e-7000-8000-00000000abcd_mocksecret'
if ! echo "$placeholders" | "$@" stdin --no-banner --log-level error --enable-rule aiyori-api-key >/dev/null; then
  echo "gitleaks-rule: a documentation placeholder was taken for a key" >&2
  exit 1
fi
