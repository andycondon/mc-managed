{
  description = "What it takes to build and test mc-managed";

  # flake.lock holds the exact versions, and `nix flake update` moves them.
  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { nixpkgs, ... }:
    let
      systems = [ "aarch64-darwin" "aarch64-linux" "x86_64-linux" ];
      forEachSystem = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      # `nix develop` opens a shell with these and a C compiler, which the race
      # detector needs. The linter and restic aren't here, since tools/ pins them.
      # Docker isn't either: it has to be running on the machine.
      devShells = forEachSystem (pkgs: {
        default = pkgs.mkShell {
          packages = [
            pkgs.git
            pkgs.gnumake
            pkgs.go
            pkgs.jq # tools/test.sh lists the slowest tests with it
            pkgs.perl # shasum, for the release's checksums
            pkgs.python3 # tools/pictures.py
          ];
        };
      });
    };
}
