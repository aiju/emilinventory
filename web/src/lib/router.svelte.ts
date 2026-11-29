// A tiny history-API router.

export interface Route {
  name: string;
  params: Record<string, string>;
  query: URLSearchParams;
  path: string;
}

const routes: [string, RegExp][] = [
  ["home", /^\/$/],
  ["scan", /^\/scan$/],
  ["new", /^\/new$/],
  ["activity", /^\/activity$/],
  ["trash", /^\/trash$/],
  ["settings", /^\/settings$/],
  ["login", /^\/login$/],
  ["enroll", /^\/enroll$/],
  ["stow", /^\/stow\/(?<id>\d+)$/],
  ["history", /^\/i\/(?<id>\d+)\/history$/],
  ["label", /^\/i\/(?<id>\d+)\/label$/],
  ["item", /^\/[iI]\/(?<id>\d+)$/],
];

function match(url: URL): Route {
  for (const [name, re] of routes) {
    const m = re.exec(url.pathname);
    if (m) {
      return { name, params: { ...(m.groups ?? {}) }, query: url.searchParams, path: url.pathname + url.search };
    }
  }
  return { name: "notfound", params: {}, query: url.searchParams, path: url.pathname + url.search };
}

export const router = $state<{ route: Route }>({ route: match(new URL(location.href)) });

// How many entries deep we are into history we created ourselves, so that
// "back" can stay inside the app.
let depth = Number(history.state?.depth ?? 0);

export function navigate(to: string, opts: { replace?: boolean } = {}) {
  const url = new URL(to, location.href);
  if (opts.replace) history.replaceState({ depth }, "", url);
  else history.pushState({ depth: ++depth }, "", url);
  router.route = match(url);
  window.scrollTo(0, 0);
}

export function back(fallback = "/") {
  if (depth > 0) history.back();
  else navigate(fallback, { replace: true });
}

window.addEventListener("popstate", () => {
  depth = Number(history.state?.depth ?? 0);
  router.route = match(new URL(location.href));
});

// Intercept clicks on same-origin links.
document.addEventListener("click", (e) => {
  if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  const a = (e.target as Element).closest("a");
  if (!a || a.target || a.hasAttribute("download") || a.dataset.native !== undefined) return;
  const url = new URL(a.href, location.href);
  if (url.origin !== location.origin) return;
  if (/^\/(api|photos|oauth|auth|mcp)\b/.test(url.pathname)) return;
  e.preventDefault();
  navigate(url.pathname + url.search + url.hash);
});
