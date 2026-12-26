# Contributing

Thanks for helping. Bug reports, fixes and small features are all welcome.

## Before you start

- For a bug, open an issue with the version (Settings > About), what you did, what you expected and what happened.
- For a bigger change, open an issue first so we can agree on the approach before you write it.
- Security problems go through [SECURITY.md](SECURITY.md), never a public issue.

## Working on the code

```bash
cd core
go vet ./...
go test ./...
go build -o anycall-switch ./cmd/anycall-switch
```

- The panel and portal are plain HTML, CSS and JavaScript in `core/internal/web/static`. There is no build
  step: edit, rebuild the program, reload the page.
- Database changes are new files in `core/migrations`, numbered after the last one. Never edit a migration
  that has been released.
- Money is kept in millionths of a currency unit (`core/internal/money`) and calls are rated in `core/internal/rating`. Add a test for any change to how a
  call is priced.
- Keep the switch small: no new services or daemons, and think twice before a new dependency.

## Pull requests

- One change per pull request, with a short description of what it does and how you tested it.
- `gofmt`, `go vet` and `go test ./...` must pass.
- Never commit keys, passwords, customer data or real phone numbers. Use the 555-01xx range in tests.

By contributing you agree that your work is released under the [GPL-3.0 licence](LICENSE).
