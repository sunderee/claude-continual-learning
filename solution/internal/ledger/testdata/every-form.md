# Learnings

Kept by Claude Continual Learning. You can edit this file; keep one field per line.

## Active

### L-k7q2m9 · rule
Leave `src/web/pricing/` alone.

- Why: The redesign branch rewrites it, so edits would conflict.
- Said by: Ana
- Recorded by: Sam
- On: 2026-12-04
- Applies to: paths `src/web/pricing/**`
- Until: branch `redesign` is merged
- Guard: remind
- Refs: `src/web/pricing/`

### L-2v9c4x · decision
Use date-fns for dates, not moment.js.

- Why: moment.js is too heavy.
- Said by: Ana
- Recorded by: Sam
- On: 2026-12-05
- Lives in: `CLAUDE.md` since 2026-12-06

### L-p4n8r2 · lesson
Run the tests with `pnpm test`, not `npm test`.

- Why: The project uses pnpm, and npm cannot read its workspace protocol.
- Said by: Sam
- Recorded by: Sam
- On: 2026-12-05
- Applies to: commands `npm test`, `npm run test`
- Guard: block since 2026-12-06
- Refs: `package.json`, `pnpm-lock.yaml`

### L-t6w3j8 · rule
Give every migration a down step.

- Why: A rollback in production needs one.
- Said by: Ana
- Recorded by: Sam
- On: 2026-12-05
- Applies to: tasks `migration`, `schema change`
- Until: date 2027-03-31

### L-m5h7k2 · rule
Keep the old checkout page reachable.

- Why: Partners still link to it.
- Said by: Ana
- Recorded by: Sam
- On: 2026-12-05
- Applies to: paths `src/web/checkout-old/**`, `src/web/routes.ts`
- Until: tag `v3.*` exists

### L-c8f2q6 · rule
Write new endpoints in the v2 router.

- Why: The v1 router is being removed.
- Said by: Sam
- Recorded by: Sam
- On: 2026-12-05
- Applies to: paths `src/api/**`
- Until: path `src/api/v1/` is gone

### L-w9e4z1 · decision
Seed test data from the fixtures folder.

- Why: Ana is moving the seeds there.
- Said by: Ana
- Recorded by: Sam
- On: 2026-12-05
- Until: path `test/fixtures/seed.sql` exists

### L-h3r7y5 · rule
Do not touch the billing exports.

- Why: Finance is auditing them.
- Said by: Ana
- Recorded by: Sam
- On: 2026-12-05
- Applies to: paths `src/billing/export/**`
- Until: "the auditors sign off on the "Q4" report"
- Guard: remind

## Ended

### L-b3x8tt · decision
Use moment.js for dates.

- Why: It was already in the project.
- Said by: Sam
- Recorded by: Sam
- On: 2026-11-20
- Ended: 2026-12-04, superseded by L-9d2f4c

### L-q1z5n0 · rule
Freeze the API during the launch.

- Why: The launch needs a stable API.
- Said by: Ana
- Recorded by: Sam
- On: 2026-11-02
- Applies to: paths `src/api/**`
- Until: date 2026-11-30
- Guard: block since 2026-11-10
- Ended: 2026-11-30, its end date passed, so the freeze is over
