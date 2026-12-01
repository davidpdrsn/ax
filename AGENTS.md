# ax

`ax` is one Go CLI for David's misc automations. Add a subcommand here instead of making a new tool.

## Layout

- `cmd/ax/main.go` only calls `cli.Main`.
- `internal/cli` builds the command tree. `cli.go` lists every top-level command in `newRoot`. It also has the commands about ax itself: `skill` and `version`.
- `internal/cli/skill.md` is the guide that `ax skill` prints. `ax skill` appends the command list itself, built from the cobra tree.
- `internal/output` prints a result as JSON or as text.
- Put automations in `internal/commands/<group>`, one package per group. Each package exports `New() *cobra.Command`, and `newRoot` adds it.
- ax runs on macOS and on Linux servers, so every command works on both. Talk to services over their network APIs, not through macOS apps or `osascript`. `ax site` is the exception: sites need a server's tagged tailscaled and systemd, so it refuses to run on macOS.

## Rules for commands

Agents run these commands, so every command follows these rules:

1. Print the result with `output.Print`, so `--json` works. Write logs and progress to stderr with `cmd.ErrOrStderr()`.
2. Don't prompt when stdin isn't a terminal. Every prompt has a flag that skips it.
3. Set `Args` (such as `cobra.NoArgs` or `cobra.ExactArgs(1)`) and write a one-line `Short`. `ax skill` lists the `Short` of every command.
4. Return errors instead of exiting. `cli.Main` maps a usage error to exit code 2 and any other error to 1.
5. Take a `context.Context` from `cmd.Context()` and pass it to anything that runs a process or does I/O. Ctrl-C cancels it.

Add a third-party package when a command needs it, not before.

## Validation

Run `just check`. Run it on Linux too after a change that could depend on the system, such as on butbox (`ssh butbox`). It needs the dev shell (`nix develop`, or direnv with `.envrc`).

After changing `go.mod`, run `just fix-hash` to update `nix/vendor-hash`, then `just nix-build`.
