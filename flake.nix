{
  description = "Flake command line thing development";

  inputs = {
    nixpkgs.url = "github:nixos/nixpkgs";
    flake-utils.url = "github:numtide/flake-utils";
    gomod2nix = {
      url = "github:tweag/gomod2nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs = { self, nixpkgs, flake-utils, gomod2nix }:
    let
      # Bumped by hand when a release tag is cut; see CLAUDE.md. Flakes cannot
      # see git tags at all (`self` exposes rev, never describe), so the number
      # has to be written down somewhere, and this is the only place it is.
      release = "1.0.14";

      # Appended so two builds from different commits never claim the same
      # version. `nix store diff-closures` compares name and version, so with a
      # constant version a release bump shows up in a system closure diff as
      # nothing at all -- which is how 1.0.13 -> 1.0.14 passed silently. Absent
      # on a dirty tree, where dirtyShortRev carries its own "-dirty" suffix.
      revision = self.shortRev or self.dirtyShortRev or "unknown";
    in
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = import nixpkgs {
          inherit system;
          overlays = [ gomod2nix.overlays.default ];
        };
        commandline_thing = pkgs.buildGoApplication {
          pname = "commandline_thing";
          version = "${release}-g${revision}";
          src = ./.;
          modules = ./gomod2nix.toml;
        };
      in
      {
        packages = {
          default = commandline_thing;
        };
        devShells.default = pkgs.mkShell {
          buildInputs = with pkgs; [
            go
            delve
            gopls
            go-tools
            gomod2nix.packages.${system}.default
          ];
        };
      }
    );
}
