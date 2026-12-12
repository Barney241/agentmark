{
  description = "agentmark: workshop benchmark server and participant CLI";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    nixpkgs-intel-darwin.url = "github:NixOS/nixpkgs/nixpkgs-26.05-darwin";
  };

  outputs =
    {
      self,
      nixpkgs,
      nixpkgs-intel-darwin,
    }:
    let
      lib = nixpkgs.lib;
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      nixpkgsFor = system: if system == "x86_64-darwin" then nixpkgs-intel-darwin else nixpkgs;
      forAllSystems = f: lib.genAttrs systems (system: f (nixpkgsFor system).legacyPackages.${system});
      goFor = pkgs: if lib.versionAtLeast pkgs.go.version "1.27" then pkgs.go else pkgs.go_1_27;
      commit = self.shortRev or self.dirtyShortRev or "dirty";
      goSource = lib.fileset.toSource {
        root = ./.;
        fileset = lib.fileset.difference ./. (
          lib.fileset.unions [
            ./flake.nix
            ./flake.lock
            ./README.md
            ./docs
            ./npm
            ./.github
          ]
        );
      };
      goBinary =
        pkgs: name:
        (pkgs.buildGoModule.override { go = goFor pkgs; }) {
          pname = name;
          version = "dev";
          src = goSource;
          vendorHash = "sha256-2wjSWTlepseMg+WFRN78MwC9pudCU/dViZWQrfBMTZo=";
          subPackages = [ "./cmd/${name}" ];
          env.CGO_ENABLED = 0;
          ldflags = [
            "-s"
            "-w"
            "-X main.version=dev"
            "-X main.commit=${commit}"
          ];
          doCheck = false;
          meta = {
            homepage = "https://github.com/Barney241/agentmark";
            license = pkgs.lib.licenses.mit;
            mainProgram = name;
          };
        };
    in
    {
      packages = forAllSystems (pkgs: {
        default = goBinary pkgs "agentmark";
        agentmark = goBinary pkgs "agentmark";
        agentmarkd = goBinary pkgs "agentmarkd";
      });

      apps = forAllSystems (pkgs: {
        default = {
          type = "app";
          program = lib.getExe self.packages.${pkgs.stdenv.hostPlatform.system}.default;
          meta.description = "agentmark participant CLI";
        };
      });

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = [
            (goFor pkgs)
            pkgs.gnumake
            pkgs.git
            pkgs.docker-client
          ];
        };
      });

      formatter = forAllSystems (pkgs: pkgs.nixfmt);
    };
}
