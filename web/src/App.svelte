<script lang="ts">
  import { onMount } from "svelte";
  import { api, setUnauthorizedHandler } from "./lib/api";
  import { navigate, router } from "./lib/router.svelte";
  import { app } from "./lib/state.svelte";
  import Icon from "./components/Icon.svelte";
  import Toasts from "./components/Toasts.svelte";
  import Home from "./routes/Home.svelte";
  import ItemPage from "./routes/Item.svelte";
  import New from "./routes/New.svelte";
  import Scan from "./routes/Scan.svelte";
  import Stow from "./routes/Stow.svelte";
  import History from "./routes/History.svelte";
  import Label from "./routes/Label.svelte";
  import Activity from "./routes/Activity.svelte";
  import Trash from "./routes/Trash.svelte";
  import Settings from "./routes/Settings.svelte";
  import Login from "./routes/Login.svelte";
  import Enroll from "./routes/Enroll.svelte";

  const publicRoutes = new Set(["login", "enroll"]);

  async function init() {
    try {
      const res = await fetch("/auth/me");
      if (res.ok) {
        app.config = await api.config();
        app.authed = true;
      } else {
        app.authed = false;
      }
    } catch {
      app.authed = false;
    }
  }

  setUnauthorizedHandler(() => {
    if (app.authed) {
      app.authed = false;
    }
  });

  onMount(init);

  const route = $derived(router.route);
  const needsLogin = $derived(app.authed === false && !publicRoutes.has(route.name));
  const fullscreen = $derived(route.name === "scan" || route.name === "stow");
  const navItems = [
    { href: "/", icon: "search", label: "Find", match: ["home"] },
    { href: "/scan", icon: "scan", label: "Scan", match: ["scan"] },
    { href: "/new", icon: "plus", label: "New", match: ["new"] },
    { href: "/activity", icon: "activity", label: "Activity", match: ["activity", "trash", "settings"] },
  ];

  $effect(() => {
    if (needsLogin) {
      const next = route.path === "/" ? "" : `?next=${encodeURIComponent(route.path)}`;
      navigate(`/login${next}`, { replace: true });
    }
  });
</script>

{#if app.authed === null}
  <div class="boot"></div>
{:else if publicRoutes.has(route.name)}
  {#if route.name === "login"}<Login />{:else}<Enroll />{/if}
{:else if app.authed && app.config}
  {#if !fullscreen}
    <nav class="nav">
      <a href="/" class="brand"><Icon name="box" size={18} /> <span>Inventory</span></a>
      {#each navItems as n (n.href)}
        <a href={n.href} class="tab" class:active={n.match.includes(route.name)}>
          <Icon name={n.icon} size={22} />
          <span>{n.label}</span>
        </a>
      {/each}
      <a href="/settings" class="tab desk-only" class:active={route.name === "settings"} aria-label="Settings">
        <Icon name="settings" size={20} />
      </a>
    </nav>
  {/if}
  <main class:fullscreen>
    {#key route.path}
      {#if route.name === "home"}
        <Home />
      {:else if route.name === "item"}
        <ItemPage id={Number(route.params.id)} />
      {:else if route.name === "new"}
        <New />
      {:else if route.name === "scan"}
        <Scan />
      {:else if route.name === "stow"}
        <Stow id={Number(route.params.id)} />
      {:else if route.name === "history"}
        <History id={Number(route.params.id)} />
      {:else if route.name === "label"}
        <Label id={Number(route.params.id)} />
      {:else if route.name === "activity"}
        <Activity />
      {:else if route.name === "trash"}
        <Trash />
      {:else if route.name === "settings"}
        <Settings />
      {:else}
        <div class="page"><h1>Not found</h1><p class="muted" style="margin-top: 0.5rem"><a href="/">Back to search</a></p></div>
      {/if}
    {/key}
  </main>
{/if}

<Toasts />

<style>
  .boot {
    min-height: 100dvh;
  }
  .nav {
    position: fixed;
    z-index: 50;
    left: 0;
    right: 0;
    bottom: 0;
    display: flex;
    background: color-mix(in srgb, var(--bg) 88%, transparent);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    border-top: 1px solid var(--line);
    padding-bottom: var(--safe-b);
  }
  .brand,
  .tab.desk-only {
    display: none;
  }
  .tab {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 2px;
    height: var(--nav-h);
    color: var(--muted);
    font-size: 0.7rem;
    font-weight: 550;
  }
  .tab.active {
    color: var(--accent-ink);
  }
  .tab.active :global(svg) {
    background: var(--accent-soft);
    border-radius: 999px;
    padding: 2px 12px;
    box-sizing: content-box;
  }
  main {
    padding-bottom: calc(var(--nav-h) + var(--safe-b) + 8px);
    padding-top: var(--safe-t);
  }
  main.fullscreen {
    padding-bottom: 0;
  }

  @media (min-width: 761px) {
    .nav {
      position: sticky;
      top: 0;
      bottom: auto;
      border-top: 0;
      border-bottom: 1px solid var(--line);
      padding: 0 max(16px, calc((100vw - 44rem) / 2));
      gap: 0.25rem;
      align-items: center;
      height: 52px;
    }
    .brand {
      display: flex;
      align-items: center;
      gap: 0.45rem;
      font-weight: 650;
      margin-right: auto;
      letter-spacing: -0.01em;
    }
    .tab,
    .tab.desk-only {
      flex: none;
      display: flex;
      flex-direction: row;
      gap: 0.4rem;
      height: 36px;
      padding: 0 0.7rem;
      border-radius: var(--radius);
      font-size: 0.92rem;
    }
    .tab:hover {
      background: var(--hover);
      color: var(--fg);
    }
    .tab.active,
    .tab.active:hover {
      background: var(--accent-soft);
      color: var(--accent-ink);
    }
    .tab.active :global(svg) {
      background: none;
      padding: 0;
    }
    .tab :global(svg) {
      width: 18px;
      height: 18px;
    }
    main {
      padding-bottom: 2rem;
    }
  }
</style>
