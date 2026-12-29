# Roadmap

## Done

- v0.1.0: a live board of every session, with history.
- v0.2.0: the sessions from before Joseph.
- v0.3.0: starting, steering and approving sessions from Joseph, on the computer it runs on, and
  the Agents view. That settles two of the questions below: Joseph runs Claude Code itself, through
  a small runner on the machine (`josephctl runner`), and a person starts and approves everything.

## Before other computers or phones can steer sessions

Whoever can sign in can run commands on the machine, so one password over plain HTTP is not
enough. It needs HTTPS and a stronger sign-in, such as OpenID Connect. Until then
`Config.Control` is off unless Joseph listens on 127.0.0.1, and the runner refuses a Joseph
elsewhere.

## Next, to be decided with the owner

1. **What needs a person's yes?** Today everything except reading. Later perhaps: spending above a
   limit, pushing, deploying. The rule from the README is that Joseph stays answerable to a person.
2. **Where does the work come from?** Typed into Joseph, or read from a list such as GitHub issues.
3. **Many agents on one job**: splitting work up and following it as one thing.

Smaller steps:

- Tell your phone when a session needs you.
- Approve requests of sessions opened in VS Code or a terminal. A PermissionRequest hook can carry
  the decision back.
- Automations and Customizations, which VS Code's agent view has and this one leaves out.
