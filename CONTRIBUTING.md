# Contributing to Joseph

Thank you for helping. Bug reports, fixes, documentation and ideas are all welcome.

## Licence of contributions

Joseph is licensed under the [GNU Affero General Public License, version 3](LICENSE)
(AGPL-3.0-only). By contributing you agree that:

- your contribution is licensed under AGPL-3.0-only, the same terms as the rest of Joseph;
- you keep your copyright. There is no assignment and no separate agreement to sign;
- you wrote it, or have the right to submit it under these terms.

Say so by signing off each commit, which certifies the
[Developer Certificate of Origin 1.1](https://developercertificate.org/):

    git commit -s

This adds a `Signed-off-by` line with your name and email address. Both become public, so use an
address you are happy to share.

Code from elsewhere must have a licence that AGPLv3 can include, such as MIT, BSD, Apache-2.0 or
GPLv3. Name its source and keep its notices. Code under AGPL-incompatible or unknown terms can't be
accepted. If you used an AI tool, you are still the one who vouches for the result.

### If you run a changed version

Section 13 of the licence says that people who use your changed version over a network must be
offered its source. Every page of Joseph links to it: set `Source` in `internal/build/build.go` to
where your version's source can be found.

## Before you start

- **Bugs:** open an issue with what you did, what happened and what you expected. Include
  `josephctl version` and your Claude Code version.
- **Larger changes:** open an issue first. [docs/ROADMAP.md](docs/ROADMAP.md) lists what is still
  being decided.
- **Security problems:** don't open a public issue. Use "Report a vulnerability" on the
  repository's Security tab.

## Making a change

You need Go 1.26 or newer. Docker is only needed for the container.

    make demo     # the pages with invented sessions: runs no agents
    make check    # gofmt, vet and tests; must pass

1. Fork, and branch from the default branch.
2. For a bug, write the failing test first, then the fix.
3. Follow the layout and rules in [CLAUDE.md](CLAUDE.md). They are for people too. The main ones:
   pages are rendered on the server, dependencies point inward, and hooks never slow a session.
4. Update the README, `docs/openapi.yaml` and CHANGELOG.md where your change touches them.
5. Open a pull request that says what changes for the person using Joseph, and why. For the
   interface, add before and after screenshots.

### What won't be accepted

Joseph can run commands on a computer, so these stay:

- Joseph never approves anything by itself. A signed-in person does.
- The hook token can't start, steer or approve anything.
- Sessions can't be run while other computers can reach Joseph.
- No telemetry, and nothing sent to outside services.

## Keep private things out

Everything in a commit is public for good. Never include real session text, tokens, `.env` files,
databases, or names and paths from your own machine. Take screenshots from `make demo`, and use
invented names in tests.

## Be kind

Treat one another with patience and respect. Assume good faith, and criticise the code, not the
person.
