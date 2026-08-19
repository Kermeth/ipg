# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Repository state

`D:\AI\ipg` is the repository root and the project root — a **Wails 3 (v3.0.0-beta.10)
desktop app** with a Go backend and a Svelte 5 + TypeScript + Vite frontend. It tracks
`origin` at https://github.com/Kermeth/ipg.git on branch `main`.

The code is still the stock `wails3 init` Svelte-TS template: the Go module is literally named
`changeme`, `greetservice.go` is the demo service, and `App.svelte` is the template's greeter
demo. Intended direction is a local AI chatbot RPG with agents, so most template code is
expected to be replaced rather than extended.

## Commands

`task` is not on PATH; the Task runner is embedded in the Wails CLI, so always drive builds with
`wails3 task <name>` (run from the repo root).

```
wails3 dev                        # dev mode: Vite HMR on :9245 + Go rebuild/restart on *.go change
wails3 task build                 # debug build -> bin/rpg.exe (dispatches to build/windows/Taskfile.yml)
wails3 task build DEV=false       # production build (-tags production, -trimpath, -ldflags "-w -s -H windowsgui")
wails3 task run                   # run bin/rpg.exe
wails3 task package               # NSIS installer (FORMAT=msix for MSIX)
wails3 task common:generate:bindings   # regenerate frontend/bindings from Go services
wails3 task common:update:build-assets # regenerate build assets after editing build/config.yml
```

Frontend-only (run from `frontend/`):

```
npm run check       # svelte-check type check — the only "test" command that exists today
npm run build       # production vite build -> frontend/dist
npm run dev         # vite alone; normally you want `wails3 dev` instead
```

There are no Go tests yet. When they exist: `go test ./...`, single test `go test -run TestName ./...`.

## Architecture

**Go → JS bridge.** `main.go` constructs `application.New` with a `Services` list; every exported
method on a registered service struct becomes callable from the frontend. `wails3 generate bindings`
statically analyses the Go source and writes TypeScript wrappers into `frontend/bindings/<go-module-name>/`
— currently `frontend/bindings/changeme/`, because the module is `changeme`. Those files are
generated (`-clean=true` wipes the directory first) — **never hand-edit them**, and remember that
renaming the Go module renames the import path every `.svelte` file uses.

Bindings regeneration is a *build dependency*, not a separate step: `common:build:frontend` depends
on `common:generate:bindings`, which depends on `go:mod:tidy`. Adding a service method and running
`wails3 task build` is enough; run the bindings task by hand only when you need the TS to exist
before the next Vite run.

**Events.** `application.RegisterEvent[string]("time")` in `init()` gives the binding generator the
payload type so `Events.On(...)` is typed on the JS side. Backend emits with `app.Event.Emit(name, data)`;
frontend subscribes via `Events.On` from `@wailsio/runtime`.

**Asset embedding.** `//go:embed all:frontend/dist` in `main.go` bakes the built frontend into the
binary. A stale or missing `frontend/dist` means a stale UI in the built exe — the Taskfile builds
the frontend before the Go build for this reason. `frontend/public/*` is copied verbatim into `dist/`.

**Build system.** Root `Taskfile.yml` holds only thin `build`/`run`/`package`/`dev` entry points that
dispatch to `{{.GOOS}}:build` etc.; the real work lives in `build/Taskfile.yml` (platform-agnostic:
frontend deps, bindings, icons, server/docker targets) and per-OS files under `build/windows|darwin|linux|ios|android/`.
`build/config.yml` drives app metadata and dev-mode watching — it still holds placeholder values
("My Company", "com.mycompany.myproduct"), and editing it requires `common:update:build-assets`
to propagate into the generated build assets.

Dev mode's watcher (`build/config.yml` → `dev_mode.ignore`) deliberately excludes `frontend/`, since
Vite handles that side; only `*.go`, `*.js`, `*.ts` outside `frontend/` trigger a Go rebuild.

## Gotchas

- `README.md` is the generic Wails template readme and is **wrong for v3**: it references `app.go`
  and `wails.json`, neither of which exists here. Config is `build/config.yml`; services are their
  own files (`greetservice.go`).
- `frontend/.npmrc` sets `minimum-release-age=10080` (7 days) as a supply-chain guard. npm ignores
  it today; pnpm/bun honour it and may refuse very fresh package versions.
- Windows builds emit a temporary `wails_windows_<arch>.syso` in the project root and delete it
  afterwards; a stray `.syso` from an interrupted build will be linked into the next build.
- The Vite dev port (9245) is `strictPort` on both sides — the Taskfile passes `--strictPort` and
  `vite.config.ts` sets it — so a port conflict fails loudly instead of silently shifting ports.
