<script>
  import { defaultCustomRange } from "../lib/search.js";

  let { text, preset = $bindable("1h"), fromLocal = $bindable(""), toLocal = $bindable(""), onPresetChange } = $props();

  const options = $derived([
    ["15m", text.last15m],
    ["1h", text.last1h],
    ["3h", text.last3h],
    ["6h", text.last6h],
    ["24h", text.last24h],
    ["7d", text.last7d],
    ["30d", text.last30d],
    ["custom", text.custom],
  ]);

  function handleChange(event) {
    preset = event.currentTarget.value;
    if (preset === "custom" && (!fromLocal || !toLocal)) {
      const range = defaultCustomRange();
      fromLocal = range.fromLocal;
      toLocal = range.toLocal;
    }
    onPresetChange?.();
  }
</script>

<div class="time-range">
  <select class="select" bind:value={preset} aria-label={text.timeRange} onchange={handleChange}>
    {#each options as [value, label]}
      <option {value}>{label}</option>
    {/each}
  </select>
  {#if preset === "custom"}
    <input class="input" type="datetime-local" bind:value={fromLocal} aria-label={text.fromTime} title={text.fromTime} />
    <span class="muted sep">–</span>
    <input class="input" type="datetime-local" bind:value={toLocal} aria-label={text.toTime} title={text.toTime} />
  {/if}
</div>

<style>
  .time-range {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }

  .sep {
    line-height: 1;
  }

  input[type="datetime-local"] {
    width: 178px;
  }

.time-range :global(.select) {
    min-width: 128px;
  }
</style>
