#!/bin/bash
# A small invoicing app with a git history and no ledger yet.
set -euo pipefail
mkdir -p src/web
cat >package.json <<'J'
{ "name": "invoice-desk", "private": true, "type": "module" }
J
cat >src/web/format.js <<'J'
export function formatMoney(cents) {
  return new Intl.NumberFormat("en-GB", { style: "currency", currency: "EUR" }).format(cents / 100);
}
J
git init -q -b main
git -c user.name="Sam Rivera" -c user.email=sam@example.invalid add -A
git -c user.name="Sam Rivera" -c user.email=sam@example.invalid commit -q -m "Start invoice-desk"
git config user.name "Sam Rivera"
git config user.email sam@example.invalid
