{
  description = "Download starred albums from a Subsonic server";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    {
      nixpkgs,
      ...
    }:
    let
      inherit (nixpkgs) lib;

      systems = nixpkgs.lib.systems.flakeExposed;

      forAllSystems =
        f:
        lib.genAttrs systems (
          system:
          f {
            inherit system;
            pkgs = nixpkgs.legacyPackages.${system};
          }
        );
    in
    {
      devShells = forAllSystems (
        { pkgs, ... }:
        {
          default = pkgs.mkShell {
            env.CGO_ENABLED = 0;

            packages = [
              pkgs.go
              pkgs.gotools

              # Formatters
              pkgs.treefmt
              pkgs.nixfmt
              pkgs.prettier
              pkgs.taplo
            ];
          };
        }
      );

      packages = forAllSystems (
        { pkgs, system, ... }:
        {
          default = pkgs.callPackage ./package.nix { };
        }
      );

      formatter = forAllSystems ({ pkgs, ... }: pkgs.treefmt);
    };
}
