# linear-learn agent contract

These instructions apply to every AI or automation agent working in this repository. The host platform's cross-repo standards also apply (`../.github/standards/INDEX.md`).

This repository owns Linear Learn standalone:

- `backend/`: the Go module `github.com/LinearBits/linear-learn` (`cmd/server`, `cmd/migrate`, `internal/domains/learning/*`, `internal/platform/*`), plus co-located `learn` packs
- `extensions/`: Learn extension modules (`animation-hub`, `course-workbench`, `study-journal` including `extensions/study-journal/backend`)
- `web/`: standalone React + Vite + PWA Learn shell (`src/StandaloneRoot.tsx`, `tsconfig.standalone.json`)

## Cross-repository boundaries

- Keep this checkout beside `../linear-bits` (plus optional sibling content suites `../linear-courses`, `../linear-encyclopedia`, `../linear-memory-language`).
- **Go:** import only `github.com/LinearBits/linear-bits/shared/*` and `github.com/LinearBits/linear-bits/realtime/*`, never `linear-bits/backend/internal/*`.
- **Schema:** Canonical standalone migrations live in `backend/db/migrations/` (embedded via `database.MigrationFiles()`), plus extension overlays (`study_journal`). Never apply ad-hoc production SQL.
- **Web:** keep `npm --prefix web run typecheck`, `npm --prefix web run test:standalone`, and `npm --prefix web run build` green; keep `vitest` environment deterministic (`vite.config.ts` / `vitest.config.ts`).

## Verification

- `make vet` runs `go vet` for both `backend` and `extensions/study-journal/backend`.
- `make test` runs unit/short Go tests across `backend` and `extensions/study-journal/backend`.
- `make build` compiles `./cmd/server` and `./cmd/migrate`.
- `make check` runs `vet`, `test`, `build`, and when `web/node_modules` is present runs `typecheck`, `test:standalone`, and `build`.
- After committing a change consumed by `../linear-bits`, update `../linear-bits/.github/workspace-revisions.json` (`make -C ../linear-bits workspace-sync`).
