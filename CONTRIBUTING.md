# Contributing to DarkNode

Thank you for looking. Please read this before you open a pull request.

## Before you start

- Look through the [open issues](../../issues) and [pull requests](../../pulls)
  so two people do not write the same thing.
- For anything larger than a fix, open an issue first and agree on the shape
  of it. A big pull request nobody expected is hard to take.
- By contributing you accept the [licence](LICENSE) and the
  [Code of Conduct](CODE_OF_CONDUCT.md).

## What this project takes

**Welcome:** fixes, tests, clearer wording in the game and in the docs,
accessibility, and content for the world (organisations, servers, files) that
fits the setting.

**Not taken:**

- Anything that moves a decision from the server into the browser. The server
  decides every outcome; the page shows state and sends commands. A change
  that lets the page decide is a change that lets a player decide.
- Anything that collects data about the people who play. The game asks for no
  e-mail address and keeps no addresses beyond short-lived rate limits.
- Anything the page fetches from another site: no fonts, no scripts, no
  analytics, no anti-bot service. An instance has to work with no outbound
  traffic at all.
- A weaker security control without a reason that stands up in review.

## Getting set up

You need Go (the version in `go.mod`), Node 24 for the client, and a
PostgreSQL to develop against. The quickest database is a container:

```bash
docker run -d --name darknode-dev-db -e POSTGRES_PASSWORD=postgres \
  -p 127.0.0.1:5432:5432 postgres:18.6-alpine
```

Then run the server:

```bash
export DARKNODE_DATABASE_URL="postgres://postgres:postgres@127.0.0.1:5432/postgres?sslmode=disable"
export DARKNODE_SECRET="$(openssl rand -base64 48)"
export DARKNODE_COOKIE_SECURE=false      # the dev client is plain HTTP
go run ./cmd/darknode serve
```

And the client, in another terminal:

```bash
cd web
npm ci --ignore-scripts
npm run dev
```

The page is then on <http://localhost:5173> and talks to the server through
Vite's proxy, so the browser sees one origin and the session cookie behaves as
it does in production.

## Trying it from another machine

A browser lets the game's page do what a sign-up and its commands need only
over HTTPS or on `localhost`, so an instance reached at an address of your
network — from a phone, a second computer, a test machine — needs a
certificate. `docker-compose.dev.yml` puts Caddy in front of the game, with a
certificate authority of its own. Set `.env` and `secrets/` up as
`docker-compose.yml` says, then add to `.env` the address the other machines
will use and the port to serve HTTPS on:

```bash
DARKNODE_DEV_HOST=192.168.1.20
DARKNODE_DEV_HTTPS_PORT=8443
```

and start both files together:

```bash
docker compose -f docker-compose.yml -f docker-compose.dev.yml up -d
```

The game is then on `https://192.168.1.20:8443`. Every browser warns about the
certificate the first time, as nobody but Caddy knows its authority, and going
on past the warning is enough. To be rid of it, copy the authority's
certificate out and trust it on your own machines:

```bash
docker compose -f docker-compose.yml -f docker-compose.dev.yml \
  cp caddy:/data/caddy/pki/authorities/local/root.crt darknode-dev-ca.crt
```

Whoever holds the authority's key, which stays in the `caddy-data` volume, can
stand in for any site to a machine that trusts it: trust it only on machines of
your own, and take it out again when you are done. This is for a network you
trust, never for the internet.

## Where things are

| Path               | What is in it                                             |
| ------------------ | --------------------------------------------------------- |
| `cmd/darknode/`    | The command: serving, migrating, invites, recovery codes  |
| `internal/config/` | Settings, read from the environment                       |
| `internal/store/`  | PostgreSQL: the schema, its migrations and the queries    |
| `internal/auth/`   | Password hashing, the sign-up puzzle, rate limits, codes  |
| `internal/game/`   | The game: the clocks, the simulation loop, runs, commands |
| `internal/server/` | HTTP: the API, sessions, the state stream                 |
| `internal/world/`  | The world catalogue and the loader that checks it         |
| `data/world/`      | The world itself, as data files                           |
| `web/`             | The browser client                                        |
| `e2e/`             | The browser test that walks a player's path               |

## How to write it

- One logical change per pull request, and no unrelated edits carried along.
- No dead code and no commented-out blocks.
- Go code is `gofmt`-formatted and passes `go vet ./...` and staticcheck.
- Every file Prettier reads is formatted with the one config at the root:
  run `npm ci --ignore-scripts && npm run format` there.
- Client code passes ESLint and type-checks with no errors.
- A new dependency needs its reason in the pull request. Every lockfile is
  committed.

### Tests

A test says what the code has to do, and it is there to catch the code where
it does not. Write it from the behaviour you want, not from what the code
happens to do today, and never relax one to make a red run green.

```bash
export DARKNODE_TEST_DATABASE_URL="postgres://postgres:postgres@127.0.0.1:5432/postgres?sslmode=disable"
go test ./...
npm ci --ignore-scripts && npm run format:check
cd web && npm run lint && npm run typecheck && npm run build
```

The tests that need a database make one of their own and drop it afterwards.
Without `DARKNODE_TEST_DATABASE_URL` they skip, which is fine on a laptop; CI
sets `DARKNODE_TEST_REQUIRE_DB`, so there a missing database fails the run.

The tokenizer that reads what a player typed has a fuzz target, because every
command goes through it. `go test ./internal/game` runs its seed corpus like
any test; to let it search for new input:

```bash
go test -run '^$' -fuzz FuzzTokenize -fuzztime 60s ./internal/game
```

The simulation loop carries a benchmark, since how much one tick costs decides
whether one loop can hold every player online:

```bash
go test -run '^$' -bench BenchmarkEngineStep ./internal/game
```

One test uses a browser. It starts the server against a real PostgreSQL, has
it serve the client you built, and walks the path a new player walks: sign up,
keep the recovery codes, start a run, read it, sign out and come back to it.
That is the check that catches the server, the database and the client
disagreeing — a client that asks for an endpoint the server does not have
type-checks, lints, and passes every test on either side of it.

```bash
cd web && npm ci --ignore-scripts && npm run build   # the test serves this
cd ../e2e && npm ci --ignore-scripts
npx playwright install chromium                      # once; about 200 MB

createdb darknode_e2e                                # it is written to for real
export DARKNODE_E2E_DATABASE_URL="postgres://postgres:postgres@127.0.0.1:5432/darknode_e2e?sslmode=disable"
npm test
```

Give it a database of its own, as above: it migrates the one it is handed and
leaves the accounts it made in it. Add to this test with every slice of the
game that a player can reach — it is meant to grow into the whole loop, and a
feature nobody can reach through it is a feature nobody can play.

### Commits

[Conventional Commits](https://www.conventionalcommits.org/), one topic per
commit, a single line:

```
feat: let a player see the servers they know
fix: stop the trace when the run ends
```

Commits must be signed.

## Writing securely

- Treat everything from the browser as untrusted, and check it on the server.
  The browser's copy of the state is for showing, never for deciding.
- Never log a password, a session token, a recovery code or an invite code.
  The codes are stored as HMACs; keep it that way.
- Never put a secret in the image, in a commit, or in a test fixture. If you
  commit one by accident, treat it as known to everyone, replace it, and
  report it privately.
- A change to the schema is a new migration file. Never edit one that has been
  applied: the server refuses to start against a database whose history does
  not match the build.
- The stage of the Dockerfile that ships carries no shell and no package
  manager. CI checks this, and the check is not to be relaxed.

### AI-assisted code

This project is built using AI coding tools, as the
[README](README.md#how-the-code-is-written-and-checked) says, and your
contribution may be too. Do not send output you cannot explain and defend in
review: read it, test it, and take responsibility for it.

## Sending the change

1. Branch from `dev`.
2. Make the change, with tests.
3. Open a pull request into `dev` and fill in the template.
4. CI has to pass before it is merged.

## Reporting a security problem

Do not open a public issue for one. See [SECURITY.md](SECURITY.md).
