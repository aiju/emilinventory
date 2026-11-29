<script lang="ts" module>
  const paths: Record<string, string> = {
    search: "M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14Zm9 16-4.2-4.2",
    scan: "M4 8V5a1 1 0 0 1 1-1h3M16 4h3a1 1 0 0 1 1 1v3M20 16v3a1 1 0 0 1-1 1h-3M8 20H5a1 1 0 0 1-1-1v-3M7 12h10",
    plus: "M12 5v14M5 12h14",
    box: "M4 7.5 12 4l8 3.5v9L12 20l-8-3.5v-9ZM4 7.5 12 11l8-3.5M12 11v9",
    item: "M12 4.5a7.5 7.5 0 1 0 0 15 7.5 7.5 0 0 0 0-15Z",
    chevron: "m9 5 7 7-7 7",
    back: "m15 5-7 7 7 7",
    camera: "M4 8.5A1.5 1.5 0 0 1 5.5 7h2l1.5-2h6l1.5 2h2A1.5 1.5 0 0 1 20 8.5v9a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 4 17.5v-9ZM12 10a3 3 0 1 0 0 6 3 3 0 0 0 0-6Z",
    printer: "M7 9V4h10v5M7 17H5a1 1 0 0 1-1-1v-6a1 1 0 0 1 1-1h14a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1h-2M7 14h10v6H7v-6Z",
    history: "M4 12a8 8 0 1 0 2.4-5.7M4 4v4h4M12 8v4l3 2",
    trash: "M5 7h14M10 7V4.5h4V7M6.5 7l1 13h9l1-13",
    edit: "M14.5 5.5 18.5 9.5M4 20l1-4.5L15.5 5a1.4 1.4 0 0 1 2 0l1.5 1.5a1.4 1.4 0 0 1 0 2L8.5 19 4 20Z",
    move: "M4 12h11M11 7l5 5-5 5M20 5v14",
    more: "M5 12h.01M12 12h.01M19 12h.01",
    settings: "M4 7h10M18 7h2M4 17h4M12 17h8M16 5v4M10 15v4",
    x: "M6 6l12 12M18 6 6 18",
    check: "m5 12.5 4.5 4.5L19 7.5",
    undo: "M9 14 4 9l5-5M4 9h10a6 6 0 0 1 0 12h-3",
    image: "M4 6a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6Zm0 10 4.5-4.5a1.5 1.5 0 0 1 2 0L16 17m-2-2 1.5-1.5a1.5 1.5 0 0 1 2 0L20 16M15 8.5h.01",
    stow: "M12 3v10M8 9l4 4 4-4M4 14v4.5A1.5 1.5 0 0 0 5.5 20h13a1.5 1.5 0 0 0 1.5-1.5V14",
    activity: "M3 12h4l3-7 4 14 3-7h4",
    barcode: "M4 6v12M7 6v12M10 6v12M14 6v12M16 6v12M20 6v12",
    out: "M14 4h4a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-4M10 16l-4-4 4-4M6 12h10",
    key: "M14.5 4a5.5 5.5 0 1 1-3.8 9.5L4 20.2V17h3v-3h3l.7-.7A5.5 5.5 0 0 1 14.5 4Zm1.5 3.5h.01",
    link: "M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1",
    copy: "M9 9h10v10H9V9ZM5 15V5h10",
    torch: "M8 3h8l-1 6h-6L8 3ZM9 9v11h6V9",
  };
</script>

<script lang="ts">
  let { name, size = 20, stroke = 1.75 }: { name: string; size?: number; stroke?: number } = $props();
</script>

<svg
  width={size}
  height={size}
  viewBox="0 0 24 24"
  fill="none"
  stroke="currentColor"
  stroke-width={stroke}
  stroke-linecap="round"
  stroke-linejoin="round"
  aria-hidden="true"
  style="flex: none"
>
  <path d={paths[name] ?? ""} />
</svg>
