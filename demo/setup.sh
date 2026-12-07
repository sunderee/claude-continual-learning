#!/bin/sh
# setup.sh <folder>: makes invoice-desk, the made-up project of the demo
# video, in a folder that does not exist yet. demo/README.md has the script.
#
# The project is a small invoicing API with pnpm, commits by two people,
# Sam and Ana, a CLAUDE.md that names scripts/deploy.sh, a redesign branch
# that is not merged yet, and one learning Ana recorded in October. Its
# state folder is as after 40 sessions, the last one that gave Ana's
# learning to Claude being the fourth, so the audit lists it (#54).
set -eu
# With CDPATH set, cd could go to another folder of the same name.
unset CDPATH

if [ "$#" -ne 1 ]; then
	echo "usage: demo/setup.sh <folder that does not exist yet>" >&2
	exit 2
fi
if [ -e "$1" ]; then
	echo "demo/setup.sh: $1 exists; give a new folder" >&2
	exit 1
fi
# The folder itself is made with a plain mkdir, which fails if it has
# appeared since the check.
mkdir -p -- "$(dirname -- "$1")"
mkdir -- "$1"
cd -- "$1"

# The person's own git setup does not get in the way: no hook of theirs
# runs, and no commit is signed.
git() {
	command git -c core.hooksPath=/dev/null -c commit.gpgsign=false "$@"
}

# The people are made up, and their addresses can never receive mail.
sam() {
	git config user.name "Sam Rivera"
	git config user.email "sam@example.invalid"
}
ana() {
	git config user.name "Ana Novak"
	git config user.email "ana@example.invalid"
}
# A commit at a given date.
commit() {
	date=$1
	shift
	GIT_AUTHOR_DATE="$date" GIT_COMMITTER_DATE="$date" git commit -q "$@"
}

git init -q -b master
sam
mkdir -p src/api src/web/pricing src/legacy scripts test

cat >package.json <<'EOF'
{
  "name": "invoice-desk",
  "version": "0.3.0",
  "private": true,
  "type": "module",
  "scripts": {
    "pretest": "node scripts/only-pnpm.js",
    "test": "node --test test/",
    "start": "node src/api/server.js"
  }
}
EOF

cat >scripts/only-pnpm.js <<'EOF'
const agent = process.env.npm_config_user_agent || "";
if (!agent.startsWith("pnpm")) {
  console.error("ERR_PNPM_ONLY: this repository uses pnpm. npm and yarn leave a lockfile pnpm cannot read.");
  process.exit(1);
}
EOF

cat >scripts/deploy.sh <<'EOF'
#!/bin/sh
# Deploys the API to the staging host.
set -eu
pnpm test
echo "deploying to staging"
EOF
chmod +x scripts/deploy.sh

cat >src/api/server.js <<'EOF'
import http from "node:http";
import { listInvoices, createInvoice } from "./invoices.js";

const server = http.createServer(async (req, res) => {
  if (req.method === "GET" && req.url === "/invoices") {
    res.setHeader("content-type", "application/json");
    res.end(JSON.stringify(listInvoices()));
    return;
  }
  if (req.method === "POST" && req.url === "/invoices") {
    let body = "";
    for await (const chunk of req) body += chunk;
    res.statusCode = 201;
    res.end(JSON.stringify(createInvoice(JSON.parse(body))));
    return;
  }
  res.statusCode = 404;
  res.end();
});

server.listen(process.env.PORT || 3000);
EOF

cat >src/api/invoices.js <<'EOF'
const invoices = [];

export function listInvoices() {
  return invoices;
}

export function createInvoice({ customer, lines }) {
  const total = lines.reduce((sum, l) => sum + l.quantity * l.unitPrice, 0);
  const invoice = { id: invoices.length + 1, customer, lines, total, issued: new Date().toISOString() };
  invoices.push(invoice);
  return invoice;
}
EOF

cat >src/web/format.js <<'EOF'
export function formatMoney(cents, currency = "EUR") {
  return new Intl.NumberFormat("en-GB", { style: "currency", currency }).format(cents / 100);
}
EOF

cat >src/web/pricing/plans.js <<'EOF'
export const plans = [
  { id: "starter", monthly: 900 },
  { id: "team", monthly: 2900 },
];
EOF

cat >src/legacy/export.js <<'EOF'
// Writes invoices as the semicolon-separated file the old accounting
// import reads.
export function exportInvoices(invoices) {
  return invoices.map((i) => [i.id, i.customer, i.total].join(";")).join("\n");
}
EOF

cat >test/invoices.test.js <<'EOF'
import { test } from "node:test";
import assert from "node:assert/strict";
import { createInvoice } from "../src/api/invoices.js";

test("an invoice totals its lines", () => {
  const inv = createInvoice({ customer: "Acme", lines: [{ quantity: 2, unitPrice: 1500 }, { quantity: 1, unitPrice: 500 }] });
  assert.equal(inv.total, 3500);
});
EOF

cat >pnpm-lock.yaml <<'EOF'
lockfileVersion: '9.0'

settings:
  autoInstallPeers: true
  excludeLinksFromLockfile: false

importers:

  .: {}
EOF

cat >CLAUDE.md <<'EOF'
# invoice-desk

A small invoicing API (src/api) and its web pages (src/web).

- Deploy to staging with `scripts/deploy.sh`.
- Money is kept in cents, as integers.
EOF

git add -A
commit "2026-09-14T10:00:00+02:00" -m "Start invoice-desk"

ana
cat >LEARNINGS.md <<'EOF'
# Learnings

Kept by Claude Continual Learning. You can edit this file; keep one field per line.

## Active

### L-l3g4cy · rule
Do not change the format of src/legacy/export.js.

- Why: the old accounting import reads that exact format.
- Said by: Ana Novak
- Recorded by: Ana Novak
- On: 2026-10-05
- Applies to: paths `src/legacy/**`

## Ended
EOF
git add LEARNINGS.md
commit "2026-10-05T15:30:00+02:00" -m "Keep the export format the accounting import reads"

# The redesign, on its own branch. The demo merges it.
git switch -q -c redesign
cat >src/web/pricing/plans.js <<'EOF'
export const plans = [
  { id: "starter", monthly: 900, seats: 1 },
  { id: "team", monthly: 2900, seats: 10 },
  { id: "business", monthly: 7900, seats: 50 },
];
EOF
git add -A
commit "2026-11-30T11:00:00+01:00" -m "Redesign the plans: seats, and a business plan"
git switch -q master
sam

# The state folder, as the plugin makes it: only the person can read it,
# and git ignores it. 40 sessions have started here; the fourth was the
# last to give Ana's learning to Claude.
mkdir -m 700 -p .claude/continual-learning
printf '*\n' >.claude/continual-learning/.gitignore
printf '{"sessions":40,"used":{"L-l3g4cy":4}}\n' >.claude/continual-learning/state.json

echo "invoice-desk is ready in $(pwd)"
