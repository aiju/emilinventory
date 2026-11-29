<script lang="ts">
  import { onMount } from "svelte";
  import { api, name, type Item, type Kind } from "../lib/api";
  import { navigate, router } from "../lib/router.svelte";
  import { toast } from "../lib/state.svelte";
  import CreateForm from "../components/CreateForm.svelte";

  const q = router.route.query;
  const kind = (q.get("kind") === "container" ? "container" : "item") as Kind;
  const parentId = Number(q.get("parent")) || null;

  let parent = $state<Item | null>(null);
  let ready = $state(!parentId);
  let round = $state(0);

  onMount(async () => {
    if (parentId) {
      parent = await api.item(parentId).catch(() => null);
      ready = true;
    }
  });
</script>

<div class="page">
  <h1>New {kind === "container" ? "container" : "item"}</h1>
  <div style="margin-top: 1.25rem">
    {#if ready}
      {#key round}
        <CreateForm
          {kind}
          {parent}
          another
          oncancel={() => history.back()}
          onsaved={(it, { print, another }) => {
            if (print) {
              navigate(`/i/${it.id}/label?print=1${another ? `&then=${encodeURIComponent(location.pathname + location.search)}` : ""}`);
            } else if (another) {
              toast(`Saved ${name(it)} as ${it.id}`, "ok", { label: "Open", run: () => navigate(`/i/${it.id}`) });
              round++;
            } else {
              navigate(`/i/${it.id}`, { replace: true });
            }
          }}
        />
      {/key}
    {/if}
  </div>
</div>
