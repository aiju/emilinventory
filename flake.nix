{
  description = "emilinventory: a small home inventory";

  inputs.nixpkgs.url = "https://channels.nixos.org/nixos-unstable/nixexprs.tar.xz";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAll = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      version = "0.1.0-${self.shortRev or self.dirtyShortRev or "dev"}";
    in
    {
      packages = forAll (pkgs: rec {
        # Fallback font for Chinese/Japanese/Korean names on labels: just the
        # one file the server uses (the whole package is much bigger).
        label-font-cjk = pkgs.runCommand "noto-sans-cjk-medium" { } ''
          mkdir -p $out
          cp ${pkgs.noto-fonts-cjk-sans-static}/share/fonts/opentype/noto-cjk/NotoSansCJK-Medium.ttc $out/
        '';

        web = pkgs.buildNpmPackage {
          pname = "emilinventory-web";
          inherit version;
          src = ./web;
          npmDepsHash = "sha256-PbfKzfc0I2gzbsYFzIYLawkNSyi9i1nlcPo1vbTZpVE=";
          installPhase = ''
            runHook preInstall
            cp -r dist $out
            runHook postInstall
          '';
        };

        emilinventory = pkgs.buildGoModule {
          pname = "emilinventory";
          inherit version;
          src = pkgs.lib.cleanSourceWith {
            src = ./.;
            filter = path: type: !(pkgs.lib.hasInfix "/web/node_modules" path);
          };
          vendorHash = "sha256-MsUtZ97G/g3LfIIaitLuYtuatCPmSKfgN9fMWs1fAOQ=";
          subPackages = [ "cmd/emilinventory" ];
          preBuild = ''
            rm -rf web/dist
            cp -r ${web} web/dist
            chmod -R u+w web/dist
          '';
          ldflags = [
            "-s"
            "-w"
            "-X main.version=${version}"
            "-X github.com/aiju/emilinventory/internal/label.defaultCJKFont=${label-font-cjk}/NotoSansCJK-Medium.ttc"
          ];
          env.CGO_ENABLED = 0;
          meta.mainProgram = "emilinventory";
        };

        default = emilinventory;

        # The print helper on its own (no server, no web UI), for the machine
        # next to the printer. The -linux-* variants cross-compile static
        # binaries for a NAS from any machine, e.g. a Mac:
        #   nix build .#printer-helper-linux-amd64
        printer-helper = emilinventory.overrideAttrs (old: {
          pname = "inventory-printer";
          subPackages = [ "cmd/inventory-printer" ];
          # The helper gets finished label images from the server: no fonts needed.
          ldflags = [
            "-s"
            "-w"
            "-X main.version=${version}"
          ];
          preBuild = "";
          doCheck = false;
          # Cross builds land in bin/<os>_<arch>/; always put it in bin/.
          postInstall = ''
            for d in $out/bin/*_*/; do
              if [ -d "$d" ]; then mv "$d"* $out/bin/ && rmdir "$d"; fi
            done
          '';
          meta = old.meta // { mainProgram = "inventory-printer"; };
        });
        printer-helper-linux-amd64 = printer-helper.overrideAttrs (old: {
          env = old.env // {
            GOOS = "linux";
            GOARCH = "amd64";
          };
        });
        printer-helper-linux-arm64 = printer-helper.overrideAttrs (old: {
          env = old.env // {
            GOOS = "linux";
            GOARCH = "arm64";
          };
        });
      });

      nixosModules.default = import ./nix/module.nix self;

      devShells = forAll (pkgs: {
        default = pkgs.mkShell {
          packages = [
            pkgs.go
            pkgs.nodejs
          ];
        };
      });
    };
}
