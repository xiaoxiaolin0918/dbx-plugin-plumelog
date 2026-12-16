<script>
  import Icon from "./Icon.svelte";
  import TimeRange from "./TimeRange.svelte";
  import { buildTracePayload, timeRangeToWindow, toLocalInput } from "../lib/search.js";
  import {
    extraFields,
    formatCount,
    formatTimestamp,
    formatValue,
    levelKey,
    prettyContent,
    summarizeTrace,
  } from "../lib/format.js";
  import { copyText } from "../lib/prefs.js";

  let { text, connectionId, seed, onNotify, onSearchInLogs } = $props();

  const now = Date.now();
  let traceId = $state("");
  let app = $state("");
  let timePreset = $state("7d");
  let customFrom = $state(toLocalInput(now - 7 * 24 * 60 * 60 * 1000));
  let customTo = $state(toLocalInput(now));
  let result = $state(null);
  let loading = $state(false);
  let error = $state("");
  let expanded = $state({});
  let lastConnection = $state("");
  let appliedSeed = $state(0);
  let requestSeq = 0;

  const hits = $derived(result?.hits || []);
  const summary = $derived.by(() => summarizeTrace(hits, text));
  const total = $derived(Number(result?.total) || 0);
  const traceNotFound = $derived(!!result && hits.length === 0 && total === 0);

  $effect(() => {
    const cid = connectionId;
    if (!cid) {
      lastConnection = "";
      result = null;
      error = "";
      expanded = {};
      appliedSeed = 0;
      return;
    }
    if (cid !== lastConnection) {
      lastConnection = cid;
      result = null;
      error = "";
      expanded = {};
      appliedSeed = 0;
      requestSeq += 1;
      loading = false;
    }
  });

  $effect(() => {
    const currentSeed = seed?.nonce || 0;
    if (!connectionId || !currentSeed || currentSeed === appliedSeed) return;
    appliedSeed = currentSeed;
    traceId = String(seed?.traceId || "");
    if (!traceId.trim()) return;
    timePreset = "7d";
    void runTraceSearch();
  });

  function hitKey(hit, index) {
    return `${hit?.index || ""}:${hit?.id || index}`;
  }

  function hitContent(hit) {
    const source = hit?.source || {};
    if (typeof hit?.content === "string" && hit.content) return hit.content;
    if (typeof source.content === "string") return source.content;
    const value = source.content;
    if (value === undefined || value === null) return hit?.highlight || "";
    return formatValue(value);
  }

  function hitPreview(hit) {
    const content = hitContent(hit);
    return content.length > 520 ? `${content.slice(0, 520)}…` : content;
  }

  function toggleExpanded(key) {
    expanded = { ...expanded, [key]: !expanded[key] };
  }

  async function runTraceSearch() {
    if (!connectionId) return;
    const trimmed = traceId.trim();
    if (!trimmed) {
      error = text.traceIdRequired;
      return;
    }
    const timeWindow = timeRangeToWindow(timePreset, customFrom, customTo);
    if (timeWindow.error) {
      error = text.invalidTimeRange;
      return;
    }
    const payload = buildTracePayload({ traceId: trimmed, app }, timeWindow);
    const seq = ++requestSeq;
    loading = true;
    error = "";
    expanded = {};
    try {
      const response = await window.dbxPlugin.invoke(
        "plumelog/trace",
        { connectionId, ...payload },
        { timeoutMs: 60000 },
      );
      if (seq !== requestSeq) return;
      result = response;
    } catch (requestError) {
      if (seq !== requestSeq) return;
      error = requestError?.message || String(requestError);
      result = null;
    } finally {
      if (seq === requestSeq) loading = false;
    }
  }

  function handleTimePresetChange() {
    if (timePreset === "custom" && (!customFrom || !customTo)) {
      const current = Date.now();
      customFrom = toLocalInput(current - 24 * 60 * 60 * 1000);
      customTo = toLocalInput(current);
    }
  }

  async function copyValue(value, message) {
    try {
      await copyText(value);
      onNotify?.(message || text.copied, "success");
    } catch {
      onNotify?.(text.copyFailed, "error");
    }
  }

  function searchRunLogs() {
    const value = traceId.trim();
    if (value) onSearchInLogs?.(value);
  }

  function handleTraceKeydown(event) {
    if (event.key === "Enter" && event.target?.tagName === "INPUT") {
      event.preventDefault();
      void runTraceSearch();
    }
  }
</script>

<div class="trace-view">
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions (Enter-to-search shortcut for the inputs inside) -->
  <div class="trace-toolbar" role="search" onkeydown={handleTraceKeydown}>
    <label class="trace-field trace-id-field">
      <span class="field-label">{text.traceId}</span>
      <input class="input mono" placeholder={text.traceIdPlaceholder} bind:value={traceId} />
    </label>
    <label class="trace-field">
      <span class="field-label">{text.app}</span>
      <input class="input" placeholder={text.appPlaceholder} bind:value={app} />
    </label>
    <div class="trace-field">
      <span class="field-label">{text.timeRange}</span>
      <TimeRange
        {text}
        bind:preset={timePreset}
        bind:fromLocal={customFrom}
        bind:toLocal={customTo}
        onPresetChange={handleTimePresetChange}
      />
    </div>
    <div class="trace-actions">
      <button type="button" class="btn btn-primary" disabled={loading || !connectionId} onclick={() => void runTraceSearch()}>
        {#if loading}
          <span class="spinner"></span>
        {:else}
          <Icon name="activity" size={14} />
        {/if}
        {loading ? text.searching : text.traceSearch}
      </button>
      <button type="button" class="btn" disabled={!traceId.trim() || !onSearchInLogs} onclick={searchRunLogs} title={text.traceFallback}>
        <Icon name="search" size={14} />
        {text.searchRunLogs}
      </button>
    </div>
  </div>

  <div class="trace-hint muted">{text.traceHint} {text.traceWindowHint}</div>

  {#if error}
    <div class="banner banner-error trace-error" role="alert">
      <Icon name="alert" size={14} />
      <span class="banner-text">{error}</span>
      <button type="button" class="btn btn-sm" onclick={() => void runTraceSearch()}>{text.retry}</button>
    </div>
  {/if}

  {#if result}
    <div class="trace-summary">
      <span class="summary-pill"><strong>{text.traceSummaryEntries.replace("{count}", formatCount(summary.count))}</strong></span>
      <span class="summary-item"><span class="muted">{text.traceSummaryApps}</span><span>{summary.apps}</span></span>
      <span class="summary-item"><span class="muted">{text.traceSummaryServers}</span><span>{summary.servers}</span></span>
      <span class="summary-item"><span class="muted">{text.traceSummaryLevels}</span><span>{summary.levels}</span></span>
      <span class="summary-item"><span class="muted">{text.traceSummaryDuration}</span><span>{summary.duration}</span></span>
      <span class="summary-item muted mono">{text.tookMs.replace("{ms}", result.tookMs ?? 0)}</span>
    </div>
  {/if}

  <div class="trace-body">
    {#if loading && !result}
      <div class="empty-state">
        <span class="spinner"></span>
        <p>{text.searching}</p>
      </div>
    {:else if traceNotFound}
      <div class="empty-state">
        <Icon name="activity" size={22} />
        <strong>{text.traceEmpty}</strong>
        <p>{text.traceFallback}</p>
        {#if traceId.trim() && onSearchInLogs}
          <button type="button" class="btn" onclick={searchRunLogs}>
            <Icon name="search" size={14} />
            {text.searchRunLogs}
          </button>
        {/if}
      </div>
    {:else if result && hits.length > 0}
      <div class="timeline">
        {#each hits as hit, index (hitKey(hit, index))}
          {@const source = hit.source || {}}
          {@const key = hitKey(hit, index)}
          <article class="trace-item">
            <div class="rail">
              <span class="rail-dot level-{levelKey(source.logLevel)}"></span>
            </div>
            <div class="trace-card">
              <button type="button" class="card-head" aria-expanded={!!expanded[key]} onclick={() => toggleExpanded(key)}>
                <span class="mono time">{formatTimestamp(source.dtTime)}</span>
                {#if source.logLevel}
                  <span class="badge level-{levelKey(source.logLevel)}">{source.logLevel}</span>
                {:else}
                  <span class="badge">—</span>
                {/if}
                <span class="head-app">{source.appName || "—"}</span>
                {#if source.serverName}
                  <span class="muted mono">{source.serverName}</span>
                {/if}
                {#if source.seq !== undefined}
                  <span class="muted seq">{text.traceSeq} #{source.seq}</span>
                {/if}
                <span class="spacer"></span>
                <Icon name={expanded[key] ? "chevron-up" : "chevron-down"} size={14} />
              </button>

              <div class="card-content" class:expanded={!!expanded[key]}>
                {#if expanded[key]}
                  <pre class="code-block trace-content">{prettyContent(hitContent(hit))}</pre>
                {:else}
                  <div class="preview-text mono">{hitContent(hit) || "—"}</div>
                {/if}
              </div>

              {#if expanded[key]}
                <div class="card-expanded">
                  {#if source.className}
                    <div class="meta-row"><span class="muted">{text.classLabel}</span><span class="mono wrap">{source.className}</span></div>
                  {/if}
                  {#if source.traceId}
                    <div class="meta-row">
                      <span class="muted">{text.traceId}</span>
                      <span class="mono wrap">{source.traceId}</span>
                      <button type="button" class="btn btn-sm btn-ghost" onclick={() => void copyValue(String(source.traceId), text.copied)}>
                        <Icon name="copy" size={12} />
                        {text.copyTrace}
                      </button>
                    </div>
                  {/if}
                  {#if extraFields(source).length > 0}
                    <div class="meta-row"><span class="muted">{text.extraFields}</span></div>
                    <dl class="dl-grid trace-extra">
                      {#each extraFields(source) as [fieldKey, value]}
                        <dt class="mono">{fieldKey}</dt>
                        <dd class="mono wrap">{formatValue(value) || "—"}</dd>
                      {/each}
                    </dl>
                  {/if}
                  <div class="card-actions">
                    <button type="button" class="btn btn-sm btn-ghost" onclick={() => void copyValue(hitContent(hit), text.copied)}>
                      <Icon name="copy" size={12} />
                      {text.copyContent}
                    </button>
                  </div>
                </div>
              {/if}
            </div>
          </article>
        {/each}
      </div>
    {:else}
      <div class="empty-state">
        <Icon name="activity" size={22} />
        <strong>{text.traceHeadline}</strong>
        <p>{text.traceHint} {text.traceWindowHint}</p>
      </div>
    {/if}
  </div>
</div>

<style>
  .trace-view {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    background: var(--pl-bg);
  }

  .trace-toolbar {
    display: flex;
    align-items: flex-end;
    gap: 10px;
    flex-wrap: wrap;
    padding: 12px 14px 8px;
    border-bottom: 1px solid var(--pl-border);
    background: color-mix(in srgb, var(--pl-card) 82%, var(--pl-bg));
  }

  .trace-field {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }

  .trace-id-field {
    flex: 1 1 260px;
    max-width: 460px;
  }

  .trace-field .input {
    min-width: 180px;
  }

  .trace-actions {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
    margin-left: auto;
    padding-bottom: 0;
  }

  .trace-hint {
    padding: 7px 14px;
    font-size: 12px;
    border-bottom: 1px solid var(--pl-border);
  }

  .trace-error {
    margin: 8px 14px 0;
    align-items: center;
  }

  .banner-text {
    flex: 1;
  }

  .trace-summary {
    display: flex;
    align-items: center;
    gap: 8px 14px;
    flex-wrap: wrap;
    padding: 8px 14px;
    border-bottom: 1px solid var(--pl-border);
    font-size: 12px;
  }

  .summary-pill {
    padding: 2px 8px;
    border-radius: 999px;
    background: color-mix(in srgb, var(--pl-primary) 10%, transparent);
    color: var(--pl-primary);
  }

  .summary-item {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .trace-body {
    flex: 1;
    min-height: 0;
    overflow: auto;
  }

  .timeline {
    display: flex;
    flex-direction: column;
    padding: 8px 14px 24px;
  }

  .trace-item {
    display: flex;
    gap: 8px;
    align-items: stretch;
  }

  .rail {
    position: relative;
    display: flex;
    justify-content: center;
    width: 18px;
    flex: none;
  }

  .rail::before {
    content: "";
    position: absolute;
    top: 0;
    bottom: 0;
    width: 1px;
    background: var(--pl-border);
  }

  .rail-dot {
    position: relative;
    z-index: 1;
    width: 9px;
    height: 9px;
    margin-top: 13px;
    border-radius: 50%;
    background: var(--pl-muted-fg);
    border: 2px solid var(--pl-bg);
    box-sizing: content-box;
  }

  .rail-dot.level-error {
    background: var(--pl-destructive);
  }

  .rail-dot.level-warn {
    background: var(--pl-warning);
  }

  .rail-dot.level-info {
    background: var(--pl-info);
  }

  .trace-card {
    flex: 1;
    min-width: 0;
    margin: 4px 0;
    border: 1px solid var(--pl-border);
    border-radius: 7px;
    background: var(--pl-card);
    overflow: hidden;
  }

  .card-head {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 7px 10px;
    border: 0;
    background: transparent;
    color: inherit;
    font-size: 12px;
    text-align: left;
  }

  .card-head:hover {
    background: var(--pl-accent);
  }

  .time {
    white-space: nowrap;
    color: var(--pl-muted-fg);
    font-size: 11.5px;
  }

  .head-app {
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .seq {
    white-space: nowrap;
  }

  .spacer {
    flex: 1;
  }

  .card-content {
    padding: 0 10px 8px;
  }

  .preview-text {
    overflow: hidden;
    display: -webkit-box;
    -webkit-line-clamp: 5;
    -webkit-box-orient: vertical;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    color: var(--pl-fg);
    line-height: 1.5;
  }

  .card-content.expanded {
    padding: 0;
  }

  .trace-content {
    border: 0;
    border-top: 1px solid var(--pl-border);
    border-radius: 0;
    max-height: 52vh;
    font-size: 12px;
  }

  .card-expanded {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 10px 10px;
    border-top: 1px solid var(--pl-border);
    background: color-mix(in srgb, var(--pl-muted) 38%, transparent);
    font-size: 12px;
  }

  .meta-row {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  .wrap {
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  .trace-extra {
    grid-template-columns: minmax(90px, auto) minmax(0, 1fr);
    font-size: 12px;
  }

  .card-actions {
    display: flex;
    justify-content: flex-end;
  }

.trace-view {
    background: transparent;
  }

  .trace-toolbar {
    margin: 12px 14px 0;
    padding: 12px;
    gap: 10px;
    border: 1px solid color-mix(in srgb, var(--pl-border) 86%, var(--pl-fg) 8%);
    border-radius: var(--pl-radius-lg);
    background: linear-gradient(180deg, color-mix(in srgb, var(--pl-card) 94%, var(--pl-bg)), color-mix(in srgb, var(--pl-card) 82%, var(--pl-bg)));
    box-shadow: var(--pl-shadow-sm);
  }

  .trace-hint {
    padding: 9px 18px 0;
    border-bottom: 0;
    font-size: 11.5px;
  }

  .trace-error {
    margin: 10px 14px 0;
  }

  .trace-summary {
    margin: 10px 14px 0;
    padding: 8px 12px;
    border: 1px solid color-mix(in srgb, var(--pl-border) 84%, transparent);
    border-radius: 10px;
    background: color-mix(in srgb, var(--pl-card) 72%, transparent);
    box-shadow: var(--pl-shadow-xs);
  }

  .summary-pill {
    padding: 3px 9px;
    background: color-mix(in srgb, var(--pl-primary) 10%, transparent);
    border: 1px solid color-mix(in srgb, var(--pl-primary) 22%, transparent);
  }

  .trace-body {
    margin: 8px 14px 14px;
    border: 1px solid color-mix(in srgb, var(--pl-border) 88%, var(--pl-fg) 6%);
    border-radius: var(--pl-radius-lg);
    background: color-mix(in srgb, var(--pl-card) 88%, var(--pl-bg));
    box-shadow: var(--pl-shadow-sm);
  }

  .timeline {
    padding: 10px 14px 22px;
  }

  .trace-card {
    border: 1px solid color-mix(in srgb, var(--pl-border) 86%, var(--pl-fg) 6%);
    border-radius: 10px;
    background: linear-gradient(180deg, var(--pl-card), color-mix(in srgb, var(--pl-card) 88%, var(--pl-muted) 12%));
    box-shadow: var(--pl-shadow-xs);
    transition:
      border-color 0.15s ease,
      box-shadow 0.15s ease;
  }

  .trace-card:hover {
    border-color: color-mix(in srgb, var(--pl-primary) 28%, var(--pl-border));
    box-shadow: var(--pl-shadow-sm);
  }

  .card-head {
    padding: 8px 11px;
  }

  .card-head:hover {
    background: color-mix(in srgb, var(--pl-primary) 5%, transparent);
  }

  .preview-text {
    line-height: 1.55;
  }

  .card-expanded {
    padding: 9px 11px 11px;
    background: color-mix(in srgb, var(--pl-muted) 28%, transparent);
  }

  .trace-extra {
    padding: 9px 11px;
    border: 1px solid color-mix(in srgb, var(--pl-border) 80%, transparent);
    border-radius: 8px;
    background: color-mix(in srgb, var(--pl-card) 60%, transparent);
  }
</style>
