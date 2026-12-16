<script>
  import Icon from "./Icon.svelte";
  import { copyText } from "../lib/prefs.js";

  let { text, connectionId, active, readOnly = false, onNotify, askConfirm, onSearchLogs } = $props();

  let source = $state("cache");
  let filter = $state("");
  let apps = $state([]);
  let loading = $state(false);
  let error = $state("");
  let empty = $state(false);
  let selected = $state(null);
  let loadedFor = $state("");
  let loadSeq = 0;

  let extend = $state({ appName: "", loading: false, error: "", fields: [], redisMissing: false });
  let extendSeq = 0;
  let fieldKey = $state("");
  let fieldName = $state("");
  let addError = $state("");
  let busy = $state("");

  const filteredApps = $derived.by(() => {
    const query = filter.trim().toLowerCase();
    if (!query) return apps;
    return apps.filter((entry) => {
      const haystack = `${entry.app || ""} ${entry.env || ""} ${entry.key || ""}`.toLowerCase();
      return haystack.includes(query);
    });
  });

  $effect(() => {
    const cid = connectionId;
    if (!cid) {
      loadedFor = "";
      apps = [];
      selected = null;
      error = "";
      empty = false;
      loading = false;
      extend = { appName: "", loading: false, error: "", fields: [], redisMissing: false };
      return;
    }
    if (loadedFor && cid !== loadedFor) {
      loadedFor = "";
      apps = [];
      selected = null;
      error = "";
      empty = false;
      extend = { appName: "", loading: false, error: "", fields: [], redisMissing: false };
      loadSeq += 1;
      extendSeq += 1;
      loading = false;
    }
  });

  $effect(() => {
    if (!active || !connectionId || loadedFor === connectionId) return;
    loadedFor = connectionId;
    void loadApps(source);
  });

  async function loadApps(requestedSource = source) {
    if (!connectionId) return;
    const seq = ++loadSeq;
    loading = true;
    error = "";
    try {
      const data = await window.dbxPlugin.invoke("plumelog/apps", { connectionId, source: requestedSource });
      if (seq !== loadSeq) return;
      apps = Array.isArray(data?.apps) ? data.apps : [];
      empty = !!data?.empty || apps.length === 0;
      if (selected) {
        const next = apps.find((entry) => entry.key === selected.key);
        selected = next || null;
        if (!next) {
          extend = { appName: "", loading: false, error: "", fields: [], redisMissing: false };
        }
      }
    } catch (requestError) {
      if (seq !== loadSeq) return;
      error = requestError?.message || String(requestError);
      apps = [];
      empty = false;
    } finally {
      if (seq === loadSeq) loading = false;
    }
  }

  async function loadExtendFields(appName) {
    const seq = ++extendSeq;
    extend = { appName, loading: true, error: "", fields: [], redisMissing: false };
    addError = "";
    try {
      const data = await window.dbxPlugin.invoke("plumelog/extendFields", { connectionId, appName });
      if (seq !== extendSeq) return;
      extend = {
        appName,
        loading: false,
        error: "",
        fields: Array.isArray(data?.fields) ? data.fields : [],
        redisMissing: !!data?.redisMissing,
      };
    } catch (requestError) {
      if (seq !== extendSeq) return;
      extend = {
        appName,
        loading: false,
        error: requestError?.message || String(requestError),
        fields: [],
        redisMissing: false,
      };
    }
  }

  function selectApp(entry) {
    selected = entry;
    fieldKey = "";
    fieldName = "";
    addError = "";
    void loadExtendFields(entry.app || entry.key || "");
  }

  function changeSource(event) {
    source = event.currentTarget.value;
    void loadApps(source);
  }

  function handleAddKeydown(event) {
    if (event.key === "Enter" && event.target?.tagName === "INPUT") {
      event.preventDefault();
      void addField();
    }
  }

  async function addField() {
    if (!selected || busy) return;
    const appName = selected.app || selected.key || "";
    const key = fieldKey.trim();
    const name = fieldName.trim();
    if (!key || !name) {
      addError = text.invalidExtendRow;
      return;
    }
    busy = "add";
    addError = "";
    try {
      await window.dbxPlugin.invoke("plumelog/extendAdd", { connectionId, appName, field: key, fieldName: name });
      fieldKey = "";
      fieldName = "";
      onNotify?.(text.appsExtendAdded, "success");
      await loadExtendFields(appName);
    } catch (requestError) {
      addError = requestError?.message || String(requestError);
    } finally {
      busy = "";
    }
  }

  async function deleteField(field) {
    if (!selected || busy) return;
    const appName = selected.app || selected.key || "";
    const confirmed = await askConfirm?.({
      title: text.appsExtendConfirmDeleteTitle,
      message: text.appsExtendConfirmDelete.replace("{field}", field).replace("{app}", appName),
      confirmText: text.delete,
      cancelText: text.cancel,
      tone: "danger",
    });
    if (!confirmed) return;
    busy = `delete:${field}`;
    addError = "";
    try {
      await window.dbxPlugin.invoke("plumelog/extendDelete", { connectionId, appName, field });
      onNotify?.(text.appsExtendDeleted, "success");
      await loadExtendFields(appName);
    } catch (requestError) {
      addError = requestError?.message || String(requestError);
    } finally {
      busy = "";
    }
  }

  async function copyFieldKey(field) {
    try {
      await copyText(field);
      onNotify?.(text.copied, "success");
    } catch {
      onNotify?.(text.copyFailed, "error");
    }
  }

  function searchLogsForSelected() {
    if (!selected) return;
    onSearchLogs?.(selected.app || selected.key || "", selected.env || "");
  }
</script>

<div class="apps-view">
  <div class="apps-toolbar">
    <div class="toolbar-title">
      <strong>{text.appsHeadline}</strong>
      <span class="muted">{text.appsSubtitle}</span>
    </div>
    <div class="toolbar-controls">
      <label class="source-control">
        <span class="muted">{text.appsSource}</span>
        <select class="select" value={source} onchange={changeSource} disabled={loading}>
          <option value="cache">{text.appsSourceCache}</option>
          <option value="es">{text.appsSourceEs}</option>
        </select>
      </label>
      <div class="filter-box">
        <Icon name="search" size={14} />
        <input class="filter-input" placeholder={text.appsFilterPlaceholder} aria-label={text.appsFilter} bind:value={filter} />
      </div>
      <button type="button" class="btn" onclick={() => void loadApps(source)} disabled={loading || !connectionId}>
        {#if loading}
          <span class="spinner"></span>
        {:else}
          <Icon name="refresh" size={14} />
        {/if}
        {text.refresh}
      </button>
    </div>
  </div>

  {#if error}
    <div class="banner banner-error apps-error" role="alert">
      <Icon name="alert" size={14} />
      <span class="banner-text">{error}</span>
      <button type="button" class="btn btn-sm" onclick={() => void loadApps(source)}>{text.retry}</button>
    </div>
  {/if}

  <div class="apps-body">
    <div class="apps-list-pane">
      <div class="list-meta muted">
        {#if loading && apps.length === 0}
          <span class="spinner"></span>
          <span>{text.loading}</span>
        {:else}
          <span>{text.appsCount.replace("{count}", String(filteredApps.length))}</span>
        {/if}
      </div>
      <div class="apps-list">
        {#if loading && apps.length === 0}
          <div class="empty-state">
            <span class="spinner"></span>
            <p>{text.loading}</p>
          </div>
        {:else if empty}
          <div class="empty-state">
            <Icon name="list" size={20} />
            <strong>{text.appsEmpty}</strong>
            <p>{text.appsEmptyHint}</p>
          </div>
        {:else if filteredApps.length === 0}
          <div class="empty-state">
            <Icon name="search" size={20} />
            <strong>{text.noHits}</strong>
          </div>
        {:else}
          {#each filteredApps as entry (entry.key)}
            <button
              type="button"
              class="app-item"
              class:selected={selected && selected.key === entry.key}
              onclick={() => selectApp(entry)}
            >
              <span class="app-main">
                <span class="app-name">{entry.app || entry.key}</span>
                {#if entry.env}
                  <span class="badge">{entry.env}</span>
                {/if}
              </span>
              <span class="app-sub muted mono">{entry.key}</span>
              {#if entry.count !== undefined}
                <span class="app-count muted">{entry.count}</span>
              {/if}
            </button>
          {/each}
        {/if}
      </div>
    </div>

    <div class="apps-detail-pane">
      {#if !selected}
        <div class="empty-state">
          <Icon name="folder" size={22} />
          <strong>{text.appsSelectHint}</strong>
        </div>
      {:else}
        <div class="detail-head">
          <div class="detail-title">
            <strong>{text.appsExtendTitle.replace("{app}", selected.app || selected.key || "")}</strong>
            <span class="muted">{text.appsExtendHint}</span>
          </div>
          <button type="button" class="btn btn-sm" onclick={searchLogsForSelected}>
            <Icon name="search" size={13} />
            {text.appsSearchLogs}
          </button>
        </div>

        <div class="detail-body">
          {#if readOnly}
            <div class="banner banner-notice">
              <Icon name="info" size={14} />
              {text.readOnlyHint}
            </div>
          {/if}

          {#if extend.loading}
            <div class="inline-loading">
              <span class="spinner"></span>
              <span class="muted">{text.loading}</span>
            </div>
          {:else if extend.error}
            <div class="banner banner-error" role="alert">
              <Icon name="alert" size={14} />
              <span class="banner-text">{extend.error}</span>
              <button type="button" class="btn btn-sm" onclick={() => void loadExtendFields(selected.app || selected.key || "")}>
                {text.retry}
              </button>
            </div>
          {:else if extend.redisMissing}
            <div class="banner banner-notice">
              <Icon name="info" size={14} />
              {text.appsExtendMissing}
            </div>
          {:else if extend.fields.length === 0}
            <div class="empty-state compact">
              <Icon name="sliders" size={20} />
              <strong>{text.appsExtendEmpty}</strong>
            </div>
          {:else}
            <div class="field-list">
              {#each extend.fields as item (item.field)}
                <div class="field-row">
                  <div class="field-info">
                    <span class="mono field-key">{item.field}</span>
                    <span class="muted">{item.name || "—"}</span>
                  </div>
                  <div class="field-actions">
                    <button type="button" class="icon-btn" title={text.copy} aria-label={text.copy} onclick={() => void copyFieldKey(item.field)}>
                      <Icon name="copy" size={13} />
                    </button>
                    {#if !readOnly}
                      <button
                        type="button"
                        class="icon-btn danger"
                        title={text.appsExtendDelete}
                        aria-label={text.appsExtendDelete}
                        disabled={!!busy}
                        onclick={() => void deleteField(item.field)}
                      >
                        {#if busy === `delete:${item.field}`}
                          <span class="spinner"></span>
                        {:else}
                          <Icon name="trash" size={13} />
                        {/if}
                      </button>
                    {/if}
                  </div>
                </div>
              {/each}
            </div>
          {/if}

          {#if !extend.redisMissing}
            <!-- svelte-ignore a11y_no_noninteractive_element_interactions (Enter-to-add shortcut for the inputs inside) -->
            <div class="add-field-form" role="group" aria-label={text.appsExtendAdd} onkeydown={handleAddKeydown}>
              <span class="field-label">{text.appsExtendAdd}</span>
              <div class="add-field-row">
                <input
                  class="input mono"
                  placeholder={text.appsExtendFieldPlaceholder}
                  aria-label={text.appsExtendField}
                  bind:value={fieldKey}
                  disabled={readOnly || busy === "add"}
                />
                <input
                  class="input"
                  placeholder={text.appsExtendNamePlaceholder}
                  aria-label={text.appsExtendName}
                  bind:value={fieldName}
                  disabled={readOnly || busy === "add"}
                />
                <button type="button" class="btn btn-primary" disabled={readOnly || !!busy || !fieldKey.trim() || !fieldName.trim()} onclick={() => void addField()}>
                  {#if busy === "add"}
                    <span class="spinner"></span>
                  {:else}
                    <Icon name="plus" size={13} />
                  {/if}
                  {text.add}
                </button>
              </div>
              {#if readOnly}
                <span class="muted small">{text.readOnlyHint}</span>
              {/if}
              {#if addError}
                <div class="banner banner-error inline-error" role="alert">
                  <Icon name="alert" size={13} />
                  <span class="banner-text">{addError}</span>
                </div>
              {/if}
            </div>
          {/if}
        </div>
      {/if}
    </div>
  </div>
</div>

<style>
  .apps-view {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    background: var(--pl-bg);
  }

  .apps-toolbar {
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

  .toolbar-controls {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  .source-control {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-size: 12px;
  }

  .filter-box {
    display: flex;
    align-items: center;
    gap: 6px;
    height: 30px;
    padding: 0 8px;
    border: 1px solid var(--pl-border);
    border-radius: 6px;
    background: var(--pl-bg);
    color: var(--pl-muted-fg);
    width: 210px;
  }

  .filter-box:focus-within {
    border-color: color-mix(in srgb, var(--pl-primary) 65%, var(--pl-border));
  }

  .filter-input {
    flex: 1;
    min-width: 0;
    border: 0;
    outline: none;
    background: transparent;
    color: var(--pl-fg);
    font-size: 12.5px;
  }

  .apps-error {
    margin: 8px 14px 0;
    align-items: center;
  }

  .banner-text {
    flex: 1;
  }

  .apps-body {
    display: flex;
    flex: 1;
    min-height: 0;
  }

  .apps-list-pane {
    display: flex;
    flex-direction: column;
    width: 310px;
    flex: none;
    border-right: 1px solid var(--pl-border);
    min-height: 0;
  }

  .list-meta {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 7px 12px;
    border-bottom: 1px solid var(--pl-border);
    font-size: 12px;
  }

  .apps-list {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: 4px;
  }

  .app-item {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    grid-template-areas:
      "main count"
      "sub count";
    gap: 1px 8px;
    width: 100%;
    padding: 7px 9px;
    border: 1px solid transparent;
    border-radius: 6px;
    background: transparent;
    color: inherit;
    text-align: left;
  }

  .app-item:hover {
    background: var(--pl-accent);
  }

  .app-item.selected {
    background: color-mix(in srgb, var(--pl-primary) 10%, transparent);
    border-color: color-mix(in srgb, var(--pl-primary) 30%, var(--pl-border));
  }

  .app-main {
    grid-area: main;
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }

  .app-name {
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .app-sub {
    grid-area: sub;
    font-size: 11px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .app-count {
    grid-area: count;
    align-self: center;
    font-size: 11.5px;
  }

  .apps-detail-pane {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-width: 0;
    min-height: 0;
  }

  .detail-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
    padding: 10px 14px;
    border-bottom: 1px solid var(--pl-border);
  }

  .detail-title {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
    font-size: 12px;
  }

  .detail-title strong {
    font-size: 13px;
  }

  .detail-body {
    display: flex;
    flex-direction: column;
    gap: 12px;
    flex: 1;
    min-height: 0;
    padding: 14px;
    overflow: auto;
  }

  .inline-loading {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 14px 0;
  }

  .empty-state.compact {
    padding: 24px 12px;
  }

  .field-list {
    display: flex;
    flex-direction: column;
    border: 1px solid var(--pl-border);
    border-radius: 7px;
    overflow: hidden;
  }

  .field-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 7px 10px;
    border-bottom: 1px solid color-mix(in srgb, var(--pl-border) 70%, transparent);
  }

  .field-row:last-child {
    border-bottom: 0;
  }

  .field-info {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
    flex-wrap: wrap;
  }

  .field-key {
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .field-actions {
    display: flex;
    align-items: center;
    gap: 2px;
    flex: none;
  }

  .icon-btn.danger:hover:not(:disabled) {
    color: var(--pl-destructive);
    background: color-mix(in srgb, var(--pl-destructive) 10%, transparent);
  }

  .add-field-form {
    display: flex;
    flex-direction: column;
    gap: 6px;
    max-width: 620px;
    padding-top: 4px;
  }

  .add-field-row {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  .add-field-row .input {
    width: 190px;
  }

  .small {
    font-size: 11.5px;
  }

  .inline-error {
    padding: 6px 8px;
  }

  @media (max-width: 820px) {
    .apps-list-pane {
      width: 220px;
    }
  }

.apps-view {
    background: transparent;
  }

  .apps-toolbar {
    margin: 12px 14px 0;
    padding: 12px;
    border: 1px solid color-mix(in srgb, var(--pl-border) 86%, var(--pl-fg) 8%);
    border-radius: var(--pl-radius-lg);
    background: linear-gradient(180deg, color-mix(in srgb, var(--pl-card) 94%, var(--pl-bg)), color-mix(in srgb, var(--pl-card) 82%, var(--pl-bg)));
    box-shadow: var(--pl-shadow-sm);
  }

  .apps-error {
    margin: 10px 14px 0;
  }

  .filter-box {
    height: 34px;
    border-radius: 8px;
    background: color-mix(in srgb, var(--pl-bg) 86%, var(--pl-muted) 14%);
    box-shadow: inset 0 1px 2px color-mix(in srgb, var(--pl-fg) 4%, transparent);
  }

  .filter-box:focus-within {
    border-color: color-mix(in srgb, var(--pl-primary) 62%, var(--pl-border));
    box-shadow: var(--pl-ring);
  }

  .apps-body {
    margin: 0 14px 14px;
    overflow: hidden;
    border: 1px solid color-mix(in srgb, var(--pl-border) 88%, var(--pl-fg) 6%);
    border-radius: var(--pl-radius-lg);
    background: color-mix(in srgb, var(--pl-card) 88%, var(--pl-bg));
    box-shadow: var(--pl-shadow-sm);
  }

  .apps-list-pane {
    width: 320px;
  }

  .list-meta {
    padding: 10px 14px;
    font-size: 11.5px;
    letter-spacing: 0.02em;
    background: color-mix(in srgb, var(--pl-muted) 22%, transparent);
  }

  .apps-list {
    padding: 6px;
  }

  .app-item {
    padding: 8px 10px;
    border-radius: 8px;
    transition:
      background 0.14s ease,
      border-color 0.14s ease,
      box-shadow 0.14s ease;
  }

  .app-item:hover {
    background: color-mix(in srgb, var(--pl-primary) 5%, transparent);
  }

  .app-item.selected {
    background: color-mix(in srgb, var(--pl-primary) 9%, transparent);
    border-color: color-mix(in srgb, var(--pl-primary) 26%, transparent);
    box-shadow: inset 2px 0 0 var(--pl-primary);
  }

  .app-sub {
    color: color-mix(in srgb, var(--pl-muted-fg) 78%, transparent);
  }

  .app-count {
    padding: 1px 6px;
    border-radius: 999px;
    background: color-mix(in srgb, var(--pl-muted) 55%, transparent);
    font-variant-numeric: tabular-nums;
  }

  .detail-head {
    padding: 12px 16px;
    border-bottom: 1px solid var(--pl-border);
    background: color-mix(in srgb, var(--pl-card) 58%, transparent);
  }

  .detail-title strong {
    font-size: 13.5px;
    letter-spacing: -0.01em;
  }

  .detail-body {
    padding: 16px;
    gap: 14px;
  }

  .field-list {
    border-radius: 10px;
    background: color-mix(in srgb, var(--pl-card) 70%, transparent);
    box-shadow: var(--pl-shadow-xs);
  }

  .field-row {
    padding: 9px 12px;
    transition: background 0.13s ease;
  }

  .field-row:hover {
    background: color-mix(in srgb, var(--pl-primary) 4%, transparent);
  }

  .field-key {
    font-size: 12px;
    color: color-mix(in srgb, var(--pl-primary) 72%, var(--pl-fg));
  }

  .add-field-form {
    max-width: 660px;
    padding: 13px;
    border: 1px solid color-mix(in srgb, var(--pl-border) 80%, transparent);
    border-radius: 10px;
    background-color: color-mix(in srgb, var(--pl-muted) 30%, transparent);
    background-image: radial-gradient(color-mix(in srgb, var(--pl-fg) 6%, transparent) 0.7px, transparent 0.7px);
    background-size: 14px 14px;
  }
</style>
