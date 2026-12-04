# Label printer (Brother QL-810W)

Labels print straight to the printer: no print dialog, no paper sizes, no
scaling. A small **print helper** runs on an always-on machine on the home
network (here: the Synology NAS). It fetches print jobs from the inventory
(outgoing HTTPS only, nothing to open in the router), turns them into the
printer's raster commands and sends them to the printer on TCP port 9100.

The helper reads the printer's status over SNMP, like Brother's own
software does (the print port itself never answers): which roll is loaded,
so labels are laid out for it automatically, and problems like an open
cover or no labels, which are shown in the app and stop jobs from being
sent into a stuck printer. SNMP is on by default on Brother printers. If it's
turned off, the roll is taken from **Settings → Labels** instead.

If the printer is out of reach, the app falls back to the system print dialog.

The helper is a small separate program, `inventory-printer` (about 7 MB,
static, no dependencies). It contains none of the server: no database, no
web UI, nothing stored. It only knows the server's URL, a **printer token**
and the printer's address. A printer token can do nothing except fetch
print jobs and report back; it doesn't work for the Claude connection or
anything else. (`emilinventory print-agent` runs the same code, handy for a
quick test.)

## 1. Printer

- Connect the QL-810W to the Wi-Fi (Brother's setup, or WPS).
- Give it a fixed address: a DHCP reservation in the router, e.g. `192.168.1.50`.
- Check from any computer at home: `nc -vz 192.168.1.50 9100` should connect.

## 2. Build the helper

Find the NAS's CPU type: DSM → Control Panel → Info Center, or `uname -m`
over SSH (`x86_64` → `amd64`, `aarch64` → `arm64`). Then, in the repository
on any machine with Nix (the Mac works):

```bash
nix build .#printer-helper-linux-amd64
```

(or `.#printer-helper-linux-arm64`). Copy `result/bin/inventory-printer` to
the NAS, e.g. into a shared folder `docker/inventory-printer/`.

## 3. Printer token

In the inventory: **Settings → Printer → Create printer token**. It shows
the token once, together with the commands below filled in.

## 4a. Run it with Container Manager (recommended)

Restarts automatically and keeps logs. Over SSH on the NAS:

```bash
sudo docker run -d --name inventory-printer --restart unless-stopped \
  -v /volume1/docker/inventory-printer:/app:ro \
  -e EMILINV_AGENT_SERVER=https://inv.aiju.de \
  -e EMILINV_AGENT_TOKEN=inv_… \
  -e EMILINV_PRINTER=192.168.1.50 \
  alpine:3.21 /app/inventory-printer
```

The same can be clicked together in Container Manager: image `alpine:3.21`,
volume `docker/inventory-printer` → `/app` (read-only), the three
environment variables, command `/app/inventory-printer`, auto-restart on.
Logs: `sudo docker logs inventory-printer`.

## 4b. Or: DSM Task Scheduler

Control Panel → Task Scheduler → Create → Triggered Task → User-defined
script, user `root`, event "Boot-up":

```bash
EMILINV_AGENT_SERVER=https://inv.aiju.de EMILINV_AGENT_TOKEN=inv_… EMILINV_PRINTER=192.168.1.50 \
  /volume1/docker/inventory-printer/inventory-printer >> /volume1/docker/inventory-printer/helper.log 2>&1
```

The helper retries on its own if the server or printer are unreachable,
but nothing restarts it if it exits, hence 4a being the recommendation.

## Trying things by hand

```bash
inventory-printer status -printer 192.168.1.50   # status incl. the loaded roll
inventory-printer test -printer 192.168.1.50     # print a test label directly
```

## Checking

**Settings → Printer** shows whether the helper is connected, whether it
can reach the printer, which roll is loaded and any printer errors (cover
open, no labels, …). The helper's log shows every job.

## Supported rolls

| Roll | Use |
|---|---|
| DK-11201, 29 × 90 mm die-cut | default |
| DK-11209, 62 × 29 mm die-cut | |
| DK-22205, 62 mm continuous | large 62 × 100 mm labels |
| DK-22251, 62 mm continuous black/red | large 62 × 100 mm labels, ID in red |
| DK-22210, 29 mm continuous | cut to ~50 mm per label |
| DK-22214, 12 mm continuous | QR code and ID only |

The raster commands are checked byte for byte against the brother_ql
library in `internal/label/ql_test.go`. The roll is detected from the
printer's status (SNMP), including the black/red DK-22251.
