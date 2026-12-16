<script>
  import { onDestroy, onMount } from "svelte";
  import Icon from "./components/Icon.svelte";
  import ConfirmModal from "./components/ConfirmModal.svelte";
  import LogsView from "./components/LogsView.svelte";
  import TraceView from "./components/TraceView.svelte";
  import AppsView from "./components/AppsView.svelte";
  import AlarmsView from "./components/AlarmsView.svelte";
  import SystemView from "./components/SystemView.svelte";
  import { copy } from "./lib/copy.js";
  import { loadPrefs, savePrefs } from "./lib/prefs.js";

  let locale = $state("en");
  const text = $derived(locale.toLowerCase().startsWith("zh") ? copy.zh : copy.en);
  let colorScheme = $state("light");
  let context = $state({});
  let ready = $state(false);
  let activeTab = $state("logs");
  let status = $state(null);
  let statusLoading = $state(false);
  let statusError = $state("");
  let statusSeq = 0;
  let toast = $state(null);
  let toastTimer;
  let confirmState = $state(null);
  let seedCounter = 0;
  let logsSeed = $state(null);
  let traceSeed = $state(null);

  const connectionId = $derived(context?.connectionId || "");
  const tabs = $derived([
    { id: "logs", label: text.logsTab, icon: "search" },
    { id: "trace", label: text.traceTab, icon: "activity" },
    { id: "apps", label: text.appsTab, icon: "folder" },
    { id: "alarms", label: text.alarmsTab, icon: "bell" },
    { id: "system", label: text.systemTab, icon: "server" },
  ]);

  $effect(() => {
    document.documentElement.lang = text.locale;
  });

  $effect(() => {
    document.documentElement.style.colorScheme = colorScheme;
  });

  onMount(() => {
    const applyTheme = (theme) => {
      colorScheme = theme?.appearance === "dark" ? "dark" : "light";
    };
    applyTheme(window.dbxPlugin?.theme);

    const offContext = window.dbxPlugin.onContext((value) => {
      context = value || {};
      status = null;
      statusError = "";
      logsSeed = null;
      traceSeed = null;
      void refreshStatus();
    });

    const onEnv = (event) => {
      const detail = event.detail || {};
      if (typeof detail.locale === "string") locale = detail.locale;
      if (detail.theme) applyTheme(detail.theme);
    };
    document.addEventListener("dbx-plugin-env", onEnv);

    const prefsPromise = loadPrefs("ui");
    window.dbxPlugin.ready.then(async (value) => {
      context = value || {};
      locale = window.dbxPlugin.locale || "en";
      const prefs = await prefsPromise;
      if (typeof prefs.tab === "string" && ["logs", "trace", "apps", "alarms", "system"].includes(prefs.tab)) {
        activeTab = prefs.tab;
      }
      ready = true;
      void refreshStatus();
    });

    return () => {
      offContext?.();
      document.removeEventListener("dbx-plugin-env", onEnv);
      clearTimeout(toastTimer);
    };
  });

  onDestroy(() => clearTimeout(toastTimer));

  async function refreshStatus() {
    if (!connectionId) {
      status = null;
      statusError = "";
      statusLoading = false;
      return;
    }
    const seq = ++statusSeq;
    statusLoading = true;
    statusError = "";
    try {
      const response = await window.dbxPlugin.invoke("plumelog/status", { connectionId });
      if (seq !== statusSeq) return;
      status = response;
    } catch (requestError) {
      if (seq !== statusSeq) return;
      statusError = requestError?.message || String(requestError);
      status = null;
    } finally {
      if (seq === statusSeq) statusLoading = false;
    }
  }

  function switchTab(tab) {
    if (activeTab === tab) return;
    activeTab = tab;
    savePrefs("ui", { tab });
  }

  function notify(message, kind = "info") {
    toast = { id: Date.now(), kind, message };
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => {
      toast = null;
    }, 2800);
  }

  function askConfirm(options = {}) {
    return new Promise((resolve) => {
      confirmState = { ...options, resolve };
    });
  }

  function resolveConfirm(value) {
    const current = confirmState;
    confirmState = null;
    current?.resolve?.(value);
  }

  function openTrace(traceId) {
    if (!traceId) return;
    traceSeed = { traceId: String(traceId), nonce: ++seedCounter };
    switchTab("trace");
  }

  function searchTraceInLogs(traceId) {
    if (!traceId) return;
    logsSeed = { traceId: String(traceId), app: null, nonce: ++seedCounter };
    switchTab("logs");
  }

  function searchLogsForApp(appName, env) {
    logsSeed = { traceId: null, app: String(appName || ""), env: String(env || ""), nonce: ++seedCounter };
    switchTab("logs");
  }
</script>

<svelte:head><title>PlumeLog</title></svelte:head>

{#if !ready}
  <div class="app-loading">
    <span class="spinner"></span>
  </div>
{:else}
  <div class="app-shell">
    <header class="app-header">
      <div class="brand">
        <svg class="brand-logo" viewBox="0 0 64 64" aria-hidden="true">
          <defs>
            <linearGradient id="pl-app-logo" x1="8" y1="8" x2="56" y2="56" gradientUnits="userSpaceOnUse">
              <stop stop-color="#0f172a"></stop>
              <stop offset="0.55" stop-color="#1d4ed8"></stop>
              <stop offset="1" stop-color="#0ea5e9"></stop>
            </linearGradient>
          </defs>
          <rect width="64" height="64" rx="15" fill="url(#pl-app-logo)"></rect>
          <path d="M15 19h25M15 28h17M15 37h21M15 46h11" fill="none" stroke="#fff" stroke-width="4" stroke-linecap="round" opacity=".95"></path>
          <circle cx="43" cy="41" r="9" fill="#fff" opacity=".96"></circle>
          <circle cx="43" cy="41" r="5.2" fill="none" stroke="#1d4ed8" stroke-width="3"></circle>
          <path d="m46.8 44.8 6.2 6.2" fill="none" stroke="#fff" stroke-width="4" stroke-linecap="round"></path>
        </svg>
        <span class="brand-copy">
          <span class="brand-name">{text.appName}</span>
          <span class="brand-tagline">{text.brandTagline}</span>
        </span>
      </div>

      {#if connectionId}
        <nav class="tabs" aria-label="PlumeLog sections">
          {#each tabs as tab}
            <button
              type="button"
              class="tab"
              class:active={activeTab === tab.id}
              aria-current={activeTab === tab.id ? "page" : undefined}
              onclick={() => switchTab(tab.id)}
            >
              <Icon name={tab.icon} size={14} />
              <span>{tab.label}</span>
            </button>
          {/each}
        </nav>

        <div class="header-right">
          {#if status?.readOnly}
            <span class="badge read-only" title={text.readOnlyHint}>{text.readOnlyBadge}</span>
          {/if}
          <button
            type="button"
            class="status-pill"
            class:error={!!statusError}
            title={statusError || text.systemHeadline}
            onclick={() => switchTab("system")}
          >
            {#if statusLoading && !status}
              <span class="spinner"></span>
            {:else}
              <span class="status-dot" class:on={!!status}></span>
            {/if}
            <span class="status-label">
              {status?.runModel || (statusError ? text.statusUnavailable : statusLoading ? text.statusLoading : text.statusUnavailable)}
            </span>
          </button>
          <button
            type="button"
            class="icon-btn"
            aria-label={text.refresh}
            title={text.refresh}
            disabled={statusLoading}
            onclick={() => void refreshStatus()}
          >
            <Icon name="refresh" size={15} />
          </button>
        </div>
      {/if}
    </header>

    {#if !connectionId}
      <main class="no-connection">
        <div class="empty-state">
          <Icon name="server" size={26} />
          <strong>{text.connectionMissing}</strong>
        </div>
      </main>
    {:else}
      <main class="app-main">
        <div class="view" class:active={activeTab === "logs"}>
          <LogsView
            {text}
            {connectionId}
            active={activeTab === "logs"}
            seed={logsSeed}
            onNotify={notify}
            onOpenTrace={openTrace}
          />
        </div>
        <div class="view" class:active={activeTab === "trace"}>
          <TraceView
            {text}
            {connectionId}
            seed={traceSeed}
            onNotify={notify}
            onSearchInLogs={searchTraceInLogs}
          />
        </div>
        <div class="view" class:active={activeTab === "apps"}>
          <AppsView
            {text}
            {connectionId}
            active={activeTab === "apps"}
            readOnly={!!status?.readOnly}
            onNotify={notify}
            askConfirm={askConfirm}
            onSearchLogs={searchLogsForApp}
          />
        </div>
        <div class="view" class:active={activeTab === "alarms"}>
          <AlarmsView
            {text}
            {connectionId}
            active={activeTab === "alarms"}
            readOnly={!!status?.readOnly}
            onNotify={notify}
            askConfirm={askConfirm}
          />
        </div>
        <div class="view" class:active={activeTab === "system"}>
          <SystemView
            {text}
            {connectionId}
            {status}
            {statusLoading}
            {statusError}
            onRefreshStatus={refreshStatus}
            onNotify={notify}
          />
        </div>
      </main>
    {/if}

    {#if toast}
      <div class="toast" class:toast-error={toast.kind === "error"} class:toast-success={toast.kind === "success"} role="status">
        <Icon name={toast.kind === "error" ? "alert" : toast.kind === "success" ? "check" : "info"} size={14} />
        <span>{toast.message}</span>
      </div>
    {/if}

    <ConfirmModal
      open={!!confirmState}
      title={confirmState?.title || text.confirmDialog}
      message={confirmState?.message || ""}
      detail={confirmState?.detail || ""}
      confirmText={confirmState?.confirmText || text.confirm}
      cancelText={confirmState?.cancelText || text.cancel}
      tone={confirmState?.tone || "danger"}
      onConfirm={() => resolveConfirm(true)}
      onCancel={() => resolveConfirm(false)}
    />
  </div>
{/if}

<style>
  .app-loading {
    display: flex;
    align-items: center;
    justify-content: center;
    height: 100%;
  }

  .app-shell {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    background: transparent;
    color: var(--pl-fg);
  }

  .app-header {
    position: relative;
    z-index: 20;
    display: flex;
    align-items: center;
    gap: 16px;
    height: 56px;
    padding: 0 16px;
    border-bottom: 1px solid color-mix(in srgb, var(--pl-border) 85%, var(--pl-fg) 8%);
    background:
      linear-gradient(180deg, color-mix(in srgb, var(--pl-card) 90%, transparent), color-mix(in srgb, var(--pl-card) 72%, transparent));
    backdrop-filter: blur(14px);
    box-shadow:
      0 1px 0 color-mix(in srgb, var(--pl-bg) 70%, transparent) inset,
      0 8px 24px color-mix(in srgb, var(--pl-fg) 4%, transparent);
    flex: none;
  }

  .app-header::after {
    content: "";
    position: absolute;
    left: 0;
    right: 0;
    bottom: -1px;
    height: 1px;
    background: linear-gradient(90deg, transparent, color-mix(in srgb, var(--pl-primary) 38%, transparent) 18%, transparent 62%);
    pointer-events: none;
  }

  .brand {
    display: flex;
    align-items: center;
    gap: 10px;
    flex: none;
  }

  .brand-logo {
    width: 30px;
    height: 30px;
    border-radius: 8px;
    display: block;
    box-shadow:
      0 4px 12px color-mix(in srgb, var(--pl-primary) 26%, transparent),
      0 0 0 1px color-mix(in srgb, var(--pl-fg) 8%, transparent);
  }

  .brand-copy {
    display: flex;
    flex-direction: column;
    line-height: 1.05;
    gap: 3px;
  }

  .brand-name {
    font-size: 15px;
    font-weight: 750;
    letter-spacing: -0.02em;
  }

  .brand-tagline {
    color: var(--pl-muted-fg);
    font-family: var(--pl-mono);
    font-size: 8.5px;
    font-weight: 500;
    letter-spacing: 0.16em;
    text-transform: uppercase;
    opacity: 0.85;
  }

  .tabs {
    display: flex;
    align-items: center;
    gap: 2px;
    min-width: 0;
    padding: 3px;
    border: 1px solid color-mix(in srgb, var(--pl-border) 78%, transparent);
    border-radius: 10px;
    background: color-mix(in srgb, var(--pl-muted) 42%, transparent);
    overflow-x: auto;
  }

  .tab {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 29px;
    padding: 0 12px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--pl-muted-fg);
    font-size: 12.5px;
    font-weight: 550;
    white-space: nowrap;
    transition:
      background 0.15s ease,
      color 0.15s ease,
      box-shadow 0.15s ease;
  }

  .tab:hover {
    color: var(--pl-fg);
    background: color-mix(in srgb, var(--pl-card) 55%, transparent);
  }

  .tab.active {
    color: var(--pl-primary);
    background: var(--pl-card);
    font-weight: 650;
    box-shadow:
      0 1px 1px rgba(9, 9, 11, 0.06),
      0 0 0 1px color-mix(in srgb, var(--pl-border) 70%, transparent);
  }

  .header-right {
    display: flex;
    align-items: center;
    gap: 7px;
    margin-left: auto;
    flex: none;
  }

  .read-only {
    height: 24px;
    color: var(--pl-warning);
    background: color-mix(in srgb, var(--pl-warning) 12%, var(--pl-bg));
    border-color: color-mix(in srgb, var(--pl-warning) 28%, transparent);
  }

  .status-pill {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    height: 30px;
    max-width: 190px;
    padding: 0 11px;
    border: 1px solid color-mix(in srgb, var(--pl-border) 84%, var(--pl-fg) 7%);
    border-radius: 999px;
    background: color-mix(in srgb, var(--pl-card) 90%, var(--pl-bg));
    color: var(--pl-muted-fg);
    font-family: var(--pl-mono);
    font-size: 11px;
    font-weight: 500;
    letter-spacing: 0.015em;
    box-shadow: var(--pl-shadow-xs);
    transition:
      background 0.15s ease,
      border-color 0.15s ease,
      color 0.15s ease;
  }

  .status-pill:hover {
    border-color: color-mix(in srgb, var(--pl-success) 35%, var(--pl-border));
    background: var(--pl-card);
    color: var(--pl-fg);
  }

  .status-pill.error {
    border-color: color-mix(in srgb, var(--pl-destructive) 32%, var(--pl-border));
    color: var(--pl-destructive);
  }

  .status-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--pl-muted-fg);
    flex: none;
  }

  .status-dot.on {
    color: var(--pl-success);
    background: var(--pl-success);
    animation: pl-pulse 2.4s ease-in-out infinite;
  }

  .status-label {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .app-main {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
  }

  .view {
    display: none;
    flex: 1;
    min-height: 0;
  }

  .view.active {
    display: flex;
    flex-direction: column;
  }

  .no-connection {
    display: flex;
    flex: 1;
    align-items: center;
    justify-content: center;
  }

  .toast {
    position: fixed;
    right: 18px;
    bottom: 18px;
    z-index: 70;
    display: flex;
    align-items: center;
    gap: 9px;
    max-width: min(430px, calc(100vw - 36px));
    padding: 10px 14px;
    border: 1px solid color-mix(in srgb, var(--pl-fg) 18%, transparent);
    border-radius: 10px;
    background: color-mix(in srgb, var(--pl-fg) 93%, var(--pl-bg));
    color: var(--pl-bg);
    box-shadow: 0 16px 40px rgba(0, 0, 0, 0.24);
    font-size: 12.5px;
    font-weight: 500;
    animation: pl-fade-up 0.18s ease-out both;
  }

  .toast-success :global(svg) {
    color: var(--pl-success);
  }

  .toast-success {
    border-color: color-mix(in srgb, var(--pl-success) 45%, transparent);
  }

  .toast-error :global(svg) {
    color: var(--pl-destructive);
  }

  .toast-error {
    border-color: color-mix(in srgb, var(--pl-destructive) 45%, transparent);
  }

  @media (max-width: 760px) {
    .brand-copy {
      display: none;
    }

    .app-header {
      gap: 8px;
      padding: 0 8px;
      height: 52px;
    }

    .tab {
      padding: 0 9px;
    }
  }
</style>
