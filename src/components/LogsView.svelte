<script>
  import { onMount } from "svelte";
  import Icon from "./Icon.svelte";
  import TimeRange from "./TimeRange.svelte";
  import { buildSearchPayload, defaultCustomRange, hasIncompleteExtend, highlightParts, timeRangeToWindow } from "../lib/search.js";
  import { extraFields, formatCount, formatTimestamp, formatValue, levelKey, prettyContent } from "../lib/format.js";
  import { copyText, loadPrefs, savePrefs } from "../lib/prefs.js";

  let { text, connectionId, active, seed, onNotify, onOpenTrace } = $props();

  const emptyForm = () => ({
    app: "",
    excludeApp: false,
    env: "",
    level: "",
    traceId: "",
    className: "",
    serverName: "",
    content: "",
    contentWildcard: false,
    order: "desc",
    index: "",
    extend: [],
  });

  let form = $state(emptyForm());
  let timePreset = $state("1h");
  const initialCustom = defaultCustomRange();
  let customFrom = $state(initialCustom.fromLocal);
  let customTo = $state(initialCustom.toLocal);
  let pageSize = $state(100);
  let offset = $state(0);
  let showAdvanced = $state(false);
  let result = $state(null);
  let loading = $state(false);
  let error = $state("");
  let selected = $state(null);
  let appList = $state([]);
  let prefsReady = $state(false);
  let lastConnection = $state("");
  let appsLoadedFor = $state("");
  let initialSearchFor = $state("");
  let appliedSeed = $state(0);
  let requestSeq = 0;

  const pageSizes = [50, 100, 200];
  const levels = ["", "TRACE", "DEBUG", "INFO", "WARN", "ERROR", "FATAL"];

  const appOptions = $derived.by(() => {
    const values = new Set();
    for (const entry of appList) {
      if (entry?.app) values.add(String(entry.app));
      if (entry?.key) values.add(String(entry.key));
    }
    return [...values].sort((left, right) => left.localeCompare(right));
  });

  const envOptions = $derived.by(() => {
    const values = new Set();
    for (const entry of appList) {
      if (entry?.env) values.add(String(entry.env));
    }
    return [...values].sort((left, right) => left.localeCompare(right));
  });

  const hits = $derived(result?.hits || []);
  const resultFrom = $derived(Number(result?.from ?? offset) || 0);
  const resultTotal = $derived(Number(result?.total));
  const showingFrom = $derived(hits.length ? resultFrom + 1 : 0);
  const showingTo = $derived(hits.length ? resultFrom + hits.length : 0);
  const currentPage = $derived(Math.floor(resultFrom / pageSize) + 1);
  const MAX_RESULT_WINDOW = 10000;
  const nextOffset = $derived(resultFrom + (hits.length || pageSize));
  const hasNext = $derived(
    !!result &&
      hits.length > 0 &&
      nextOffset + pageSize <= MAX_RESULT_WINDOW &&
      (Number.isFinite(resultTotal) ? resultFrom + hits.length < resultTotal : hits.length >= pageSize),
  );
  const hasPrev = $derived(resultFrom > 0);

  onMount(async () => {
    const prefs = await loadPrefs("logs");
    if (prefs.form && typeof prefs.form === "object") {
      form = { ...emptyForm(), ...prefs.form, extend: Array.isArray(prefs.form.extend) ? prefs.form.extend : [] };
    }
    if (typeof prefs.timePreset === "string") timePreset = prefs.timePreset;
    if (typeof prefs.customFrom === "string" && prefs.customFrom) customFrom = prefs.customFrom;
    if (typeof prefs.customTo === "string" && prefs.customTo) customTo = prefs.customTo;
    if (Number(prefs.pageSize) > 0) pageSize = Number(prefs.pageSize);
    if (typeof prefs.showAdvanced === "boolean") showAdvanced = prefs.showAdvanced;
    prefsReady = true;
  });

  function saveLogPrefs() {
    savePrefs("logs", {
      form,
      timePreset,
      customFrom,
      customTo,
      pageSize,
      showAdvanced,
    });
  }

  $effect(() => {
    const cid = connectionId;
    if (!cid) {
      lastConnection = "";
      result = null;
      selected = null;
      error = "";
      appList = [];
      appsLoadedFor = "";
      initialSearchFor = "";
      return;
    }
    if (cid !== lastConnection) {
      lastConnection = cid;
      result = null;
      selected = null;
      error = "";
      offset = 0;
      appList = [];
      appsLoadedFor = "";
      initialSearchFor = "";
      requestSeq += 1;
      loading = false;
    }
  });

  $effect(() => {
    if (!active || !connectionId || !prefsReady) return;
    if (appsLoadedFor === connectionId) return;
    appsLoadedFor = connectionId;
    void loadAppNames(connectionId);
  });

  $effect(() => {
    if (!active || !connectionId || !prefsReady || loading) return;
    if (!initialSearchFor) {
      initialSearchFor = connectionId;
      void runSearch(0);
    }
  });

  $effect(() => {
    const currentSeed = seed?.nonce || 0;
    if (!prefsReady || !connectionId || !currentSeed || currentSeed === appliedSeed) return;
    appliedSeed = currentSeed;
    if (seed.traceId) {
      form = { ...emptyForm(), traceId: String(seed.traceId), order: form.order };
      showAdvanced = true;
    } else {
      form = { ...emptyForm(), app: String(seed.app || ""), env: String(seed.env || ""), order: form.order };
    }
    offset = 0;
    selected = null;
    error = "";
    initialSearchFor = connectionId;
    void runSearch(0);
  });

  async function loadAppNames(cid) {
    try {
      const data = await window.dbxPlugin.invoke("plumelog/apps", { connectionId: cid, source: "cache" });
      if (connectionId === cid) appList = Array.isArray(data?.apps) ? data.apps : [];
    } catch {
      // App name suggestions are optional; search still works without them.
    }
  }

  function handleTimePresetChange() {
    if (timePreset === "custom" && (!customFrom || !customTo)) {
      const range = defaultCustomRange();
      customFrom = range.fromLocal;
      customTo = range.toLocal;
    }
  }

  async function runSearch(targetOffset = offset) {
    if (!connectionId) return;
    const timeWindow = timeRangeToWindow(timePreset, customFrom, customTo);
    if (timeWindow.error) {
      error = text.invalidTimeRange;
      return;
    }
    if (form.excludeApp && !String(form.app || "").trim()) {
      error = text.excludeAppNeedsApp;
      return;
    }
    if (hasIncompleteExtend(form.extend)) {
      error = text.invalidExtendRow;
      return;
    }
    const payload = buildSearchPayload(form, timeWindow, { size: pageSize, offset: targetOffset });
    const seq = ++requestSeq;
    loading = true;
    error = "";
    try {
      const response = await window.dbxPlugin.invoke(
        "plumelog/search",
        { connectionId, ...payload },
        { timeoutMs: 60000 },
      );
      if (seq !== requestSeq) return;
      result = response;
      offset = Number(response?.from ?? targetOffset) || 0;
      selected = null;
      saveLogPrefs();
    } catch (requestError) {
      if (seq !== requestSeq) return;
      error = requestError?.message || String(requestError);
      result = null;
      selected = null;
    } finally {
      if (seq === requestSeq) loading = false;
    }
  }

  function resetFilters() {
    form = emptyForm();
    offset = 0;
    selected = null;
    error = "";
    void runSearch(0);
  }

  function handleFilterKeydown(event) {
    if (event.key === "Enter" && event.target?.tagName === "INPUT") {
      event.preventDefault();
      void runSearch(0);
    }
  }

  function changePageSize(event) {
    pageSize = Number(event.currentTarget.value);
    void runSearch(0);
  }

  function addExtendRow() {
    form.extend = [...form.extend, { field: "", value: "" }];
  }

  function removeExtendRow(index) {
    form.extend = form.extend.filter((_, itemIndex) => itemIndex !== index);
  }

  function hitContent(hit) {
    const source = hit?.source || {};
    if (typeof hit?.content === "string" && hit.content) return hit.content;
    if (typeof source.content === "string") return source.content;
    const value = source.content;
    if (value === undefined || value === null) return hit?.highlight || "";
    return formatValue(value);
  }

  function hitExcerpt(hit) {
    const content = hitContent(hit);
    return content.length > 420 ? `${content.slice(0, 420)}…` : content;
  }

  function hitKey(hit, index) {
    return `${hit?.id || ""}:${hit?.index || ""}:${index}`;
  }

  function serverClassLine(source) {
    const server = source?.serverName ? String(source.serverName) : "";
    const className = source?.className ? String(source.className) : "";
    if (!server && !className) return "—";
    return server || className;
  }

  function sourceLine(source) {
    if (!source?.serverName) return "";
    return source?.className ? String(source.className) : "";
  }

  function selectRow(hit) {
    selected = selected && selected.id === hit.id ? null : hit;
  }

  function handleRowKeydown(event, hit) {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      selectRow(hit);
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

  function searchTraceInLogs(traceId) {
    form.traceId = traceId;
    showAdvanced = true;
    selected = null;
    void runSearch(0);
  }

  function openTraceTab(traceId) {
    onOpenTrace?.(traceId);
  }
</script>

<div class="logs-view">
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions (Enter-to-search shortcut for the inputs inside) -->
  <div class="filter-panel" role="search" onkeydown={handleFilterKeydown}>
    <div class="filter-row">
      <TimeRange
        {text}
        bind:preset={timePreset}
        bind:fromLocal={customFrom}
        bind:toLocal={customTo}
        onPresetChange={handleTimePresetChange}
      />
      <select class="select level-select" bind:value={form.level} aria-label={text.level} title={text.level}>
        {#each levels as level}
          <option value={level}>{level || text.allLevels}</option>
        {/each}
      </select>
      <input
        class="input app-input"
        list="pl-app-options"
        placeholder={text.appPlaceholder}
        aria-label={text.app}
        title={text.app}
        bind:value={form.app}
      />
      <input
        class="input env-input"
        list="pl-env-options"
        placeholder={text.envPlaceholder}
        aria-label={text.env}
        title={text.env}
        bind:value={form.env}
      />
      <span class="spacer"></span>
      <button type="button" class="btn btn-ghost btn-sm" onclick={resetFilters} title={text.reset}>
        <Icon name="refresh" size={13} />
        {text.reset}
      </button>
      <button
        type="button"
        class="btn btn-sm"
        class:btn-primary={showAdvanced}
        aria-expanded={showAdvanced}
        onclick={() => { showAdvanced = !showAdvanced; }}
      >
        <Icon name="sliders" size={13} />
        {showAdvanced ? text.hideAdvanced : text.advanced}
      </button>
    </div>

    <div class="filter-row content-row">
      <div class="content-box">
        <Icon name="search" size={15} />
        <input
          class="content-input"
          placeholder={text.contentPlaceholder}
          aria-label={text.content}
          title={text.contentHint}
          bind:value={form.content}
        />
        {#if form.content}
          <button type="button" class="icon-btn clear-btn" aria-label={text.reset} onclick={() => { form.content = ""; }}>
            <Icon name="close" size={13} />
          </button>
        {/if}
      </div>
      <label class="checkbox wildcard-toggle" title={text.contentWildcardHint}>
        <input type="checkbox" bind:checked={form.contentWildcard} />
        {text.contentWildcard}
      </label>
      <button type="button" class="btn btn-primary" disabled={loading || !connectionId} onclick={() => void runSearch(0)}>
        {#if loading}
          <span class="spinner"></span>
        {:else}
          <Icon name="search" size={14} />
        {/if}
        {loading ? text.searching : text.search}
      </button>
      <button type="button" class="icon-btn" onclick={() => void runSearch(offset)} title={text.refresh} aria-label={text.refresh} disabled={loading || !connectionId}>
        <Icon name="refresh" size={15} />
      </button>
    </div>

    {#if showAdvanced}
      <div class="advanced-panel">
        <div class="advanced-grid">
          <label class="adv-field">
            <span class="field-label">{text.traceId}</span>
            <input class="input" placeholder={text.traceIdPlaceholder} bind:value={form.traceId} />
          </label>
          <label class="adv-field">
            <span class="field-label">{text.className}</span>
            <input class="input" placeholder={text.classNamePlaceholder} bind:value={form.className} />
          </label>
          <label class="adv-field">
            <span class="field-label">{text.serverName}</span>
            <input class="input" placeholder={text.serverNamePlaceholder} bind:value={form.serverName} />
          </label>
          <label class="adv-field">
            <span class="field-label">{text.index}</span>
            <input class="input mono" placeholder={text.indexPlaceholder} title={text.indexHint} bind:value={form.index} />
          </label>
          <label class="adv-field">
            <span class="field-label">{text.order}</span>
            <select class="select" bind:value={form.order}>
              <option value="desc">{text.orderNewest}</option>
              <option value="asc">{text.orderOldest}</option>
            </select>
          </label>
        </div>
        <div class="advanced-extras">
          <label class="checkbox" title={text.excludeAppHint}>
            <input type="checkbox" bind:checked={form.excludeApp} />
            {text.excludeApp}
          </label>
          <span class="muted hint-text">{text.contentHint}</span>
        </div>
        <div class="extend-section">
          <span class="field-label">{text.extendFilters}</span>
          <div class="extend-grid">
            {#each form.extend as row, index (index)}
              <div class="extend-row">
                <input class="input" placeholder={text.extendField} bind:value={row.field} />
                <input class="input" placeholder={text.extendValue} bind:value={row.value} />
                <button type="button" class="icon-btn" aria-label={text.remove} title={text.remove} onclick={() => removeExtendRow(index)}>
                  <Icon name="trash" size={14} />
                </button>
              </div>
            {/each}
            <button type="button" class="btn btn-sm btn-ghost add-extend" onclick={addExtendRow}>
              <Icon name="plus" size={13} />
              {text.addExtend}
            </button>
          </div>
        </div>
      </div>
    {/if}
  </div>

  {#if error}
    <div class="banner banner-error error-banner" role="alert">
      <Icon name="alert" size={14} />
      <span class="banner-text">{error}</span>
      <button type="button" class="btn btn-sm" onclick={() => void runSearch(offset)}>{text.retry}</button>
    </div>
  {/if}

  <div class="results-meta">
    <div class="meta-left">
      {#if result}
        <strong>{text.totalHits.replace("{total}", formatCount(result.total) + (result.relation === "gte" ? "+" : ""))}</strong>
        {#if hits.length > 0}
          <span class="muted">· {text.showingRange.replace("{from}", showingFrom).replace("{to}", showingTo)}</span>
        {/if}
        <span class="muted">· {text.tookMs.replace("{ms}", result.tookMs ?? 0)}</span>
        {#if result.timedOut}
          <span class="badge level-warn">{text.truncatedWarning}</span>
        {/if}
      {:else}
        <span class="muted">{loading ? text.searching : text.filters}</span>
      {/if}
    </div>
    <div class="meta-right">
      <label class="page-size-label muted">
        {text.pageSize}
        <select class="select select-sm" value={pageSize} onchange={changePageSize} disabled={loading}>
          {#each pageSizes as size}
            <option value={size}>{size}</option>
          {/each}
        </select>
      </label>
      <button type="button" class="btn btn-sm" disabled={!hasPrev || loading} onclick={() => void runSearch(Math.max(0, resultFrom - pageSize))}>
        <Icon name="chevron-left" size={13} />
        {text.pagePrev}
      </button>
      <span class="muted page-info">{text.pageInfo.replace("{page}", currentPage)}</span>
      <button type="button" class="btn btn-sm" disabled={!hasNext || loading} onclick={() => void runSearch(nextOffset)}>
        {text.pageNext}
        <Icon name="chevron-right" size={13} />
      </button>
    </div>
  </div>

  {#if result?.truncated}
    <div class="banner banner-notice truncation-banner">
      <Icon name="info" size={14} />
      {#if result.returned !== undefined && Number(result.returned) !== hits.length}
        {text.truncatedSize.replace("{returned}", result.returned)}
      {:else}
        {text.truncatedWarning}
      {/if}
    </div>
  {/if}

  <div class="results-body">
    <div class="table-wrap" class:has-detail={!!selected}>
      {#if loading && !result}
        <div class="empty-state">
          <span class="spinner"></span>
          <p>{text.searching}</p>
        </div>
      {:else if result && hits.length === 0}
        <div class="empty-state">
          <Icon name={result.empty ? "info" : "search"} size={22} />
          <strong>{result.empty ? text.emptyIndexNotice : text.noHits}</strong>
          {#if !result.empty}
            <p>{text.noHitsHint}</p>
          {/if}
        </div>
      {:else if result && hits.length > 0}
        <table class="log-table">
          <colgroup>
            <col class="col-time" />
            <col class="col-level" />
            <col class="col-app" />
            <col class="col-env" />
            <col class="col-server" />
            <col />
          </colgroup>
          <thead>
            <tr>
              <th>{text.time}</th>
              <th>{text.levelCol}</th>
              <th>{text.appCol}</th>
              <th>{text.envCol}</th>
              <th>{text.serverClassCol}</th>
              <th>{text.contentCol}</th>
            </tr>
          </thead>
          <tbody>
            {#each hits as hit, index (hitKey(hit, index))}
              {@const source = hit.source || {}}
              <tr
                class:selected={selected && selected.id === hit.id}
                tabindex="0"
                onclick={() => selectRow(hit)}
                onkeydown={(event) => handleRowKeydown(event, hit)}
              >
                <td class="mono time-cell" title={String(source.dtTime ?? "")}>{formatTimestamp(source.dtTime)}</td>
                <td>
                  {#if source.logLevel}
                    <span class="badge level-{levelKey(source.logLevel)}">{source.logLevel}</span>
                  {:else}
                    <span class="muted">—</span>
                  {/if}
                </td>
                <td class="ellipsis" title={String(source.appName ?? "")}>{source.appName || "—"}</td>
                <td class="ellipsis" title={String(source.env ?? "")}>{source.env || "—"}</td>
                <td class="server-cell" title={[source.serverName, source.className].filter(Boolean).join(" · ")}>
                  <span class="ellipsis">{serverClassLine(source)}</span>
                  {#if sourceLine(source)}
                    <span class="ellipsis muted class-line">{sourceLine(source)}</span>
                  {/if}
                </td>
                <td class="content-cell" title={hitContent(hit)}>
                  {#each highlightParts(hitExcerpt(hit), form.content) as part}
                    {#if part.match}<mark>{part.text}</mark>{:else}{part.text}{/if}
                  {/each}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      {:else}
        <div class="empty-state">
          <Icon name="search" size={22} />
          <strong>{text.noData}</strong>
          <p>{text.filters}</p>
        </div>
      {/if}
    </div>

    {#if selected}
      {@const detailSource = selected.source || {}}
      {@const detailContent = prettyContent(hitContent(selected))}
      <aside class="detail-pane" aria-label={text.logDetail}>
        <div class="detail-head">
          <strong>{text.logDetail}</strong>
          <button type="button" class="icon-btn" aria-label={text.close} title={text.close} onclick={() => { selected = null; }}>
            <Icon name="close" size={15} />
          </button>
        </div>
        <div class="detail-scroll">
          <dl class="dl-grid">
            <dt>{text.timestamp}</dt>
            <dd class="mono">{formatTimestamp(detailSource.dtTime)}</dd>
            <dt>{text.levelCol}</dt>
            <dd>
              {#if detailSource.logLevel}
                <span class="badge level-{levelKey(detailSource.logLevel)}">{detailSource.logLevel}</span>
              {:else}
                <span class="muted">—</span>
              {/if}
            </dd>
            <dt>{text.app}</dt>
            <dd>{detailSource.appName || "—"}</dd>
            <dt>{text.env}</dt>
            <dd>{detailSource.env || "—"}</dd>
            <dt>{text.server}</dt>
            <dd>{detailSource.serverName || "—"}</dd>
            <dt>{text.classLabel}</dt>
            <dd class="mono wrap">{detailSource.className || "—"}</dd>
            <dt>{text.traceId}</dt>
            <dd>
              {#if detailSource.traceId}
                <span class="mono wrap">{detailSource.traceId}</span>
                <div class="trace-actions">
                  <button type="button" class="btn btn-sm" onclick={() => void copyValue(String(detailSource.traceId), text.copied)}>
                    <Icon name="copy" size={12} />
                    {text.copyTrace}
                  </button>
                  <button type="button" class="btn btn-sm" onclick={() => searchTraceInLogs(String(detailSource.traceId))}>
                    <Icon name="search" size={12} />
                    {text.searchTrace}
                  </button>
                  {#if onOpenTrace}
                    <button type="button" class="btn btn-sm btn-primary" onclick={() => openTraceTab(String(detailSource.traceId))}>
                      <Icon name="activity" size={12} />
                      {text.viewTrace}
                    </button>
                  {/if}
                </div>
              {:else}
                <span class="muted">{text.traceEmptyValue}</span>
              {/if}
            </dd>
            <dt>{text.logIndex}</dt>
            <dd class="mono wrap">{selected.index || "—"}</dd>
            <dt>{text.documentId}</dt>
            <dd class="mono wrap">{selected.id || "—"}</dd>
          </dl>

          <section class="detail-section">
            <div class="detail-section-head">
              <span class="field-label">{text.message}</span>
              <button type="button" class="btn btn-sm btn-ghost" onclick={() => void copyValue(hitContent(selected), text.copied)}>
                <Icon name="copy" size={12} />
                {text.copyContent}
              </button>
            </div>
            {#if selected.truncated}
              <div class="banner banner-notice content-warning">{text.contentTruncated}</div>
            {/if}
            <pre class="code-block detail-content">{#each highlightParts(detailContent, form.content) as part}{#if part.match}<mark>{part.text}</mark>{:else}{part.text}{/if}{/each}</pre>
          </section>

          {#if extraFields(detailSource).length > 0}
            <section class="detail-section">
              <span class="field-label">{text.extraFields}</span>
              <dl class="dl-grid extra-grid">
                {#each extraFields(detailSource) as [key, value]}
                  <dt class="mono">{key}</dt>
                  <dd class="mono wrap">{formatValue(value) || "—"}</dd>
                {/each}
              </dl>
            </section>
          {/if}

          <details class="raw-details">
            <summary>{text.rawJson}</summary>
            <div class="raw-actions">
              <button type="button" class="btn btn-sm btn-ghost" onclick={() => void copyValue(JSON.stringify(detailSource, null, 2), text.copied)}>
                <Icon name="copy" size={12} />
                {text.copy}
              </button>
            </div>
            <pre class="code-block raw-json">{JSON.stringify(detailSource, null, 2)}</pre>
          </details>
        </div>
      </aside>
    {/if}
  </div>

  <datalist id="pl-app-options">
    {#each appOptions as option}
      <option value={option}></option>
    {/each}
  </datalist>
  <datalist id="pl-env-options">
    {#each envOptions as option}
      <option value={option}></option>
    {/each}
  </datalist>
</div>

<style>
  .logs-view {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    background: var(--pl-bg);
  }

  .filter-panel {
    display: flex;
    flex-direction: column;
    gap: 7px;
    padding: 10px 14px;
    border-bottom: 1px solid var(--pl-border);
    background: color-mix(in srgb, var(--pl-card) 82%, var(--pl-bg));
  }

  .filter-row {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  .spacer {
    flex: 1;
  }

  .level-select {
    width: 112px;
  }

  .app-input {
    width: 190px;
  }

  .env-input {
    width: 128px;
  }

  .content-row {
    flex-wrap: nowrap;
  }

  .content-box {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: 1;
    min-width: 0;
    height: 32px;
    padding: 0 8px;
    border: 1px solid var(--pl-border);
    border-radius: 6px;
    background: var(--pl-bg);
    color: var(--pl-muted-fg);
    transition: border-color 0.14s ease, box-shadow 0.14s ease;
  }

  .content-box:focus-within {
    border-color: color-mix(in srgb, var(--pl-primary) 65%, var(--pl-border));
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--pl-primary) 15%, transparent);
  }

  .content-input {
    flex: 1;
    min-width: 0;
    height: 100%;
    border: 0;
    outline: none;
    background: transparent;
    color: var(--pl-fg);
    font-size: 13px;
  }

  .content-input::placeholder {
    color: color-mix(in srgb, var(--pl-muted-fg) 80%, transparent);
  }

  .clear-btn {
    width: 22px;
    height: 22px;
  }

  .wildcard-toggle {
    white-space: nowrap;
    color: var(--pl-muted-fg);
  }

  .advanced-panel {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 10px;
    border: 1px solid var(--pl-border);
    border-radius: 7px;
    background: color-mix(in srgb, var(--pl-muted) 42%, var(--pl-bg));
  }

  .advanced-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(190px, 1fr));
    gap: 8px 10px;
  }

  .adv-field {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }

  .advanced-extras {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
  }

  .hint-text {
    font-size: 12px;
  }

  .extend-section {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .extend-grid {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .extend-row {
    display: flex;
    align-items: center;
    gap: 6px;
    max-width: 560px;
  }

  .extend-row .input {
    flex: 1;
  }

  .add-extend {
    align-self: flex-start;
  }

  .error-banner {
    margin: 8px 14px 0;
    align-items: center;
  }

  .banner-text {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .results-meta {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
    padding: 7px 14px;
    font-size: 12px;
    border-bottom: 1px solid var(--pl-border);
  }

  .meta-left,
  .meta-right {
    display: flex;
    align-items: center;
    gap: 7px;
    flex-wrap: wrap;
  }

  .page-size-label {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-size: 12px;
  }

  .select-sm {
    height: 26px;
    padding: 0 6px;
    font-size: 12px;
  }

  .page-info {
    min-width: 54px;
    text-align: center;
  }

  .truncation-banner {
    margin: 8px 14px 0;
  }

  .results-body {
    display: flex;
    flex: 1;
    min-height: 0;
  }

  .table-wrap {
    flex: 1;
    min-width: 0;
    overflow: auto;
  }

  .log-table {
    width: 100%;
    min-width: 840px;
    border-collapse: collapse;
    table-layout: fixed;
    font-size: 12.5px;
  }

  .log-table col.col-time {
    width: 190px;
  }

  .log-table col.col-level {
    width: 68px;
  }

  .log-table col.col-app {
    width: 145px;
  }

  .log-table col.col-env {
    width: 76px;
  }

  .log-table col.col-server {
    width: 180px;
  }

  .log-table thead th {
    position: sticky;
    top: 0;
    z-index: 2;
    padding: 6px 10px;
    border-bottom: 1px solid var(--pl-border);
    background: color-mix(in srgb, var(--pl-card) 92%, var(--pl-bg));
    color: var(--pl-muted-fg);
    font-size: 11.5px;
    font-weight: 600;
    text-align: left;
    white-space: nowrap;
  }

  .log-table tbody td {
    padding: 5px 10px;
    border-bottom: 1px solid color-mix(in srgb, var(--pl-border) 65%, transparent);
    vertical-align: top;
    overflow: hidden;
  }

  .log-table tbody tr {
    cursor: pointer;
  }

  .log-table tbody tr:hover td {
    background: color-mix(in srgb, var(--pl-primary) 5%, transparent);
  }

  .log-table tbody tr.selected td {
    background: color-mix(in srgb, var(--pl-primary) 10%, transparent);
  }

  .log-table tbody tr:focus-visible {
    outline: none;
  }

  .log-table tbody tr:focus-visible td {
    border-top: 1px solid color-mix(in srgb, var(--pl-primary) 55%, var(--pl-border));
    border-bottom: 1px solid color-mix(in srgb, var(--pl-primary) 55%, var(--pl-border));
  }

  .time-cell {
    white-space: nowrap;
    color: var(--pl-muted-fg);
    font-size: 11.5px;
  }

  .ellipsis {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* Keep td cells as table-cells; display:block on a td breaks column alignment. */
  .log-table td.ellipsis {
    display: table-cell;
  }

  .server-cell {
    line-height: 1.3;
  }

  .class-line {
    font-size: 11px;
  }

  .content-cell {
    white-space: nowrap;
    text-overflow: ellipsis;
    font-family: var(--pl-mono);
    font-size: 12px;
    line-height: 1.35;
  }

  .detail-pane {
    display: flex;
    flex-direction: column;
    width: min(460px, 46%);
    min-width: 320px;
    border-left: 1px solid var(--pl-border);
    background: color-mix(in srgb, var(--pl-card) 75%, var(--pl-bg));
    flex: none;
  }

  .detail-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 7px 8px 7px 14px;
    border-bottom: 1px solid var(--pl-border);
    font-size: 13px;
  }

  .detail-scroll {
    display: flex;
    flex-direction: column;
    gap: 14px;
    flex: 1;
    min-height: 0;
    padding: 12px 14px 20px;
    overflow: auto;
  }

  .wrap {
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  .trace-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 6px;
  }

  .detail-section {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .detail-section-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .detail-section-head .field-label {
    margin-bottom: 0;
  }

  .content-warning {
    font-size: 11.5px;
    padding: 6px 8px;
  }

  .detail-content {
    max-height: 46vh;
    font-size: 12px;
    white-space: pre-wrap;
  }

  .extra-grid {
    grid-template-columns: minmax(90px, auto) minmax(0, 1fr);
    font-size: 12px;
  }

  .raw-details {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .raw-details summary {
    cursor: pointer;
    font-size: 12px;
    color: var(--pl-muted-fg);
    user-select: none;
  }

  .raw-actions {
    display: flex;
    justify-content: flex-end;
  }

  .raw-json {
    max-height: 260px;
  }

  @media (max-width: 900px) {
    .detail-pane {
      position: absolute;
      right: 0;
      top: 0;
      bottom: 0;
      z-index: 5;
      width: min(460px, 92%);
      box-shadow: -14px 0 34px rgba(0, 0, 0, 0.16);
    }

    .results-body {
      position: relative;
    }
  }
</style>
