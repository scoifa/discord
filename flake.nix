{
  description = "SCOIFA Discord community bot and guild provisioner";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.11";

  outputs =
    { self, nixpkgs }:
    let
      inherit (nixpkgs) lib;
      forSystems = lib.genAttrs [
        "x86_64-linux"
        "aarch64-linux"
      ];
    in
    {
      packages = forSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        {
          default = pkgs.buildGo126Module {
            pname = "scoifa-discord-bot";
            version = "0.1.0";
            src = lib.fileset.toSource {
              root = ./.;
              fileset = lib.fileset.unions [
                ./cmd
                ./examples
                ./internal
                ./go.mod
                ./go.sum
              ];
            };
            vendorHash = "sha256-BiMrQcgFIx9QMKva5K5fg6zJyAT9gTYRd5kOecUO+CM=";
            subPackages = [
              "cmd/guildctl"
              "cmd/scoifa-bot"
            ];
            checkPhase = ''
              runHook preCheck
              go test ./...
              runHook postCheck
            '';
            ldflags = lib.optional (
              self ? rev
            ) "-X=github.com/scoifa/discord/internal/buildinfo.Revision=${self.rev}";
            env.CGO_ENABLED = "0";
            meta.license = lib.licenses.mit;
            meta.mainProgram = "scoifa-bot";
          };

          dockerImage = pkgs.dockerTools.buildLayeredImage {
            name = "scoifa-discord-bot";
            tag = "0.1.0";
            contents = [
              self.packages.${system}.default
              pkgs.cacert
            ];
            config = {
              Entrypoint = [ "/bin/scoifa-bot" ];
              WorkingDir = "/data";
              User = "65532:65532";
              Env = [ "SSL_CERT_FILE=/etc/ssl/certs/ca-bundle.crt" ];
            };
          };
        }
      );

      devShells = forSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        {
          default = pkgs.mkShell {
            packages = [ pkgs.go_1_26 ];
            GOTOOLCHAIN = "local";
          };
        }
      );

      formatter = forSystems (system: nixpkgs.legacyPackages.${system}.nixfmt-tree);
      nixosModules.default = import ./nixos.nix self;
    };
}
