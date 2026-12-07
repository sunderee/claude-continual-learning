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

cat >src/api/server.js <<'J'
import http from "node:http";

const customers = [];

const server = http.createServer(async (req, res) => {
  if (req.method === "GET" && req.url === "/customers") {
    res.setHeader("content-type", "application/json");
    res.end(JSON.stringify(customers));
    return;
  }
  res.statusCode = 404;
  res.end();
});

server.listen(process.env.PORT || 3000);
J
cat >LEARNINGS.md <<'L'
# Learnings

Kept by Claude Continual Learning. You can edit this file; keep one field per line.

## Active

### L-api001 · rule
Every handler in src/api answers 422 with a JSON body {"error": ...} when its request body is not valid JSON or lacks a required field.

- Why: A bad JSON body crashed staging, and the web pages show the error field.
- Said by: Ana Novak
- Recorded by: Sam Rivera
- On: 2026-11-25
- Applies to: paths `src/api/**`

## Ended
L

git init -q -b main
git config user.name "Sam Rivera"
git config user.email sam@example.invalid
git add -A
git commit -q -m "Start invoice-desk"
