{
  description = "ax, one CLI for misc automations";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = {
    self,
    nixpkgs,
    flake-utils,
  }:
    flake-utils.lib.eachDefaultSystem (system: let
      pkgs = import nixpkgs {inherit system;};
      version = self.shortRev or self.dirtyShortRev or "dev";

      ax = pkgs.buildGoModule {
        pname = "ax";
        inherit version;
        src = self;
        subPackages = ["cmd/ax"];
        # `just fix-hash` updates this file after a dependency change.
        vendorHash = pkgs.lib.fileContents ./nix/vendor-hash;
        ldflags = ["-s" "-w" "-X github.com/davidpdrsn/ax/internal/cli.version=${version}"];
      };
    in {
      packages.default = ax;

      apps.default = {
        type = "app";
        program = "${ax}/bin/ax";
      };

      devShells.default = pkgs.mkShell {
        packages = with pkgs; [
          go
          gopls
          gotools
          golangci-lint
          delve
          just
        ];
      };
    });
}
