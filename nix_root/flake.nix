{
  description = "Buck2 study environment with bash and bats";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = nixpkgs.legacyPackages.${system};
      in
      {
        devShells.default = pkgs.mkShell {
          buildInputs = with pkgs; [
            bash
            bats
          ];

          shellHook = ''
            echo "Bash version: $(bash --version | head -n1)"
            if [[ $(bash --version | head -n1 | grep -o '[0-9]\+\.[0-9]\+' | head -n1 | cut -d. -f1) -ge 4 ]]; then
              echo "✓ Bash 4.x+ is available"
            else
              echo "⚠ Warning: Bash version may be older than 4.x"
            fi
          '';
        };

        # hello 環境 - 追加パッケージ
        devShells.hello = pkgs.mkShell {
          buildInputs = with pkgs; [
            bash
            bats
            hello
            cowsay
          ];

          shellHook = ''
            echo "🌟 Hello environment loaded!"
            echo "Available commands: hello, cowsay"
            hello --version
          '';
        };

        # nodejs 環境 - Node.js 開発用
        devShells.nodejs = pkgs.mkShell {
          buildInputs = with pkgs; [
            bash
            bats
            nodejs
            yarn
          ];

          shellHook = ''
            echo "🚀 Node.js environment loaded!"
            echo "Node.js version: $(node --version)"
            echo "Yarn version: $(yarn --version)"
          '';
        };
      }
    );
}
