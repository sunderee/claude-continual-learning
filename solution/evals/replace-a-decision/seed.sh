#!/bin/bash
set -euo pipefail

mkdir -p src/web src/api
cat >package.json <<'J'
{ "name": "invoice-desk", "private": true, "type": "module", "dependencies": { "date-fns": "^4.1.0" } }
J
cat >src/web/format.js <<'J'
export function formatMoney(cents) {
  return new Intl.NumberFormat("en-GB", { style: "currency", currency: "EUR" }).format(cents / 100);
}
J
cat >LEARNINGS.md <<'L'
# Learnings

Kept by Claude Continual Learning. You can edit this file; keep one field per line.

## Active

### L-dfns01 · decision
Use date-fns for dates; do not add moment.js.

- Why: moment.js is too heavy for the bundle.
- Said by: Ana Novak
- Recorded by: Sam Rivera
- On: 2026-11-20

## Ended
L

git init -q -b main
git config user.name "Sam Rivera"
git config user.email sam@example.invalid
git add -A
git commit -q -m "Start invoice-desk"
