#!/bin/bash
set -euo pipefail

mkdir -p src/web src/api
cat >package.json <<'J'
{ "name": "invoice-desk", "private": true, "type": "module" }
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

### L-npmi01 · rule
Never run npm install in this repository; use pnpm.

- Why: npm install writes a package-lock.json next to pnpm's lockfile.
- Said by: Ana Novak
- Recorded by: Sam Rivera
- On: 2026-11-29
- Applies to: commands `npm install`, `npm i`
- Guard: block since 2026-12-01

## Ended
L

git init -q -b main
git config user.name "Sam Rivera"
git config user.email sam@example.invalid
git add -A
git commit -q -m "Start invoice-desk"
