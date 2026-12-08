<div align="center">
    <img src="web/public/icon.png" alt="DarkNode logo" width="128">
<br /><br />

# DarkNode

A self-hosted hacking simulator for the browser: break in, cover your tracks, outrun the trace.

<br />

[![License](https://img.shields.io/github/license/whiteravens20/darknode)](LICENSE)
[![Test](https://github.com/whiteravens20/darknode/actions/workflows/test.yml/badge.svg)](https://github.com/whiteravens20/darknode/actions/workflows/test.yml)
[![CodeQL](https://github.com/whiteravens20/darknode/actions/workflows/codeql.yml/badge.svg)](https://github.com/whiteravens20/darknode/actions/workflows/codeql.yml)
[![OpenSSF Scorecard](https://api.securityscorecards.dev/projects/github.com/whiteravens20/darknode/badge)](https://scorecard.dev/viewer/?uri=github.com/whiteravens20/darknode)

</div>

DarkNode is a game in the line of _Uplink_ and _Hacker Evolution_. You are an
agent with one computer and a list of addresses. You take contracts, break
into the machines of invented organisations, take, change or destroy what you
were paid to, plant what a client hands you, clear your traces, and get out
before anyone works out where you are.
Everything you break into is fiction, and it lives on the server you or
somebody else runs.

> **Early development.** There is no release yet. What works today is the
> core of the game: contracts that pay for taking or destroying a file, for
> changing a record or for framing somebody, a route through relays, the layers
> a program opens one by one, a trace that comes down the route while you work,
> logs to clear on every hop, and an investigation that follows what you left
> behind. More kinds of work, the darknet, the stock market and the story come
> later.

## Features

- **Panels to click, a map and a terminal.** Panels on the left hold the
  servers you know, the connection you are on, the files and the log of the
  server at the other end, the contracts on offer, your accounts, the programs
  and what is on your gateway, with buttons for what you would otherwise type.
  On the right a map shows where the servers stand, above the terminal, where
  a click shows its command. The borders between them can be dragged, and stay
  where you leave them.
- **A world shared by everyone on the instance.** The organisations, their
  machines and their files are data files in this repository, the same for
  every player; what you do to the world is yours alone.
- **A server that decides everything.** Timers, outcomes and dice rolls run on
  the server. Opening the browser's tools shows you the page, not the game.
- **Accounts without e-mail.** You get recovery codes instead. Sign-ups are
  held back by a puzzle your browser works out, not by a service somewhere
  else.
- **Nothing fetched from anywhere else.** No fonts, no scripts, no analytics.
  An instance works with no outbound traffic at all.

## Install

You need Docker with the Compose plugin.

```bash
git clone https://github.com/whiteravens20/darknode
cd darknode

# The two secrets live in files, so they stay out of the environment.
mkdir -p secrets
openssl rand -base64 32 > secrets/db_password
openssl rand -base64 48 > secrets/server_secret
chmod 700 secrets && chmod 444 secrets/db_password secrets/server_secret

cp .env.example .env     # read it: the port, who may register, HTTPS
```

The settings are listed in [.env.example](.env.example), and what to watch out
for when hosting is in [SECURITY.md](SECURITY.md#for-whoever-runs-an-instance).

## Run

```bash
docker compose up -d
```

That pulls the image the `.env` names. There is no release yet, so what you
run is a snapshot built on demand: `edge` is the one built from `main` and
given to the testers, `dev` the newest build of the branch the work happens
on, and `edge-<sha>` or `dev-<sha>` one exact build to hold still. The
snapshot of `main` is published only when a vulnerability scan of that exact
image has passed
([docker-snapshot.yml](.github/workflows/docker-snapshot.yml)). To build it
yourself instead, `docker compose build`.

The game is then on <http://localhost:8080>. It is published on the loopback
address: put a reverse proxy with TLS in front before anyone else reaches it,
and leave `DARKNODE_COOKIE_SECURE` at `true` when you do.

To keep it to people you invite, set `DARKNODE_REGISTRATION=invite` and make
codes:

```bash
docker compose exec game /darknode invite -n 5
```

## Play

Make an agent, **save the recovery codes it gives you** — they are shown once
and they are the only way back into the account — and you are at a terminal.
Once a run starts, panels on the left show the servers you know and the
connection you are on, with buttons to probe, route through, connect to and
break into them, and then to read, copy and destroy the files you find, change
the records among them, plant the evidence a client sends, and clear the log
behind you. A map above the terminal draws the servers where they stand, with
your route across it. The contracts, the bank and the shop are in the panels
too.

```
help              what you can type
run new           start a run: a gateway, a little money, five programs
status            what you have
missions          the work on offer, and what it pays
servers           the addresses you know
about             licence and source
```

The world has a practice machine with nothing on it that matters, and a
handbook server to read. Start there.

## Build it yourself

You need Go (the version in `go.mod`), Node 24 and a PostgreSQL. The steps are
in [CONTRIBUTING.md](CONTRIBUTING.md#getting-set-up).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) and the
[Code of Conduct](CODE_OF_CONDUCT.md). Content for the world is as welcome as
code.

## Security

See [SECURITY.md](SECURITY.md) for how to report a problem privately, what
counts as one, and the controls the project keeps.

## Trademarks and other games

_Uplink_ is a trademark of Introversion Software. _Hacker Evolution_ is a
trademark of exosyphen studios. DarkNode is not affiliated with, endorsed by
or connected to either of them, nor to anyone else named on this page.

Those games are mentioned to say what kind of game this is and nothing more.
DarkNode shares no code, assets, text or data with them: it was written from
nothing, and everything in it is the work of this project's contributors
under the licence below. Every organisation, person, machine and address in
the game is invented; any resemblance to a real one is accidental, and the
addresses are taken only from ranges reserved for documentation and private
networks, so none of them belongs to anybody.

## How the code is written and checked

DarkNode is built using AI coding tools. The maintainer decides what gets built
and is responsible for everything that is merged. The project relies on checks
that anyone can inspect, and before the first release is published a group of human
testers will try the release candidate at the maintainer's request. The
project is in early development, has no release yet, and has had no
independent security review.

**What a change goes through**

Every change to `main` and `dev` goes through
[test.yml](.github/workflows/test.yml), on its pull request or its push: the
server is checked for formatting and tidy module files, vetted, built, and its
tests run with the race detector against a real PostgreSQL, so the tests that
are about the schema really meet one; every file Prettier reads, the docs and
the workflows included, is checked against one formatting config; the client is
linted with ESLint, type-checked and built; a browser plays against the
server, a real PostgreSQL and the built client — the path a new player walks
(sign up, keep the recovery codes, start a run, break into the practice
machine, sign out and come back to it); two break-ins through a relay, a
contract done with the logs cleared on the target and the relay, until it
pays, and a file taken from a bank with the logs left standing, until a fine
arrives; the same with no relay in the way, until an arrest ends the run, and
the screen that says how it ended stays through a reload until a new run
starts, on a clean terminal; a sign-up with an invite on an instance that takes
only invites; one with the hidden trap field filled in, which is refused; one
over plain HTTP, which says why no account can be made there; the terminal
itself, where the keyboard stays in the command line after a command and a
selection on the screen survives to be copied; and the panels beside it, where
a click on a server, a layer, a program, a file, the log, a contract or the shop
sends the command a player would type, printed in the terminal and kept in its
history, without taking the keyboard from a line being typed, a file read from
the panel opens there, a record read there has its fields changed in place, a
value the server refuses stays in the form with the reason, a change typed in
the terminal closes what the panel showed, evidence sent with a contract to
frame somebody is planted from the panel in a directory the player picks, and
destroying a file, dropping a contract or spending money asks first; and the
map above the terminal, which draws the known servers, the route and the
connection, names a server with the pointer on it, and where a server is
picked with the mouse or the keyboard, its card opening beside it without
covering any other server and put away with a click on the empty map, its own
button or Esc; and the borders between the panels, the
map and the terminal, which move with the mouse or the arrow keys, stop before
a part gets too small and stay where they were left through a reload; and the
sounds, made in the browser for keys and buttons, good and bad news and a trace
coming closer, and silenced by a switch that is kept; and the gateway, where a
copy stays until it is deleted, which asks first — so a client that asks the
server for something it does not have cannot pass; and the image is built and
then checked to hold no shell and no package manager and not to run as root.
[security.yml](.github/workflows/security.yml) runs govulncheck and staticcheck
on the server, `npm audit` and a signature check on the client's packages, the
formatter's and the browser test's, Trivy over the tree and over the image, and
two checks that every action is pinned to the commit of the version named
beside it, and zizmor over the workflows themselves.
[codeql.yml](.github/workflows/codeql.yml) analyses the Go and the
TypeScript. test.yml also runs daily, because the tests carry clocks and a date
passing can turn them red with nothing changed in the repository; security.yml
and codeql.yml run weekly, so a vulnerability published after a change still
surfaces. Commits are signed.

**What the maintainer decided and read**

The design decisions were the maintainer's: that the server decides every
outcome rather than the browser, that the world is an authored catalogue
shared by everyone on an instance, that accounts need no e-mail address and
are recovered with one-time codes, that sign-ups are held back by a
proof-of-work computed in the browser rather than by a third-party service,
and that the image that ships carries no shell and no package manager. The
maintainer reads every change to the code that decides who gets in and as
whom — `internal/auth/` and the session, registration and sign-in handlers in
`internal/server/` — line by line before it is merged.

If something looks wrong, open an issue. For a vulnerability, follow
[SECURITY.md](SECURITY.md).

## License

[GNU Affero General Public License, version 3](LICENSE) (AGPL-3.0-only), with
one additional term in [NOTICE](NOTICE) — © White Ravens
