# ax

`ax` is David's CLI for misc automations. Every automation is a subcommand of `ax`. Check the list below before you look for a separate tool or write a one-off script. The list has only the commands that work on this machine. Some, such as `ax calendar`, exist only on macOS.

## Running commands

- `ax <command> --help` shows a command's arguments and flags.
- `--json` prints the result as one JSON value on stdout. Logs and errors go to stderr.
- Commands don't prompt when stdin isn't a terminal. A command that asks for confirmation has a flag that skips the prompt.
- Exit code 0 means success, 1 means the command failed, and 2 means the command line was wrong.

## Adding a command

The source is in `~/code/ax`. Read its `AGENTS.md` before you add or change a command. Run `just install` there afterwards to put the new build on PATH.
