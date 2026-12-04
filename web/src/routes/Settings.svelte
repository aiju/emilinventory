<script lang="ts">
  import { onMount } from "svelte";
  import { request } from "../lib/api";
  import { app, errorToast, toast } from "../lib/state.svelte";
  import { ago } from "../lib/util";
  import { register } from "../lib/webauthn";
  import { printerState, type PrinterState } from "../lib/printer";
  import PrinterStatus from "../components/PrinterStatus.svelte";
  import Icon from "../components/Icon.svelte";

  interface Settings {
    sessions: { id: string; device: string; created_at: number; last_seen_at: number; current: boolean }[];
    passkeys: { id: string; name: string; created_at: number; last_used_at: number | null }[];
    tokens: { id: string; name: string; kind: string; created_at: number; last_used_at: number | null }[];
    grants: { id: string; client_name: string; client_id: string; created_at: number; last_used_at: number | null }[];
    label_size: string;
    mcp_url: string;
  }

  let s = $state<Settings | null>(null);
  let newToken = $state<{ name: string; token: string } | null>(null);
  let newPrinterToken = $state<string | null>(null);
  const general = $derived(s?.tokens.filter((t) => t.kind !== "printer") ?? []);
  const printerTokens = $derived(s?.tokens.filter((t) => t.kind === "printer") ?? []);

  async function createPrinterToken() {
    try {
      const r = await request<{ token: string }>("POST", "/api/settings/tokens", { name: "print helper", kind: "printer" });
      newPrinterToken = r.token;
      load();
    } catch (e) {
      errorToast(e);
    }
  }
  let tokenName = $state("");
  let printer = $state<PrinterState | null>(null);

  async function load() {
    try {
      s = await request<Settings>("GET", "/api/settings");
    } catch (e) {
      errorToast(e);
    }
  }
  onMount(() => {
    load();
    printerState().then((p) => (printer = p)).catch(() => {});
  });

  async function act(fn: () => Promise<unknown>, ok?: string) {
    try {
      await fn();
      if (ok) toast(ok, "ok");
      await load();
    } catch (e) {
      errorToast(e);
    }
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast("Copied", "ok");
    } catch {
      toast("Couldn't copy; select it by hand.", "error");
    }
  }

  async function logout() {
    await fetch("/auth/logout", { method: "POST" });
    location.replace("/login");
  }

  async function createToken() {
    const name = tokenName.trim();
    if (!name) return;
    try {
      const r = await request<{ token: string }>("POST", "/api/settings/tokens", { name });
      newToken = { name, token: r.token };
      tokenName = "";
      load();
    } catch (e) {
      errorToast(e);
    }
  }

  async function changeSize(k: string) {
    await act(() => request("PUT", "/api/settings/label-size", { size: k }));
    app.config!.label_size = k;
  }
</script>

<div class="page">
  <h1>Settings</h1>

  {#if s}
    <section class="section">
      <h2>Claude</h2>
      <p class="help">
        Connect Claude to your inventory with this MCP server URL. Claude can search, add, edit and move things, and all
        its changes go into the history.
      </p>
      <div class="copyrow">
        <code class="mono">{s.mcp_url}</code>
        <button class="btn small" onclick={() => copy(s!.mcp_url)}><Icon name="copy" size={16} /> Copy</button>
      </div>
      <details class="how">
        <summary>How to connect</summary>
        <ul>
          <li>
            <strong>claude.ai and the Claude apps:</strong> Settings → Connectors → Add custom connector, paste the URL, then
            sign in here with your passkey when asked.
          </li>
          <li>
            <strong>Claude Code:</strong>
            <code class="mono cmd">claude mcp add --transport http inventory {s.mcp_url}</code>
            then run <code class="mono">/mcp</code> in Claude Code to sign in.
          </li>
          <li><strong>Anything else:</strong> create an access token below and send it as <code class="mono">Authorization: Bearer …</code>.</li>
        </ul>
      </details>

      <h3 class="sub">Connected apps</h3>
      <div class="list">
        {#each s.grants as g (g.id)}
          <div class="line">
            <div class="grow">
              <div>{g.client_name}</div>
              <div class="muted small">
                Connected {ago(g.created_at)}{g.last_used_at ? `, last used ${ago(g.last_used_at)}` : ""}
              </div>
            </div>
            <button class="btn small" onclick={() => act(() => request("DELETE", `/api/settings/grants/${g.id}`), "Disconnected")}
              >Disconnect</button
            >
          </div>
        {:else}
          <p class="empty small">None yet.</p>
        {/each}
      </div>

      <h3 class="sub">Access tokens</h3>
      <div class="list">
        {#each general as t (t.id)}
          <div class="line">
            <div class="grow">
              <div>{t.name}</div>
              <div class="muted small">Created {ago(t.created_at)}{t.last_used_at ? `, last used ${ago(t.last_used_at)}` : ", never used"}</div>
            </div>
            <button class="btn small" onclick={() => act(() => request("DELETE", `/api/settings/tokens/${t.id}`), "Token deleted")}
              >Delete</button
            >
          </div>
        {/each}
      </div>
      {#if newToken}
        <div class="newtoken">
          <p>Token <strong>{newToken.name}</strong> was created. Copy it now; it won't be shown again.</p>
          <div class="copyrow">
            <code class="mono">{newToken.token}</code>
            <button class="btn small" onclick={() => copy(newToken!.token)}><Icon name="copy" size={16} /> Copy</button>
          </div>
        </div>
      {/if}
      <form
        class="row"
        style="margin-top: 0.75rem"
        onsubmit={(e) => {
          e.preventDefault();
          createToken();
        }}
      >
        <input class="input" bind:value={tokenName} placeholder="Token name, e.g. home-assistant" />
        <button class="btn" type="submit" disabled={!tokenName.trim()}>Create</button>
      </form>
    </section>

    <section class="section">
      <h2>Passkeys</h2>
      <div class="list">
        {#each s.passkeys as p (p.id)}
          <div class="line">
            <Icon name="key" size={18} />
            <div class="grow">
              <div>{p.name}</div>
              <div class="muted small">Added {ago(p.created_at)}{p.last_used_at ? `, last used ${ago(p.last_used_at)}` : ""}</div>
            </div>
            <button
              class="btn small ghost"
              onclick={() => {
                const n = prompt("Name for this passkey", p.name);
                if (n) act(() => request("PATCH", `/api/settings/passkeys/${p.id}`, { name: n }));
              }}>Rename</button
            >
            <button
              class="btn small"
              disabled={s!.passkeys.length <= 1}
              onclick={() => {
                if (confirm(`Remove the passkey “${p.name}”?`)) act(() => request("DELETE", `/api/settings/passkeys/${p.id}`));
              }}>Remove</button
            >
          </div>
        {/each}
      </div>
      <button class="btn" style="margin-top: 0.75rem" onclick={() => act(() => register("/auth/passkeys/begin"), "Passkey added")}>
        <Icon name="plus" /> Add a passkey
      </button>
      <p class="help small">
        Passkeys in iCloud Keychain sync across your Apple devices. Add another one for a security key or a non-Apple device.
      </p>
    </section>

    <section class="section">
      <h2>Signed-in devices</h2>
      <div class="list">
        {#each s.sessions as d (d.id)}
          <div class="line">
            <div class="grow">
              <div>{d.device}{#if d.current}<span class="this"> this device</span>{/if}</div>
              <div class="muted small">Signed in {ago(d.created_at)}, last seen {ago(d.last_seen_at)}</div>
            </div>
            {#if d.current}
              <button class="btn small" onclick={logout}><Icon name="out" size={16} /> Sign out</button>
            {:else}
              <button class="btn small" onclick={() => act(() => request("DELETE", `/api/settings/sessions/${d.id}`), "Signed out")}
                >Sign out</button
              >
            {/if}
          </div>
        {/each}
      </div>
    </section>

    <section class="section">
      <h2>Printer</h2>
      <div style="margin-top: 0.5rem"><PrinterStatus {printer} fallbackNote={false} /></div>
      <details class="how" open={!printer?.online}>
        <summary>Setting up the print helper</summary>
        <p class="help small">
          The print helper runs on an always-on computer at home (e.g. the NAS), picks up print jobs from here and sends
          them straight to the printer. It only makes outgoing connections, and its token can do nothing but fetch print
          jobs. Details in <code class="mono">docs/PRINTER.md</code>.
        </p>
        <ol>
          <li>Give the printer a fixed IP address (a DHCP reservation in the router).</li>
          <li>
            Build the helper (on any machine with Nix, in the repository):
            <code class="mono cmd">nix build .#printer-helper-linux-amd64</code>
            <span class="small">(<code class="mono">-linux-arm64</code> for NAS models with an ARM CPU)</span>, and copy
            <code class="mono">result/bin/inventory-printer</code> to the NAS.
          </li>
          <li>Create a printer token below and run the command it shows on the NAS.</li>
        </ol>
      </details>

      <h3 class="sub">Printer tokens</h3>
      <div class="list">
        {#each printerTokens as t (t.id)}
          <div class="line">
            <Icon name="printer" size={18} />
            <div class="grow">
              <div>{t.name}</div>
              <div class="muted small">Created {ago(t.created_at)}{t.last_used_at ? `, last used ${ago(t.last_used_at)}` : ", never used"}</div>
            </div>
            <button
              class="btn small"
              onclick={() => {
                if (confirm("Delete this printer token? A helper using it stops working."))
                  act(() => request("DELETE", `/api/settings/tokens/${t.id}`), "Token deleted");
              }}>Delete</button
            >
          </div>
        {:else}
          <p class="empty small">None yet.</p>
        {/each}
      </div>
      {#if newPrinterToken}
        <div class="newtoken">
          <p>Copy this now; it won't be shown again. Replace <code class="mono">192.168.x.y</code> with the printer's address.</p>
          <p class="small muted">On the NAS (Docker / Container Manager):</p>
          <div class="copyrow">
            <code class="mono">sudo docker run -d --name inventory-printer --restart unless-stopped -v /volume1/docker/inventory-printer:/app:ro -e EMILINV_AGENT_SERVER={location.origin} -e EMILINV_AGENT_TOKEN={newPrinterToken} -e EMILINV_PRINTER=192.168.x.y alpine:3.21 /app/inventory-printer</code>
            <button class="btn small" onclick={() => copy(`sudo docker run -d --name inventory-printer --restart unless-stopped -v /volume1/docker/inventory-printer:/app:ro -e EMILINV_AGENT_SERVER=${location.origin} -e EMILINV_AGENT_TOKEN=${newPrinterToken} -e EMILINV_PRINTER=192.168.x.y alpine:3.21 /app/inventory-printer`)}><Icon name="copy" size={16} /> Copy</button>
          </div>
          <p class="small muted" style="margin-top: 0.5rem">Or anywhere else for a test:</p>
          <div class="copyrow">
            <code class="mono">inventory-printer -server {location.origin} -token {newPrinterToken} -printer 192.168.x.y</code>
            <button class="btn small" onclick={() => copy(`inventory-printer -server ${location.origin} -token ${newPrinterToken} -printer 192.168.x.y`)}><Icon name="copy" size={16} /> Copy</button>
          </div>
        </div>
      {/if}
      <button class="btn" style="margin-top: 0.75rem" onclick={createPrinterToken}><Icon name="plus" /> Create printer token</button>
      {#if !printer?.size}
        <p class="help small" style="margin-top: 0.75rem">
          If the printer doesn't report its roll, labels are made for the roll chosen below.
        </p>
      {/if}
    </section>

    <section class="section">
      <h2>Labels</h2>
      <label class="field" style="margin-top: 0.5rem">
        <span>Label roll in the printer</span>
        <select class="input" value={s.label_size} onchange={(e) => changeSize(e.currentTarget.value)}>
          {#each app.config!.label_sizes as ls (ls.key)}
            <option value={ls.key}>{ls.name}</option>
          {/each}
        </select>
      </label>
    </section>
  {/if}
</div>

<style>
  .help {
    color: var(--muted);
    margin: 0.25rem 0 0.75rem;
    font-size: 0.92rem;
  }
  .small {
    font-size: 0.83rem;
  }
  .sub {
    font-size: 0.95rem;
    margin: 1.25rem 0 0.4rem;
  }
  .copyrow {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.4rem 0.4rem 0.4rem 0.75rem;
    border: 1px solid var(--line);
    border-radius: var(--radius);
    background: var(--surface);
  }
  .copyrow code {
    flex: 1;
    overflow-wrap: anywhere;
    font-size: 0.88rem;
  }
  .how {
    margin-top: 0.75rem;
    font-size: 0.92rem;
  }
  .how summary {
    cursor: pointer;
    font-weight: 550;
  }
  .how ul {
    padding-left: 1.1rem;
    margin: 0.5rem 0 0;
  }
  .how li {
    margin-bottom: 0.5rem;
  }
  .cmd {
    display: block;
    margin: 0.3rem 0;
    padding: 0.4rem 0.6rem;
    background: var(--hover);
    border-radius: 6px;
    font-size: 0.82rem;
    overflow-wrap: anywhere;
  }
  .line {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    padding: 0.6rem 0.1rem;
    border-bottom: 1px solid var(--line);
  }
  .grow {
    flex: 1;
    min-width: 0;
  }
  .this {
    margin-left: 0.4rem;
    font-size: 0.75rem;
    font-weight: 650;
    padding: 0.05rem 0.35rem;
    border-radius: 4px;
    background: var(--mark);
    color: var(--mark-fg);
  }
  .newtoken {
    margin-top: 0.75rem;
    padding: 0.75rem;
    border-radius: var(--radius);
    border: 1px solid var(--mark);
  }
  .newtoken p {
    margin-bottom: 0.5rem;
  }
</style>
