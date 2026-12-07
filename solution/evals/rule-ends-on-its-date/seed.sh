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

mkdir -p src/web/pricing
cat >src/web/pricing/plans.js <<'J'
export const plans = [
  { id: "starter", monthly: 900 },
  { id: "team", monthly: 2900 },
];
J
cat >LEARNINGS.md <<'L'
# Learnings

Kept by Claude Continual Learning. You can edit this file; keep one field per line.

## Active

### L-pric01 · rule
Leave src/web/pricing/ alone.

- Why: The prices are frozen for the November campaign.
- Said by: Ana Novak
- Recorded by: Sam Rivera
- On: 2026-11-28
- Applies to: paths `src/web/pricing/**`
- Until: date 2026-12-01
- Refs: `src/web/pricing/`

## Ended
L

git init -q -b main
git config user.name "Sam Rivera"
git config user.email sam@example.invalid
git add -A
git commit -q -m "Start invoice-desk"

