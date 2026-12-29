# Changelog

## v0.3.1 — 2026-12-28

- **Licence**: Joseph is now free software under AGPL-3.0-only. Every page links to its source.
- **Added** `make demo` (the pages with invented sessions), CONTRIBUTING.md, screenshots, and a new
  README.
- **Security**: a request for approval shows the whole command, unmasked, with every option set.
  Before, text made to look like a password could hide part of it.
- **Security**: folders not trusted in Claude Code are marked, and their sessions start without the
  project's own settings, hooks and MCP servers.
- **Security**: Changes no longer runs commands a repository's git configuration names, and leaves
  out files that usually hold passwords or keys. More such files are recognised, also through links.
- **Security**: control needs an address that is private for certain, unknown host names are refused
  (new: `JOSEPH_HOST`), password guesses are checked one at a time, and signing out ends the
  sign-in everywhere it was copied.
- **Changed**: built with Go 1.27 on Alpine 3.23. Everyone signs in once more.

## v0.3.0 — 2026-12-28

- **Added** control of sessions on the computer Joseph runs on: start one, send prompts and photos,
  approve, deny, answer, stop, close, and continue past conversations. `josephctl runner install`
  sets up the service that runs them. It stays off when other computers can reach Joseph.
- **Added** the Agents view, after VS Code's: sessions by folder, the conversation, files as tabs
  with coloured code, and Changes, Files and Usage beside it. Panels resize and hide.
- **Added**: the board lists recently closed sessions.
- **Changed**: conversations and opened files are now read through the runner and shown, not stored.
  Claude's words are kept for sessions Joseph runs.
- **Fixed**: Markdown marks no longer show in cards, a live page no longer risks being cut off
  after 10 seconds, and browsers fetch a changed style or script at once.
- New: `JOSEPH_NAME`, the runner endpoints in `docs/openapi.yaml`, and the chroma and goldmark
  libraries.

## v0.2.0 — 2026-12-28

- **Added** `josephctl import`: adds the sessions Claude Code already has on a machine to the
  history, and those open now to the board. Repeating it never adds one twice, and never
  overwrites what the hooks reported. New: `PUT /api/v1/sessions/{id}`, migration 0002.
- **Changed**: sessions are kept a year instead of 14 days. An existing `.env` keeps its own
  `JOSEPH_KEEP_DAYS`.
- **Added**: History has pages of 100, and a session's page shows its start date.

## v0.1.0 — 2026-12-28

First version, rebuilt from the "sessionboard" prototype.

- Live board of Claude Code sessions and their subagents, a page with a timeline for each, and
  a history.
- Everything is kept in SQLite, so a restart loses nothing (the prototype kept it in memory).
- `josephctl` connects a machine and is what its hooks run. It trims and masks events before
  sending them (the prototype sent whole payloads, file contents included), and keeps the token
  in its own file, not in Claude Code's settings.
- Separate password (people) and hook token (machines), with a sign-in page.
- Fixed from the prototype: a session whose subagents still run in the background no longer
  shows as finished; turns Claude starts by itself no longer replace your task; editor tags no
  longer show in prompts; worktrees show their repository's name.
