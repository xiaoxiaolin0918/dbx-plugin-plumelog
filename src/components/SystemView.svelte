<script>
  import Icon from "./Icon.svelte";
  import { formatCount } from "../lib/format.js";
  import { copyText } from "../lib/prefs.js";

  let {
    text,
    connectionId,
    status,
    statusLoading,
    statusError,
    onRefreshStatus,
    onNotify,
  } = $props();

  let indexName = $state("plume_log_run_*");
  let indexResult = $state(null);
  let indexLoading = $state(false);
  let indexError = $state("");
  let indexSeq = 0;
  let lastConnection = $state("");

  const warnings = $derived(Array.isArray(status?.warnings) ? status.warnings : []);

  $effect(() => {
    const cid = connectionId;
    if (cid !== lastConnection) {
      lastConnection = cid;
      indexResult = null;
      indexError = "";
      indexLoading = false;
      indexSeq += 1;
    }
  });

  async function queryIndex() {
    if (!connectionId || indexLoading) return;
    const value = indexName.trim();
    if (!value) {
      indexError = text.indexRequired;
      return;
    }
    const seq = ++indexSeq;
    indexLoading = true;
    indexError = "";
    try {
      const response = await window.dbxPlugin.invoke("plumelog/indexInfo", { connectionId, index: value });
      if (seq !== indexSeq) return;
      indexResult = response;
    } catch (requestError) {
      if (seq !== indexSeq) return;
      indexError = requestError?.message || String(requestError);
      indexResult = null;
    } finally {
      if (seq === indexSeq) indexLoading = false;
    }
  }

  function usePattern(pattern) {
    indexName = pattern;
    if (connectionId) void queryIndex();
  }

  function indexResultText(result) {
    if (!result) return "";
    const value = result.format === "json" ? JSON.stringify(result.data, null, 2) : result.text || "";
    return value.length > 200000 ? `${value.slice(0, 200000)}\n…` : value;
  }

  async function copyIndexText() {
    if (!indexResult) return;
    const value =
      indexResult.format === "json"
        ? JSON.stringify(indexResult.data, null, 2)
        : indexResult.text || "";
    if (!value) return;
    try {
      await copyText(value);
      onNotify?.(text.copied, "success");
    } catch {
      onNotify?.(text.copyFailed, "error");
    }
  }
</script>

<div class="system-view">
  <div class="system-toolbar">
    <div class="toolbar-title">
      <strong>{text.systemHeadline}</strong>
      <span class="muted">{text.systemSubtitle}</span>
    </div>
    <button type="button" class="btn" disabled={statusLoading || !connectionId} onclick={() => onRefreshStatus?.()}>
      {#if statusLoading}
        <span class="spinner"></span>
      {:else}
        <Icon name="refresh" size={14} />
      {/if}
      {text.refresh}
    </button>
  </div>

  <div class="system-body">
    {#if statusError}
      <div class="banner banner-error" role="alert">
        <Icon name="alert" size={14} />
        <span class="banner-text">{statusError}</span>
        <button type="button" class="btn btn-sm" onclick={() => onRefreshStatus?.()}>{text.retry}</button>
      </div>
    {/if}

    {#if statusLoading && !status}
      <div class="empty-state">
        <span class="spinner"></span>
        <p>{text.statusLoading}</p>
      </div>
    {:else if status}
      <div class="cards-grid">
        <section class="card">
          <div class="card-head">
            <span class="card-icon"><Icon name="activity" size={15} /></span>
            <span class="field-label">{text.runModel}</span>
          </div>
          <div class="card-value">{status.runModel || text.runModelUnknown}</div>
          {#if status.baseUrl}
            <div class="card-sub mono muted">{status.baseUrl}</div>
          {/if}
        </section>

        <section class="card">
          <div class="card-head">
            <span class="card-icon"><Icon name="server" size={15} /></span>
            <span class="field-label">{text.queueDepth}</span>
          </div>
          {#if status.queueAvailable === false}
            <div class="card-value small">{text.queueUnavailable}</div>
          {:else}
            <div class="queue-grid">
              <div>
                <div class="queue-label muted">{text.runQueue}</div>
                <div class="card-value">{formatCount(status.runSize ?? 0)}</div>
              </div>
              <div>
                <div class="queue-label muted">{text.traceQueue}</div>
                <div class="card-value">{formatCount(status.traceSize ?? 0)}</div>
              </div>
            </div>
          {/if}
        </section>

        <section class="card">
          <div class="card-head">
            <span class="card-icon"><Icon name="sliders" size={15} /></span>
            <span class="field-label">{text.connectionInfo}</span>
          </div>
          <dl class="dl-grid conn-grid">
            <dt>{text.serverUrl}</dt>
            <dd class="mono wrap">{status.baseUrl || "—"}</dd>
            <dt>{text.pathPrefix}</dt>
            <dd class="mono">{status.pathPrefix || "—"}</dd>
            {#if status.username}
              <dt>{text.username}</dt>
              <dd>{status.username}</dd>
            {/if}
            <dt>{text.readOnly}</dt>
            <dd>{status.readOnly ? text.yes : text.no}</dd>
          </dl>
        </section>
      </div>

      {#if warnings.length > 0}
        <section class="card warnings-card">
          <div class="card-head">
            <span class="card-icon"><Icon name="alert" size={15} /></span>
            <span class="field-label">{text.warnings}</span>
          </div>
          {#each warnings as warning}
            <div class="banner banner-notice warning-item">
              <Icon name="info" size={13} />
              <span class="banner-text">{warning}</span>
            </div>
          {/each}
        </section>
      {/if}
    {:else if !statusError}
      <div class="empty-state">
        <Icon name="server" size={22} />
        <strong>{text.statusUnavailable}</strong>
      </div>
    {/if}

    <section class="card index-card">
      <div class="card-head index-head">
        <div class="index-title">
          <span class="card-icon"><Icon name="list" size={15} /></span>
          <div>
            <div class="field-label">{text.indexInfoHeadline}</div>
            <div class="muted index-hint">{text.indexInfoHint}</div>
          </div>
        </div>
        <div class="index-patterns">
          <button type="button" class="btn btn-sm" onclick={() => usePattern("plume_log_run_*")}>{text.runIndices}</button>
          <button type="button" class="btn btn-sm" onclick={() => usePattern("plume_log_trace_*")}>{text.traceIndices}</button>
        </div>
      </div>

      <div class="index-form">
        <input
          class="input mono index-input"
          placeholder={text.indexPlaceholder}
          aria-label={text.indexInfoQuery}
          bind:value={indexName}
          onkeydown={(event) => { if (event.key === "Enter") { event.preventDefault(); void queryIndex(); } }}
        />
        <button type="button" class="btn btn-primary" disabled={indexLoading || !connectionId} onclick={() => void queryIndex()}>
          {#if indexLoading}
            <span class="spinner"></span>
          {:else}
            <Icon name="search" size={14} />
          {/if}
          {indexLoading ? text.searching : text.indexInfoQuery}
        </button>
      </div>

      {#if indexError}
        <div class="banner banner-error" role="alert">
          <Icon name="alert" size={14} />
          <span class="banner-text">{indexError}</span>
        </div>
      {:else if indexResult}
        {#if indexResult.empty}
          <div class="banner banner-notice">
            <Icon name="info" size={14} />
            <span class="banner-text">{text.indexInfoEmpty}</span>
          </div>
        {:else}
          <div class="index-result-head">
            <span class="field-label">{indexResult.format === "json" ? text.rawJson : text.indexInfoText}</span>
            <button type="button" class="btn btn-sm btn-ghost" onclick={() => void copyIndexText()}>
              <Icon name="copy" size={12} />
              {text.copy}
            </button>
          </div>
          <pre class="code-block index-result">{indexResultText(indexResult)}</pre>
        {/if}
      {/if}
    </section>
  </div>
</div>

<style>
  .system-view {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    background: var(--pl-bg);
  }

  .system-toolbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
    padding: 10px 14px;
    border-bottom: 1px solid var(--pl-border);
    background: color-mix(in srgb, var(--pl-card) 82%, var(--pl-bg));
  }

  .toolbar-title {
    display: flex;
    align-items: baseline;
    gap: 8px;
    flex-wrap: wrap;
    font-size: 12px;
  }

  .toolbar-title strong {
    font-size: 13.5px;
  }

  .system-body {
    display: flex;
    flex-direction: column;
    gap: 12px;
    flex: 1;
    min-height: 0;
    padding: 14px;
    overflow: auto;
  }

  .banner-text {
    flex: 1;
  }

  .cards-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(230px, 1fr));
    gap: 12px;
  }

  .card {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 12px 14px;
    border: 1px solid var(--pl-border);
    border-radius: 8px;
    background: var(--pl-card);
    min-width: 0;
  }

  .card-head {
    display: flex;
    align-items: center;
    gap: 7px;
  }

  .card-head .field-label {
    margin-bottom: 0;
  }

  .card-icon {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 24px;
    height: 24px;
    border-radius: 6px;
    background: color-mix(in srgb, var(--pl-primary) 10%, transparent);
    color: var(--pl-primary);
    flex: none;
  }

  .card-value {
    font-size: 20px;
    font-weight: 650;
    line-height: 1.2;
    overflow-wrap: anywhere;
  }

  .card-value.small {
    font-size: 13px;
    font-weight: 500;
    color: var(--pl-muted-fg);
  }

  .card-sub {
    font-size: 11.5px;
    overflow-wrap: anywhere;
  }

  .queue-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 12px;
  }

  .queue-label {
    font-size: 11.5px;
    margin-bottom: 2px;
  }

  .conn-grid {
    font-size: 12px;
    grid-template-columns: minmax(76px, auto) minmax(0, 1fr);
  }

  .wrap {
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  .warnings-card {
    gap: 6px;
  }

  .warning-item {
    padding: 6px 8px;
  }

  .index-card {
    gap: 10px;
  }

  .index-head {
    align-items: flex-start;
    justify-content: space-between;
    flex-wrap: wrap;
  }

  .index-title {
    display: flex;
    align-items: flex-start;
    gap: 7px;
  }

  .index-hint {
    font-size: 11.5px;
    font-weight: 400;
  }

  .index-patterns {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }

  .index-form {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  .index-input {
    flex: 1;
    min-width: 220px;
    max-width: 460px;
  }

  .index-result-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  .index-result-head .field-label {
    margin-bottom: 0;
  }

  .index-result {
    max-height: 360px;
  }

.system-view {
    background: transparent;
  }

  .system-toolbar {
    margin: 12px 14px 0;
    padding: 10px 12px;
    border: 1px solid color-mix(in srgb, var(--pl-border) 86%, var(--pl-fg) 8%);
    border-radius: var(--pl-radius-lg);
    background: linear-gradient(180deg, color-mix(in srgb, var(--pl-card) 94%, var(--pl-bg)), color-mix(in srgb, var(--pl-card) 82%, var(--pl-bg)));
    box-shadow: var(--pl-shadow-sm);
  }

  .system-body {
    padding: 12px 14px 16px;
    gap: 12px;
  }

  .card {
    position: relative;
    gap: 9px;
    padding: 14px 15px;
    overflow: hidden;
    border: 1px solid color-mix(in srgb, var(--pl-border) 86%, var(--pl-fg) 6%);
    border-radius: 12px;
    background: linear-gradient(160deg, var(--pl-card), color-mix(in srgb, var(--pl-card) 86%, var(--pl-muted) 14%));
    box-shadow: var(--pl-shadow-sm);
  }

  .card::before {
    content: "";
    position: absolute;
    inset: 0 0 auto 0;
    height: 1px;
    background: linear-gradient(90deg, transparent, color-mix(in srgb, var(--pl-primary) 28%, transparent), transparent);
    pointer-events: none;
  }

  .card-icon {
    width: 28px;
    height: 28px;
    border-radius: 8px;
    background: linear-gradient(135deg, color-mix(in srgb, var(--pl-primary) 18%, transparent), color-mix(in srgb, var(--pl-primary) 6%, transparent));
    box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--pl-primary) 18%, transparent);
  }

  .card-value {
    font-family: var(--pl-mono);
    font-size: 21px;
    letter-spacing: -0.02em;
  }

  .card-sub {
    font-family: var(--pl-mono);
    font-size: 10.5px;
  }

  .queue-label {
    font-size: 10.5px;
    letter-spacing: 0.045em;
    text-transform: uppercase;
  }

  .conn-grid dt {
    font-size: 11px;
  }

  .warnings-card {
    background: color-mix(in srgb, var(--pl-warning) 4%, var(--pl-card));
  }

  .index-card {
    gap: 11px;
    padding: 15px;
  }

  .index-patterns .btn {
    height: 27px;
    border-radius: 999px;
  }

  .index-result {
    max-height: 380px;
  }
</style>
