# Deploying emilinventory

Notes for whoever sets this up on a NixOS host, written with a microvm.nix
setup in mind (the app runs in a guest VM, TLS terminates in front of it).

## What it is

A single Go binary (web UI embedded) with a SQLite database and a photos
directory. The flake at `github:aiju/emilinventory` provides:

- `packages.<system>.default`: the binary
- `nixosModules.default`: a NixOS module (`services.emilinventory`)

```nix
inputs.emilinventory.url = "github:aiju/emilinventory";
inputs.emilinventory.inputs.nixpkgs.follows = "nixpkgs";
```

The module goes into the guest's NixOS config:

```nix
imports = [ inputs.emilinventory.nixosModules.default ];
services.emilinventory = {
  enable = true;
  baseURL = "https://inv.aiju.de";  # public URL; printed into QR labels, must never change
  listen = "0.0.0.0:8080";          # default 127.0.0.1:8080; must be reachable by the proxy
  dataDir = "/var/lib/emilinventory"; # default
  backup.enable = true;              # default: daily DB snapshot into dataDir/backups, keeps 14
};
networking.firewall.allowedTCPPorts = [ 8080 ];  # only if the proxy is outside the guest
```

## Requirements

1. **Public HTTPS at `https://inv.aiju.de`.** TLS terminated by a reverse
   proxy (host or guest), plain HTTP to the app. Passkeys and the phone camera
   only work over HTTPS on exactly that hostname.
2. **Host header preserved.** The proxy must send `Host: inv.aiju.de` (Caddy
   does by default; nginx needs `proxy_set_header Host $host;`). The MCP
   endpoint (`/mcp`) rejects other Host values with 403 (DNS rebinding
   protection; loopback names are also accepted).
3. **No response buffering on `/mcp`.** It uses streaming HTTP (server-sent
   events). nginx: `proxy_buffering off;` and a long `proxy_read_timeout`
   (e.g. 1h) for that location. Caddy needs nothing.
4. **Persistent data directory.** `dataDir` (`inventory.db` + WAL files,
   `photos/`, `backups/`) must survive guest rebuilds. SQLite runs in WAL
   mode, which needs working POSIX locks and shared memory mmap: a microvm
   **volume** (disk image) or **virtiofs** share is fine; a **9p** share is
   not (risk of corruption).
5. **Outbound HTTPS from the guest** (all optional features, but expected):
   barcode lookups (openlibrary.org, www.googleapis.com, api.openbd.jp,
   ndlsearch.ndl.go.jp,
   world.openfoodfacts.org and its sister sites, api.upcitemdb.com), product
   pictures from arbitrary image hosts, and OAuth client metadata documents
   from claude.ai.
6. **Inbound from the internet** to `/mcp`, `/oauth/*` and `/.well-known/*`:
   claude.ai connects from Anthropic's servers, so don't IP-restrict those.
   Everything else is protected by passkey login.
7. **Resources:** tiny. ~30–60 MB RAM; disk is mostly photos (~0.3–0.6 MB each).

## First run and operations

- First start logs a one-time passkey setup link (valid 24 h):
  `journalctl -u emilinventory`. A new link any time: `sudo emilinventory-enroll`
  (inside the guest).
- Updates: `nix flake update emilinventory`, then rebuild/restart the guest.
  Schema migrations run automatically on start and write a copy of the
  database (`inventory.db.pre-vN-…`) first.
- Backups: daily consistent snapshots in `dataDir/backups`; include the whole
  `dataDir` in off-host backups (photos are plain files).
- Health check: `GET /healthz` returns `ok`.

## Questions for the microvm setup

- Where does the TLS proxy run (host or guest), and how does it reach the
  guest (IP/port)?
- Which persistent storage does the guest get for `/var/lib/emilinventory`
  (volume, virtiofs, 9p)?
- Is the guest's NixOS config part of the host flake (so the flake input goes
  there)?
- Does the guest have outbound internet access?

## Without the NixOS module: a systemd user unit

Good for getting started; moving to the module later only needs the data
directory copied (or `dataDir` pointed at it).

Build:

```bash
git clone -b claude/nice-cray-i5ixgq git@github.com:aiju/emilinventory.git ~/emilinventory
cd ~/emilinventory && nix build
```

`~/.config/systemd/user/emilinventory.service`:

```ini
[Unit]
Description=emilinventory

[Service]
ExecStart=%h/emilinventory/result/bin/emilinventory serve
Environment=EMILINV_DATA=%h/emilinventory-data
Environment=EMILINV_LISTEN=127.0.0.1:8080
Environment=EMILINV_BASE_URL=https://inv.aiju.de
Restart=on-failure
RestartSec=2

[Install]
WantedBy=default.target
```

```bash
systemctl --user daemon-reload && systemctl --user enable --now emilinventory
loginctl enable-linger $USER
```

nginx (TLS as for your other sites):

```nginx
server {
    server_name inv.aiju.de;
    # … listen 443 ssl / certificate lines …

    client_max_body_size 40m;            # photo uploads (default 1 MB is too small)

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;     # required: /mcp checks it
    }
    location /mcp {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_http_version 1.1;
        proxy_buffering off;             # streaming responses
        proxy_read_timeout 1h;
    }
}
```

First passkey: `journalctl --user -u emilinventory | grep enroll`, open the link
on the phone. Updates:

```bash
cd ~/emilinventory && git pull && nix build && systemctl --user restart emilinventory
```
