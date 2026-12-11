{
  description = "OpenFanta: open fantacalcio data framework";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = nixpkgs.legacyPackages.${system};
        # graphify re-execs `update` under a bare python that can't import it; a pinned
        # PYTHONHASHSEED (what the re-exec is for) skips it.
        graphify = pkgs.symlinkJoin {
          name = "graphify-${pkgs.graphify.version}";
          paths = [ pkgs.graphify ];
          nativeBuildInputs = [ pkgs.makeWrapper ];
          postBuild = ''
            wrapProgram $out/bin/graphify --set PYTHONHASHSEED 0
          '';
        };
      in
      {
        devShells.default = pkgs.mkShell {
          packages = with pkgs; [
            go_1_26
            gopls
            golangci-lint
            gitleaks
            govulncheck
            graphify
            sqlc
            goose
            oapi-codegen
            postgresql_16
            gnumake
            jq
            nodejs_24
          ];
          shellHook = ''
            export GOTOOLCHAIN=local
          '';
        };
      });
}
