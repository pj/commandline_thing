# commandline_thing — notes for agents

## Project links

- Nextcloud Tasks: tag `Project-CommandLineThing` in the list "Combined" (the `nextcloud-tasks`
  MCP server). Filter by this tag for this project's tasks, and give it to any task you create
  for this project. Other tags in that list belong to other projects or the owner's personal
  life: leave those tasks alone.
- No earlier Claude conversations were found for this project on the Mac.

## Building and testing

Go, built with gomod2nix; it builds and runs natively on this Linux VM (no Mac needed):

    nix develop --command go test ./...
    nix build                     # what the dotfiles prompt config consumes

- `result` is committed to the repo (a symlink into /nix/store). `nix build` rewrites it, so
  don't commit that change by accident.
- The whole suite passes on this Linux VM as of 2026-12-18. The tmux tests in
  `pkg/watch_test.go` used to fail here; what they need to stay portable:
  - `attachTmuxClient` goes through `scriptArgs`, because util-linux `script` wants
    `script -qec "<cmd>" /dev/null` while BSD/macOS wants `script -q /dev/null <cmd>...`.
  - `startTmuxTestServer` passes `-f /dev/null`. Without it the throwaway server loads the
    owner's real `~/.tmux.conf`, whose `run-shell -b "commandline_thing watch 5"` starts a
    second watcher that claims `WatcherPIDOption` first and makes
    `TestWatchExitsWhenWatcherAlreadyRunning` fail its first `require.True`.
  - Sockets come from `testSocket(t)` (pid + test name). A socket shared across tests gets
    reused while the previous test's `kill-server` is still tearing it down, which surfaces as
    "server exited unexpectedly" from `new-session`.
- A change here only reaches the prompt after a new release tag and two bumps, in this order:
  1. Bump `release` in `flake.nix` to the new number, commit, then tag that commit
     (lightweight, `git tag 1.0.x` in this colocated repo) and push the tag. The package
     version is `${release}-g${revision}`: flakes cannot read git tags, so `release` is the
     only record of the number, and the appended short rev means a forgotten bump still
     produces a distinct version rather than a silent no-op in a closure diff.
  2. dotfiles bumps `commandline_thing.url = ...?ref=1.0.x` in **both** `nix/flake.nix` and
     `nixos/flake.nix`, then `nix flake update commandline_thing` in each of those dirs.
  3. The `remote` VM is not built from dotfiles directly: it comes from `remote/` in the
     private infra repo (`~/Projects/self_hosted/infra`), which pins
     `dotfiles.url = "github:pj/dotfiles?dir=nix"` and takes this project via
     `commandline_thing.follows = "dotfiles/commandline_thing"`. So the dotfiles bump must be
     pushed, then `nix flake update dotfiles` in `infra/remote`, then
     `scripts/remote-deploy.sh`. Its build uses `--no-write-lock-file`, so it will not re-lock
     on its own. `nixos-rebuild switch` on the VM throws by design: `/etc/nixos` is a stub.
