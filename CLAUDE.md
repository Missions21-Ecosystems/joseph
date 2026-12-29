# CLAUDE.md — Joseph

Joseph is an orchestrator for AI agents, under a person's authority (Genesis 41:40). It shows every
Claude Code session live and, on its own computer, runs sessions a person starts and approves. Read
`docs/ROADMAP.md` before adding anything that acts.

## Layout

Dependencies only point inward:

    cmd/josephd    → internal/http → internal/app → internal/domain
    cmd/josephctl  → internal/infra/claudehook    → internal/domain
                   → internal/infra/runner
                     internal/infra/sqlite implements internal/app/ports.go

| Package | What it holds |
|---|---|
| `internal/domain` | `Session.Apply` folds an event into a session (all state rules), masking, prompt clean-up. Standard library only, no I/O. |
| `internal/app` | `SessionService` (what is known), `ControlService` (what people ask of runners, in memory only); every port in `ports.go`. |
| `internal/infra/runner` | Runs claude processes on the host and reads what the Agents view shows. |
| `internal/infra/claudehook` | Claude Code's hook JSON → `domain.Event`, its session files → `domain.Past`, and editing its settings.json. |
| `internal/infra/sqlite` | Storage. TEXT columns, fixed-width UTC timestamps, one connection. |
| `internal/http` | Package `httphandler`: event API, sign-in, pages, streams. |

## Rules

- **Pages are server-rendered** (`html/template`). No SPA. Datastar only replaces a page's live
  part over SSE, with the same fragment the page uses. Changes are form posts and a redirect.
- **`josephctl hook` always exits 0 and prints nothing.** It runs on every tool call: it must not
  slow, block or feed text to a session.
- **Running sessions is remote code execution.** Keep all of these: only a signed-in person can start
  or steer (the hook token can't); control is off unless Joseph listens on 127.0.0.1; the runner
  refuses a Joseph on another machine; folders must be on the runner's list; requests are settled
  once; Joseph never approves anything itself; a request is shown whole and unmasked; folders not
  trusted in Claude Code (`trust.go`) start with `--setting-sources user`; requests for unknown
  host names are refused.
- Run git only through `runGit`, which stops a repository's configuration from running commands.
- **Hooks trim on the machine, not the server.** New fields go through `claudehook.Decode` and
  `Event.Normalize`. Hooks never send file contents, tool output or transcripts.
- **Looks** (conversation, files, changes, usage) are read by the runner on request, shown and never
  stored. Files are opened through `os.Root`, and `holdsSecrets` names those that aren't shown.
- The runner speaks Claude Code's stream-json with `--permission-prompt-tool stdio`, which is what
  the Agent SDK uses but isn't in the CLI's docs. After a Claude Code update, try approve, deny,
  answer and stop once.
- Claude Code's session files have no documented format: read them leniently, and leave blank what
  isn't found.
- State changes belong in `Session.Apply` (or `Session.Import`), with a test in `session_test.go`.
- Hook fields come from https://code.claude.com/docs/en/hooks.md. Check there; they change often.
- The API is `docs/openapi.yaml`; update it with the code.
- Bugs: write the failing test first.
- Static files are linked with `?v=<hash of all of them>` (the `asset` function). The security policy
  forbids inline styles and scripts, `style="…"` included.
- In templates, put values into `data-on:…` only, where html/template escapes them for JavaScript. It
  doesn't in `data-init`, `data-show` or `data-class`: constants or `esc` there.

## Working here

- `make check` before committing. Local: http://localhost:10031, container `joseph-joseph-1`.
- After a code change: `make docker-build docker-up`; for josephctl also `make install` and
  `systemctl --user restart joseph-runner` (ends the sessions Joseph runs).
- Every version commit updates CHANGELOG.md and README's status, and gets an annotated tag vX.Y.Z.
- Never commit `.env`, a database, or anything from `tmp/`. The repository is meant to be public: no
  real session text, project names, paths or people in tests, docs or messages. Screenshots come
  from `make demo` (`tools/demo`).
