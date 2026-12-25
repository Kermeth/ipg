# Contributing to ipg

Thanks for wanting to help. ipg is looked after by one person in their spare time, so an answer
may take a while.

## Without writing code

- **Report a bug or suggest an idea** in the [issues](https://github.com/Kermeth/ipg/issues/new/choose).
  Leave out API keys and any part of your story you want to keep private, in screenshots too.
- **Found a security problem?** Use
  [Report a vulnerability](https://github.com/Kermeth/ipg/security/advisories/new), not a public
  issue.

## With code

**Open an issue first for anything bigger than a small fix,** so you don't spend time on something
that doesn't fit.

1. Fork the repository and make a branch from `develop`, where the next version is prepared.
   `main` holds what has been released.
2. Set it up as in [Build from source](README.md#build-from-source).
3. Read the file for your area in [`docs/design/`](docs/design), and the rules in
   [`CLAUDE.md`](CLAUDE.md). They explain why things are the way they are.
4. Make the change, with a test where you can.
5. Run the checks in [Test](README.md#test). They need no model. Format the Go files you changed
   with `gofmt -w <file>`.
6. Open a pull request **into `develop`** (GitHub suggests `main`, so change it) that says
   what changes for the player and how you tried it.

Some rules that are easy to miss:

- Text on screen goes in both `en.json` and `es.json`, in `frontend/src/lib/i18n/`. If you don't
  speak one of the languages, say so in the pull request.
- Go returns error codes, not sentences; the interface translates them.
- Never change a database migration that is already in `develop` or `main`. Add a new one.
- Don't edit `frontend/bindings/` by hand. `wails3 task build` regenerates it; commit the result.

AI tools are fine to use, as they are in this project. Read and test what you send.

By contributing you agree that your work is shared under the project's [MIT licence](LICENSE).

Please follow the [code of conduct](CODE_OF_CONDUCT.md).
