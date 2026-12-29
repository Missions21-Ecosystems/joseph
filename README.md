# Joseph

**Put your AI agents to work, and keep the throne.**

Joseph is a self-hosted home for your Claude Code sessions. See every one of them live, start new
ones, and answer the moment an agent needs you, all from one page on your own computer.

> Thou shalt be over my house, and according unto thy word shall all my people be ruled: only in
> the throne will I be greater than thou.
>
> — Genesis 41:40 (KJV)

![A session asking for approval, with its changes beside it](docs/screenshots/approve.png)

## Why the name

Pharaoh set Joseph over all the land of Egypt. Joseph ran the storehouses, appointed officers and
carried a fourteen-year plan through plenty and famine. He had great freedom to act, and he always
answered to the throne.

That is the right pattern for AI agents: real work, really delegated, under a person's authority.
Joseph coordinates; **you** decide. It never approves anything by itself.

**Delegated authority, coordinated execution, accountable stewardship.**

## What you get

- **Know who needs you.** A live board of every session and its subagents, on all your machines.
  The ones waiting on you come first, and the browser tab counts them.
- **Approve from one place.** Read the exact command or change, then approve it, or deny it and say
  what to do instead. Answer Claude's questions, or stop it.
- **Start and continue.** Choose a folder and a model, paste a screenshot, and go. Pick up past
  conversations where they ended.
- **See the work.** The conversation, the changes, the project's files in tabs, and your plan's
  usage, in panels you can resize or hide.
- **Remember it all.** Every session stays in the history for a year, or as long as you choose.
- **Yours.** One small Go program and an SQLite file. No account, no telemetry, no cloud of ours.

| | |
|---|---|
| ![The live board](docs/screenshots/board.png) | ![A file open beside its session](docs/screenshots/files.png) |
| ![A new session, with plan usage](docs/screenshots/new-session.png) | <img src="docs/screenshots/phone.png" alt="The narrow layout" width="260"> |

## See it in a minute

With Go installed, this opens Joseph with invented sessions. It runs no agents and reads none of
your files:

    make demo

## Status

**v0.3.1, an early release.** Joseph works with
[Claude Code](https://code.claude.com/docs) today. Starting and steering sessions works on the
computer Joseph runs on; other machines can be watched. [docs/ROADMAP.md](docs/ROADMAP.md) has what
comes next.

Joseph is an independent project. It is not made or endorsed by Anthropic.

## Run it

Needs Docker.

    make env            # creates .env with a random password and hook token
    make docker-build docker-up

Open http://localhost:10031 and sign in with `JOSEPH_PASSWORD` from `.env`.

On a Raspberry Pi, do the same there and set `JOSEPH_BIND=0.0.0.0` in `.env`, so your other
machines can reach it. It is plain HTTP: keep it on your own network and don't forward the port.
Joseph then only watches; it won't run sessions.

## Connect a machine

Do this on each machine where you use Claude Code. Inside a dev container, do it in the container.

    make install                                        # josephctl into ~/.local/bin
    josephctl connect -url http://raspberrypi.local:10031

It asks for `JOSEPH_HOOK_TOKEN`, checks that Joseph answers, then adds its hooks to
`~/.claude/settings.json`. Everything else in that file stays as it was, and a copy is kept
beside it. New sessions pick the hooks up. `josephctl disconnect` takes them out again.

### Add the sessions already there

    josephctl import

Joseph then also shows the sessions Claude Code still has on that machine, with their title,
project, branch, dates, last request and Claude's last words. Their earlier steps are not
included. Run it again whenever you like: it updates sessions and never adds one twice.

Claude Code normally deletes its own session files after 30 days (`cleanupPeriodDays` in its
settings), so import before then. Cloud sessions at claude.ai/code are not included.

`make dist` builds josephctl for other systems.

## Work with sessions from Joseph

On the computer Joseph runs on, once:

    josephctl runner install       # a service of your own user, on when you are signed in
    josephctl runner uninstall     # stops and removes it

Then, in **Agents**:

- **New Session**: choose the folder, the model and when Claude asks first, and type. Paste or drop
  photos into the box (5 at a time, 5 MB each).
- **Approve or Deny** each request, with words for Claude if you like, answer its questions, and
  **Stop** it.
- **Continue** a past conversation by typing in it. One that is still open in VS Code or a terminal
  must be closed there first.
- **Files** open as tabs beside the conversation, to read, not to edit. Files that usually hold
  passwords or keys, such as `.env`, aren't shown.
- **Usage** shows your plan's limits, as Claude Code's `/usage` reports them, and the tokens of the
  last 7 days on this computer.
- Drag the edges between panels to resize them, or past the end to hide them. Double-click resets.
  Ctrl+B and Ctrl+Alt+B show and hide the left and right one.

| When Claude asks | |
|---|---|
| Ask before commands and edits | The usual choice. It asks even where your Claude Code settings allow it. |
| Ask before commands | Edits go ahead. |
| Auto mode, my own settings | Claude Code's auto mode, with your own allow rules. |

At most 8 sessions run at once, and one unused for 2 hours is closed. You can continue it later.

## Keeping it safe

Whoever is signed in to Joseph can run commands as you, so:

- **Use it on a computer only you use.** Another account on the same computer can reach
  `localhost` too.
- **Sessions run only while Joseph is private.** If other computers can reach it, it only watches.
  Docker before version 28 may let others on your network reach ports published on `127.0.0.1`:
  use 28 or newer.
- **Trust is yours to give.** A project's own settings can run commands. In a folder you haven't
  trusted in Claude Code, marked "not trusted yet", Joseph starts Claude without them. To trust it,
  run `claude` there once and accept.
- **You see all of what you approve.** Requests are shown unmasked, with every option set.
- **Keep the hook token private.** It can't approve or start anything, but whoever has it can report
  invented sessions and requests, and read or take prompts on their way to the runner.
- Joseph answers only to local names and IP addresses. Behind a proxy, set `JOSEPH_HOST`.

To report a security problem, see [CONTRIBUTING.md](CONTRIBUTING.md#before-you-start).

## What leaves a machine

josephctl reads what Claude Code gives the hook and sends only: the folder and branch name, your
prompt and Claude's closing words (400 characters each), and one line per tool call, such as the
command's description or a file's name. `josephctl import` sends one summary per session. File
contents and command output are never sent. Text that looks like a password, token or key is masked
first, but an unusual secret could get through.

The runner works only with a Joseph on the same computer. For the Agents view it reads the
conversation, folder listings, changes and the files you open; Joseph shows these and doesn't store
them. What Claude says in sessions started or continued in Joseph is kept on their timeline.

If Joseph can't be reached, a hook gives up in under a second and the next ones stay quiet for
30 seconds. Claude Code carries on either way.

## Good to know

- After you approve a command in VS Code or a terminal, the card says "Needs you" until that command
  finishes. Claude Code doesn't report the approval itself.
- A session on a machine that was switched off leaves the board after a day, or when you press
  "Clear from the board" on its page.

## Develop

    make demo           # the pages, with invented sessions
    make check          # gofmt, vet, tests
    make run            # without Docker

[CONTRIBUTING.md](CONTRIBUTING.md) says how to help, [CLAUDE.md](CLAUDE.md) has the layout and
rules, and [docs/openapi.yaml](docs/openapi.yaml) the API.

## Contributors

Created by Anthony Master. Contributions are welcome.

## Licence

Copyright (C) 2026 Anthony Master and contributors.

Joseph is free software under the [GNU Affero General Public License, version 3](LICENSE)
(AGPL-3.0-only). You may use, study, share and change it. If you share a changed version, or let
others use one over a network, you must offer them its source under the same licence. It comes with
no warranty.

The bundled Datastar script is under its own
[MIT licence](internal/http/static/datastar.LICENSE.md).
