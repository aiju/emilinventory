<script lang="ts">
  let { value = $bindable() }: { value: string } = $props();

  const picks = [
    "📦", "🧰", "🔧", "🔌", "💡", "🔋", "📚", "📄", "✂️", "🧵",
    "👕", "🧦", "👟", "🧴", "💊", "🩹", "🍳", "🍽️", "🫙", "🧂",
    "🎮", "🎧", "📷", "🎨", "🧸", "🎄", "🧹", "🪴", "🛏️", "🚲",
  ];

  // Keep it to two characters (an emoji can be several code points).
  function clamp(s: string): string {
    s = s.replace(/\s+/g, "");
    const seg = new Intl.Segmenter(undefined, { granularity: "grapheme" });
    return Array.from(seg.segment(s), (x) => x.segment).slice(0, 2).join("");
  }
</script>

<div class="icon-input">
  <div class="row">
    <input
      class="input big"
      value={value ?? ""}
      oninput={(e) => {
        const v = clamp(e.currentTarget.value);
        e.currentTarget.value = v;
        value = v;
      }}
      autocomplete="off"
      autocorrect="off"
      spellcheck="false"
      aria-label="Icon"
      placeholder="–"
    />
    {#if value}
      <button type="button" class="btn small ghost" onclick={() => (value = "")}>Clear</button>
    {/if}
  </div>
  <div class="picks" role="group" aria-label="Quick picks">
    {#each picks as p (p)}
      <button type="button" class:on={value === p} onclick={() => (value = p)}>{p}</button>
    {/each}
  </div>
</div>

<style>
  .big {
    width: 4.5rem;
    font-size: 1.5rem;
    text-align: center;
    padding: 0.3rem;
    height: 48px;
  }
  .picks {
    display: flex;
    flex-wrap: wrap;
    gap: 2px;
    margin-top: 0.4rem;
  }
  .picks button {
    width: 38px;
    height: 38px;
    font-size: 1.25rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: none;
    cursor: pointer;
    padding: 0;
    line-height: 1;
  }
  .picks button:hover {
    background: var(--hover);
  }
  .picks button.on {
    border-color: var(--accent-ink);
    background: var(--accent-soft);
  }
</style>
