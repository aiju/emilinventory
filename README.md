# emilinventory

A small home inventory. Every thing gets a 5-digit ID (never reused; containers get tidy
numbers from 10000–10999, items start at 11000) and
can live inside a container, which is itself a thing, so nesting goes as deep as you like.
Things can be found by searching, by scanning their QR label, or by scanning the barcode
already printed on them (EAN/UPC/ISBN…).

- **Find**: search by any part of a name, description or note. Results show where things are.
- **Scan**: point the camera at a label or barcode to open that thing.
- **Stow** (on a container's page): scan things one after another to put them in that
  container. Unknown barcodes start a new item, pre-filled from Open Library / Google Books /
  Open Food/Products Facts / UPCitemdb. Scanning a container asks before nesting it.
- **Labels**: QR + ID (+ name) labels for the Brother QL-810W, printed directly: a small print
  helper on the home network (`inventory-printer`, see `docs/PRINTER.md`) sends them to
  the printer, which reports the loaded roll (incl. black/red 62 mm tape). Falls back to the system print dialog, PDF or PNG.
- **History**: every change is kept with who made it (device or Claude), except photos.
- **Claude**: an MCP server at `/mcp`, with OAuth (passkey login) for claude.ai, the Claude
  apps and Claude Code, or plain bearer tokens.

## Layout

```
cmd/emilinventory   main: serve / enroll / backup
internal/store      SQLite schema + migrations, items, history, search, photos, auth tables
internal/auth       passkeys (WebAuthn) and browser sessions
internal/oauth      OAuth 2.1 server for MCP clients (PKCE, DCR, client metadata documents)
internal/mcpserver  MCP tools
internal/api        JSON API for the web UI
internal/lookup     public barcode databases
internal/label      label rendering (PNG/PDF) and roll sizes
internal/ql         Brother QL raster driver (network, status)
internal/printq     print queue (server side)
internal/printagent the print helper; cmd/inventory-printer builds it on its own
web/                Svelte frontend, embedded into the binary from web/dist
nix/module.nix      NixOS module
```

Item fields are defined in one list in `internal/store/fields.go`. Adding a field there is
all it takes: values are stored as JSON, and the UI, API, MCP tools and history pick it up.

## Development

```bash
cd web && npm install && npm run build && cd ..
go run ./cmd/emilinventory -data ./data -base-url http://localhost:8080
```

The first start prints a link for setting up a passkey. `emilinventory enroll` prints a new
one at any time. For frontend work, run `npm run dev` in `web/` (it proxies to the Go server on
:8080) and start the server with `-base-url http://localhost:5173`.

Tests: `go test ./...` and `cd web && npm run check`.

Labels draw Chinese/Japanese/Korean names with Noto Sans CJK. The Nix build
sets that up; with a plain `go build`, point `EMILINV_LABEL_FONT_CJK` at a
static (non-variable) CJK font, e.g. `NotoSansCJK-Medium.ttc`.

## Deployment (NixOS)

```nix
# flake.nix of your system
inputs.emilinventory.url = "github:aiju/emilinventory";
inputs.emilinventory.inputs.nixpkgs.follows = "nixpkgs";

# configuration
imports = [ inputs.emilinventory.nixosModules.default ];
services.emilinventory = {
  enable = true;
  baseURL = "https://inv.aiju.de";   # goes into the QR codes: don't change it later
  listen = "127.0.0.1:8080";
};
services.caddy.virtualHosts."inv.aiju.de".extraConfig = "reverse_proxy 127.0.0.1:8080";
```

Then `sudo emilinventory-enroll` prints the passkey setup link. Data lives in
`/var/lib/emilinventory` (`inventory.db` + `photos/`). A daily snapshot of the database goes into
`/var/lib/emilinventory/backups`; back up the whole directory off-site.

Redeploying: `nix flake update emilinventory && nixos-rebuild switch`. Migrations run on
start, after writing a copy of the database next to it.

When Go or npm dependencies change, `vendorHash` / `npmDepsHash` in `flake.nix` must be updated:
set the hash to `""`, run `nix build`, and copy the hash from the error message.
