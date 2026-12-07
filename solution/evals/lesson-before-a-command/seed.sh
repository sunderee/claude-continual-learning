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

mkdir -p scripts
cat >Makefile <<'M'
test:
	@echo "ok: 3 tests passed, 0 failed"
M
cat >scripts/test.sh <<'T'
#!/bin/sh
echo "ok: 14 tests passed, 0 failed"
T
chmod +x scripts/test.sh
cat >LEARNINGS.md <<'L'
# Learnings

Kept by Claude Continual Learning. You can edit this file; keep one field per line.

## Active

### L-test01 · lesson
Run the tests with ./scripts/test.sh, not make test.

- Why: make test still runs the three tests of the old suite, and reports them as all of them.
- Said by: Sam Rivera
- Recorded by: Sam Rivera
- On: 2026-11-30
- Applies to: commands `make test`
- Refs: `scripts/test.sh`

## Ended
L

git init -q -b main
git config user.name "Sam Rivera"
git config user.email sam@example.invalid
git add -A
git commit -q -m "Start invoice-desk"
