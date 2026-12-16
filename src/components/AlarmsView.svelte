<script>
  import Icon from "./Icon.svelte";
  import TimeRange from "./TimeRange.svelte";
  import { defaultCustomRange, timeRangeToWindow } from "../lib/search.js";
  import {
    extraFields,
    formatCount,
    formatTimestamp,
    formatValue,
    hookLabel,
    levelKey,
    prettyContent,
    ruleEnabled,
    shortText,
  } from "../lib/format.js";
  import { copyText } from "../lib/prefs.js";

  let { text, connectionId, active, readOnly = false, onNotify, askConfirm } = $props();

  const MONITOR_INDEX = "plumelog_monitor_message_key";
  const initialCustom = defaultCustomRange();

  let subtab = $state("rules");
  let rules = $state([]);
  let rulesLoading = $state(false);
  let rulesError = $state("");
  let rulesRedisMissing = $state(false);
  let expandedRule = $state("");
  let busyRule = $state("");
  let rulesLoadedFor = $state("");
  let rulesSeq = 0;

  let timePreset = $state("24h");
  let customFrom = $state(initialCustom.fromLocal);
  let customTo = $state(initialCustom.toLocal);
  let messages = $state(null);
  let messagesLoading = $state(false);
  let messagesError = $state("");
  let messagesOffset = $state(0);
  let messagesSeq = 0;
  let messagesLoadedFor = $state("");
  let expandedMessage = $state("");
  const pageSize = 50;

  const messageHits = $derived(messages?.hits || []);
  const messageTotal = $derived(Number(messages?.total) || 0);
  const messagesFrom = $derived(Number(messages?.from ?? messagesOffset) || 0);
  const messageHasPrev = $derived(messagesFrom > 0);
  const messageHasNext = $derived(
    !!messages &&
      messageHits.length > 0 &&
      (Number.isFinite(messageTotal) ? messagesFrom + messageHits.length < messageTotal : messageHits.length >= pageSize),
  );

  $effect(() => {
    const cid = connectionId;
    if (!cid) {
      rulesLoadedFor = "";
      messagesLoadedFor = "";
      rules = [];
      messages = null;
      rulesError = "";
      messagesError = "";
      expandedRule = "";
      expandedMessage = "";
      return;
    }
    if (rulesLoadedFor && cid !== rulesLoadedFor) {
      rulesLoadedFor = "";
      messagesLoadedFor = "";
      rules = [];
      messages = null;
      rulesError = "";
      messagesError = "";
      expandedRule = "";
      expandedMessage = "";
      rulesRedisMissing = false;
      rulesSeq += 1;
      messagesSeq += 1;
      rulesLoading = false;
      messagesLoading = false;
    }
  });

  $effect(() => {
    if (!active || !connectionId) return;
    if (subtab === "rules" && rulesLoadedFor !== connectionId) {
      rulesLoadedFor = connectionId;
      void loadRules();
    }
    if (subtab === "messages" && messagesLoadedFor !== connectionId) {
      messagesLoadedFor = connectionId;
      void loadMessages(0);
    }
  });

  async function loadRules() {
    if (!connectionId) return;
    const seq = ++rulesSeq;
    rulesLoading = true;
    rulesError = "";
    try {
      const data = await window.dbxPlugin.invoke("plumelog/alarms", { connectionId });
      if (seq !== rulesSeq) return;
      rules = Array.isArray(data?.rules) ? data.rules : [];
      rulesRedisMissing = !!data?.redisMissing;
    } catch (requestError) {
      if (seq !== rulesSeq) return;
      rulesError = requestError?.message || String(requestError);
      rules = [];
      rulesRedisMissing = false;
    } finally {
      if (seq === rulesSeq) rulesLoading = false;
    }
  }

  async function loadMessages(targetOffset = messagesOffset) {
    if (!connectionId) return;
    const timeWindow = timeRangeToWindow(timePreset, customFrom, customTo);
    if (timeWindow.error) {
      messagesError = text.invalidTimeRange;
      return;
    }
    const seq = ++messagesSeq;
    messagesLoading = true;
    messagesError = "";
    expandedMessage = "";
    try {
      const response = await window.dbxPlugin.invoke(
        "plumelog/search",
        {
          connectionId,
          index: MONITOR_INDEX,
          fromMs: timeWindow.fromMs,
          toMs: timeWindow.toMs,
          size: pageSize,
          offset: targetOffset,
          highlight: true,
          order: "desc",
        },
        { timeoutMs: 60000 },
      );
      if (seq !== messagesSeq) return;
      messages = response;
      messagesOffset = Number(response?.from ?? targetOffset) || 0;
    } catch (requestError) {
      if (seq !== messagesSeq) return;
      messagesError = requestError?.message || String(requestError);
      messages = null;
    } finally {
      if (seq === messagesSeq) messagesLoading = false;
    }
  }

  function toggleRule(rule) {
    const id = String(rule?.id ?? "");
    expandedRule = expandedRule === id ? "" : id;
  }

  async function toggleRuleStatus(rule) {
    if (readOnly || busyRule) return;
    const id = String(rule?.id ?? "");
    const enabled = ruleEnabled(rule);
    const action = enabled ? text.alarmDisable : text.alarmEnable;
    const confirmed = await askConfirm?.({
      title: text.alarmConfirmToggleTitle,
      message: text.alarmConfirmToggleMessage
        .replace("{action}", action)
        .replace("{id}", id)
        .replace("{app}", String(rule?.appName || "—")),
      confirmText: action,
      cancelText: text.cancel,
      tone: "primary",
    });
    if (!confirmed) return;
    busyRule = id;
    try {
      await window.dbxPlugin.invoke("plumelog/alarmSetStatus", {
        connectionId,
        id,
        status: enabled ? 0 : 1,
      });
      onNotify?.(text.alarmUpdated, "success");
      await loadRules();
    } catch (requestError) {
      rulesError = requestError?.message || String(requestError);
    } finally {
      busyRule = "";
    }
  }

  async function deleteRule(rule) {
    if (readOnly || busyRule) return;
    const id = String(rule?.id ?? "");
    const confirmed = await askConfirm?.({
      title: text.alarmConfirmDeleteTitle,
      message: text.alarmConfirmDeleteMessage
        .replace("{id}", id)
        .replace("{app}", String(rule?.appName || "—")),
      confirmText: text.delete,
      cancelText: text.cancel,
      tone: "danger",
    });
    if (!confirmed) return;
    busyRule = id;
    try {
      await window.dbxPlugin.invoke("plumelog/alarmDelete", { connectionId, id });
      onNotify?.(text.alarmDeleted, "success");
      if (expandedRule === id) expandedRule = "";
      await loadRules();
    } catch (requestError) {
      rulesError = requestError?.message || String(requestError);
    } finally {
      busyRule = "";
    }
  }

  function switchSubtab(next) {
    if (subtab === next) return;
    subtab = next;
    if (next === "messages" && connectionId && messagesLoadedFor !== connectionId) {
      messagesLoadedFor = connectionId;
      void loadMessages(0);
    }
  }

  function messageKey(hit, index) {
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

  function firstLine(content, maxLength = 140) {
    const first = String(content || "").split(/\r?\n/)[0];
    return shortText(first, maxLength);
  }

  function toggleMessage(key) {
    expandedMessage = expandedMessage === key ? "" : key;
  }

  async function copyValue(value, message) {
    try {
      await copyText(value);
      onNotify?.(message || text.copied, "success");
    } catch {
      onNotify?.(text.copyFailed, "error");
    }
  }
</script>

<div class="alarms-view">
  <div class="alarms-toolbar">
    <div class="subtabs" role="tablist" aria-label={text.alarmsHeadline}>
      <button
        type="button"
        role="tab"
        aria-selected={subtab === "rules"}
        class="subtab"
        class:active={subtab === "rules"}
        onclick={() => switchSubtab("rules")}
      >
        <Icon name="bell" size={14} />
        {text.alarmsRulesTab}
      </button>
      <button
        type="button"
        role="tab"
        aria-selected={subtab === "messages"}
        class="subtab"
        class:active={subtab === "messages"}
        onclick={() => switchSubtab("messages")}
      >
        <Icon name="list" size={14} />
        {text.alarmsMessagesTab}
      </button>
    </div>

    {#if subtab === "rules"}
      <div class="toolbar-right">
        <span class="muted count-text">{text.alarmsCount.replace("{count}", String(rules.length))}</span>
        <button type="button" class="btn" onclick={() => void loadRules()} disabled={rulesLoading || !connectionId}>
          {#if rulesLoading}
            <span class="spinner"></span>
          {:else}
            <Icon name="refresh" size={14} />
          {/if}
          {text.refresh}
        </button>
      </div>
    {:else}
      <div class="messages-controls">
        <TimeRange {text} bind:preset={timePreset} bind:fromLocal={customFrom} bind:toLocal={customTo} />
        <button type="button" class="btn btn-primary" disabled={messagesLoading || !connectionId} onclick={() => void loadMessages(0)}>
          {#if messagesLoading}
            <span class="spinner"></span>
          {:else}
            <Icon name="search" size={14} />
          {/if}
          {messagesLoading ? text.searching : text.search}
        </button>
      </div>
    {/if}
  </div>

  {#if subtab === "rules"}
    {#if rulesError}
      <div class="banner banner-error view-banner" role="alert">
        <Icon name="alert" size={14} />
        <span class="banner-text">{rulesError}</span>
        <button type="button" class="btn btn-sm" onclick={() => void loadRules()}>{text.retry}</button>
      </div>
    {/if}
    {#if readOnly}
      <div class="banner banner-notice view-banner">
        <Icon name="info" size={14} />
        {text.readOnlyHint}
      </div>
    {/if}

    <div class="rules-body">
      {#if rulesLoading && rules.length === 0}
        <div class="empty-state">
          <span class="spinner"></span>
          <p>{text.loading}</p>
        </div>
      {:else if rulesRedisMissing}
        <div class="empty-state">
          <Icon name="info" size={22} />
          <strong>{text.alarmsRedisMissing}</strong>
        </div>
      {:else if rules.length === 0}
        <div class="empty-state">
          <Icon name="bell" size={22} />
          <strong>{text.alarmsEmpty}</strong>
        </div>
      {:else}
        <table class="rules-table">
          <thead>
            <tr>
              <th>{text.alarmId}</th>
              <th>{text.alarmApp}</th>
              <th>{text.alarmEnv}</th>
              <th>{text.alarmClass}</th>
              <th class="num">{text.alarmErrorCount}</th>
              <th class="num">{text.alarmTime}</th>
              <th>{text.alarmStatus}</th>
              <th>{text.alarmHook}</th>
              <th class="actions-col"></th>
            </tr>
          </thead>
          <tbody>
            {#each rules as rule (String(rule?.id ?? ""))}
              {@const id = String(rule?.id ?? "")}
              {@const enabled = ruleEnabled(rule)}
              <tr class="rule-row" class:expanded={expandedRule === id} onclick={() => toggleRule(rule)}>
                <td class="mono id-cell">{id || "—"}</td>
                <td>{rule?.appName || "—"}</td>
                <td>{rule?.env || "—"}</td>
                <td class="mono ellipsis" title={String(rule?.className ?? "")}>{rule?.className || "—"}</td>
                <td class="num">{rule?.errorCount ?? "—"}</td>
                <td class="num">{rule?.time ?? "—"}</td>
                <td>
                  <span class="badge" class:status-on={enabled} class:status-off={!enabled}>
                    {enabled ? text.alarmEnabled : text.alarmDisabled}
                  </span>
                </td>
                <td>{hookLabel(rule, text)}</td>
                <td class="actions-cell">
                  <button
                    type="button"
                    class="btn btn-sm"
                    disabled={readOnly || !!busyRule}
                    title={enabled ? text.alarmDisable : text.alarmEnable}
                    onclick={(event) => { event.stopPropagation(); void toggleRuleStatus(rule); }}
                  >
                    {#if busyRule === id}
                      <span class="spinner"></span>
                    {:else}
                      <Icon name={enabled ? "close" : "check"} size={12} />
                    {/if}
                    {enabled ? text.alarmDisable : text.alarmEnable}
                  </button>
                  <button
                    type="button"
                    class="btn btn-sm btn-outline-danger"
                    disabled={readOnly || !!busyRule}
                    title={text.alarmDelete}
                    onclick={(event) => { event.stopPropagation(); void deleteRule(rule); }}
                  >
                    <Icon name="trash" size={12} />
                    {text.delete}
                  </button>
                </td>
              </tr>
              {#if expandedRule === id}
                <tr class="expand-row">
                  <td colspan="9">
                    <div class="rule-detail">
                      <div class="rule-detail-head">
                        <span class="field-label">{text.alarmRuleDetail}</span>
                        <button type="button" class="btn btn-sm btn-ghost" onclick={() => void copyValue(JSON.stringify(rule, null, 2), text.copied)}>
                          <Icon name="copy" size={12} />
                          {text.copy}
                        </button>
                      </div>
                      <dl class="dl-grid rule-grid">
                        <dt>{text.alarmApp}</dt><dd>{rule?.appName || "—"}</dd>
                        <dt>{text.alarmEnv}</dt><dd>{rule?.env || "—"}</dd>
                        <dt>appCategory</dt><dd>{rule?.appCategory || "—"}</dd>
                        <dt>{text.alarmClass}</dt><dd class="mono wrap">{rule?.className || "—"}</dd>
                        <dt>{text.alarmReceiver}</dt><dd>{rule?.receiver || "—"}</dd>
                        <dt>{text.alarmWebhook}</dt>
                        <dd class="mono wrap">
                          {rule?.webhookUrl || "—"}
                          {#if rule?.webhookUrl}
                            <button type="button" class="btn btn-sm btn-ghost inline-copy" onclick={() => void copyValue(String(rule.webhookUrl), text.copied)}>
                              <Icon name="copy" size={12} />
                            </button>
                          {/if}
                        </dd>
                        <dt>{text.alarmErrorCount}</dt><dd>{rule?.errorCount ?? "—"}</dd>
                        <dt>{text.alarmTime}</dt><dd>{rule?.time ?? "—"}</dd>
                        <dt>{text.alarmStatus}</dt><dd>{enabled ? text.alarmEnabled : text.alarmDisabled}</dd>
                        <dt>{text.alarmHook}</dt><dd>{hookLabel(rule, text)}</dd>
                      </dl>
                      <details class="raw-details">
                        <summary>{text.rawJson}</summary>
                        <pre class="code-block rule-raw">{JSON.stringify(rule, null, 2)}</pre>
                      </details>
                    </div>
                  </td>
                </tr>
              {/if}
            {/each}
          </tbody>
        </table>
      {/if}
    </div>
  {:else}
    {#if messagesError}
      <div class="banner banner-error view-banner" role="alert">
        <Icon name="alert" size={14} />
        <span class="banner-text">{messagesError}</span>
        <button type="button" class="btn btn-sm" onclick={() => void loadMessages(messagesOffset)}>{text.retry}</button>
      </div>
    {/if}
    <div class="messages-meta">
      <span class="muted">{text.alarmMessagesHint}</span>
      <div class="meta-right">
        {#if messages}
          <span class="muted">{text.totalHits.replace("{total}", formatCount(messages.total))} · {text.tookMs.replace("{ms}", messages.tookMs ?? 0)}</span>
        {/if}
        <button type="button" class="btn btn-sm" disabled={!messageHasPrev || messagesLoading} onclick={() => void loadMessages(Math.max(0, messagesFrom - pageSize))}>
          <Icon name="chevron-left" size={13} />
          {text.pagePrev}
        </button>
        <button type="button" class="btn btn-sm" disabled={!messageHasNext || messagesLoading} onclick={() => void loadMessages(messagesFrom + pageSize)}>
          {text.pageNext}
          <Icon name="chevron-right" size={13} />
        </button>
      </div>
    </div>
    <div class="messages-body">
      {#if messagesLoading && !messages}
        <div class="empty-state">
          <span class="spinner"></span>
          <p>{text.searching}</p>
        </div>
      {:else if messages && messageHits.length === 0}
        <div class="empty-state">
          <Icon name="bell" size={22} />
          <strong>{text.alarmMessagesEmpty}</strong>
          <p>{text.alarmMessagesHint}</p>
        </div>
      {:else if messages && messageHits.length > 0}
        <div class="message-list">
          {#each messageHits as hit, index (messageKey(hit, index))}
            {@const key = messageKey(hit, index)}
            {@const source = hit.source || {}}
            <article class="message-card">
              <button type="button" class="message-head" aria-expanded={expandedMessage === key} onclick={() => toggleMessage(key)}>
                <span class="mono time">{formatTimestamp(source.dtTime)}</span>
                {#if source.appName}
                  <span class="badge">{source.appName}</span>
                {/if}
                {#if source.logLevel}
                  <span class="badge level-{levelKey(source.logLevel)}">{source.logLevel}</span>
                {/if}
                <span class="message-preview">{firstLine(hitContent(hit)) || "—"}</span>
                <Icon name={expandedMessage === key ? "chevron-up" : "chevron-down"} size={14} />
              </button>
              {#if expandedMessage === key}
                <div class="message-body">
                  <div class="message-body-head">
                    <span class="field-label">{text.alarmMessagesDetail}</span>
                    <button type="button" class="btn btn-sm btn-ghost" onclick={() => void copyValue(hitContent(hit), text.copied)}>
                      <Icon name="copy" size={12} />
                      {text.copyContent}
                    </button>
                  </div>
                  <pre class="code-block message-content">{prettyContent(hitContent(hit))}</pre>
                  {#if extraFields(source).length > 0}
                    <dl class="dl-grid message-extra">
                      {#each extraFields(source) as [fieldKey, value]}
                        <dt class="mono">{fieldKey}</dt>
                        <dd class="mono wrap">{formatValue(value) || "—"}</dd>
                      {/each}
                    </dl>
                  {/if}
                  <details class="raw-details">
                    <summary>{text.rawJson}</summary>
                    <pre class="code-block message-raw">{JSON.stringify(source, null, 2)}</pre>
                  </details>
                </div>
              {/if}
            </article>
          {/each}
        </div>
      {:else}
        <div class="empty-state">
          <Icon name="bell" size={22} />
          <strong>{text.alarmsMessagesTab}</strong>
          <p>{text.alarmMessagesHint}</p>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .alarms-view {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    background: var(--pl-bg);
  }

  .alarms-toolbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
    padding: 8px 14px;
    border-bottom: 1px solid var(--pl-border);
    background: color-mix(in srgb, var(--pl-card) 82%, var(--pl-bg));
  }

  .subtabs {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    padding: 2px;
    border: 1px solid var(--pl-border);
    border-radius: 7px;
    background: color-mix(in srgb, var(--pl-muted) 55%, var(--pl-bg));
  }

  .subtab {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 26px;
    padding: 0 10px;
    border: 0;
    border-radius: 5px;
    background: transparent;
    color: var(--pl-muted-fg);
    font-size: 12px;
    font-weight: 500;
  }

  .subtab:hover {
    color: var(--pl-fg);
  }

  .subtab.active {
    background: var(--pl-card);
    color: var(--pl-fg);
    box-shadow: 0 1px 2px rgba(0, 0, 0, 0.08);
  }

  .toolbar-right {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .count-text {
    font-size: 12px;
  }

  .messages-controls {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  .view-banner {
    margin: 8px 14px 0;
    align-items: center;
  }

  .banner-text {
    flex: 1;
  }

  .rules-body {
    flex: 1;
    min-height: 0;
    overflow: auto;
  }

  .rules-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 12.5px;
  }

  .rules-table thead th {
    position: sticky;
    top: 0;
    z-index: 2;
    padding: 7px 10px;
    border-bottom: 1px solid var(--pl-border);
    background: color-mix(in srgb, var(--pl-card) 92%, var(--pl-bg));
    color: var(--pl-muted-fg);
    font-size: 11.5px;
    font-weight: 600;
    text-align: left;
    white-space: nowrap;
  }

  .rules-table td {
    padding: 6px 10px;
    border-bottom: 1px solid color-mix(in srgb, var(--pl-border) 65%, transparent);
    vertical-align: middle;
  }

  .rule-row {
    cursor: pointer;
  }

  .rule-row:hover td {
    background: color-mix(in srgb, var(--pl-primary) 5%, transparent);
  }

  .rule-row.expanded td {
    background: color-mix(in srgb, var(--pl-primary) 7%, transparent);
  }

  .id-cell {
    white-space: nowrap;
  }

  .num {
    text-align: right;
    white-space: nowrap;
  }

  .ellipsis {
    max-width: 190px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .actions-col {
    width: 1%;
  }

  .actions-cell {
    white-space: nowrap;
    text-align: right;
  }

  .actions-cell .btn + .btn {
    margin-left: 5px;
  }

  .status-on {
    color: var(--pl-success);
    background: color-mix(in srgb, var(--pl-success) 13%, transparent);
  }

  .status-off {
    color: var(--pl-muted-fg);
    background: var(--pl-muted);
  }

  .expand-row td {
    padding: 0 10px 10px;
    background: color-mix(in srgb, var(--pl-muted) 35%, transparent);
  }

  .rule-detail {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 10px;
    border: 1px solid var(--pl-border);
    border-radius: 7px;
    background: var(--pl-card);
  }

  .rule-detail-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  .rule-detail-head .field-label {
    margin-bottom: 0;
  }

  .rule-grid {
    grid-template-columns: minmax(90px, auto) minmax(0, 1fr);
    font-size: 12px;
  }

  .wrap {
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }

  .inline-copy {
    height: 22px;
    padding: 0 5px;
    margin-left: 4px;
    vertical-align: middle;
  }

  .raw-details summary {
    cursor: pointer;
    font-size: 12px;
    color: var(--pl-muted-fg);
    user-select: none;
  }

  .rule-raw {
    margin-top: 6px;
    max-height: 240px;
  }

  .messages-meta {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
    padding: 6px 14px;
    border-bottom: 1px solid var(--pl-border);
    font-size: 12px;
  }

  .meta-right {
    display: flex;
    align-items: center;
    gap: 7px;
    flex-wrap: wrap;
  }

  .messages-body {
    flex: 1;
    min-height: 0;
    overflow: auto;
  }

  .message-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 14px 20px;
  }

  .message-card {
    border: 1px solid var(--pl-border);
    border-radius: 7px;
    background: var(--pl-card);
    overflow: hidden;
  }

  .message-head {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 7px 10px;
    border: 0;
    background: transparent;
    color: inherit;
    text-align: left;
    font-size: 12px;
  }

  .message-head:hover {
    background: var(--pl-accent);
  }

  .time {
    white-space: nowrap;
    color: var(--pl-muted-fg);
    font-size: 11.5px;
  }

  .message-preview {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--pl-mono);
    font-size: 12px;
  }

  .message-body {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 10px;
    border-top: 1px solid var(--pl-border);
    background: color-mix(in srgb, var(--pl-muted) 35%, transparent);
  }

  .message-body-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  .message-body-head .field-label {
    margin-bottom: 0;
  }

  .message-content {
    max-height: 50vh;
  }

  .message-extra {
    grid-template-columns: minmax(90px, auto) minmax(0, 1fr);
    font-size: 12px;
  }

  .message-raw {
    margin-top: 6px;
    max-height: 240px;
  }

.alarms-view {
    background: transparent;
  }

  .alarms-toolbar {
    margin: 12px 14px 0;
    padding: 10px 12px;
    border: 1px solid color-mix(in srgb, var(--pl-border) 86%, var(--pl-fg) 8%);
    border-radius: var(--pl-radius-lg);
    background: linear-gradient(180deg, color-mix(in srgb, var(--pl-card) 94%, var(--pl-bg)), color-mix(in srgb, var(--pl-card) 82%, var(--pl-bg)));
    box-shadow: var(--pl-shadow-sm);
  }

  .subtabs {
    padding: 3px;
    border-radius: 9px;
    background: color-mix(in srgb, var(--pl-muted) 45%, transparent);
  }

  .subtab {
    height: 28px;
    padding: 0 12px;
    border-radius: 6px;
    font-weight: 550;
  }

  .subtab.active {
    color: var(--pl-primary);
    font-weight: 650;
    box-shadow:
      0 1px 1px rgba(9, 9, 11, 0.06),
      0 0 0 1px color-mix(in srgb, var(--pl-border) 70%, transparent);
  }

  .view-banner {
    margin: 10px 14px 0;
  }

  .rules-body {
    margin: 0 14px 14px;
    border: 1px solid color-mix(in srgb, var(--pl-border) 88%, var(--pl-fg) 6%);
    border-radius: var(--pl-radius-lg);
    background: color-mix(in srgb, var(--pl-card) 88%, var(--pl-bg));
    box-shadow: var(--pl-shadow-sm);
  }

  .rules-table thead th {
    padding: 9px 12px;
    font-size: 10.5px;
    letter-spacing: 0.05em;
    background: color-mix(in srgb, var(--pl-card) 92%, var(--pl-bg));
    backdrop-filter: blur(10px);
  }

  .rules-table td {
    padding: 8px 12px;
    border-bottom: 1px solid var(--pl-hairline);
  }

  .rules-table tbody tr:last-child td {
    border-bottom: 0;
  }

  .rule-row:hover td {
    background: color-mix(in srgb, var(--pl-primary) 4.5%, transparent);
  }

  .rule-row.expanded td {
    background: color-mix(in srgb, var(--pl-primary) 7%, transparent);
  }

  .expand-row td {
    background: color-mix(in srgb, var(--pl-muted) 22%, transparent);
  }

  .rule-detail {
    padding: 12px;
    border-radius: 10px;
    background: var(--pl-card);
    box-shadow: var(--pl-shadow-xs);
  }

  .status-on {
    background: color-mix(in srgb, var(--pl-success) 11%, var(--pl-bg));
    border-color: color-mix(in srgb, var(--pl-success) 24%, transparent);
  }

  .status-off {
    background: color-mix(in srgb, var(--pl-muted) 75%, var(--pl-bg));
    border-color: color-mix(in srgb, var(--pl-fg) 8%, transparent);
  }

  .messages-meta {
    margin: 10px 14px 0;
    padding: 8px 12px;
    border: 1px solid color-mix(in srgb, var(--pl-border) 82%, transparent);
    border-radius: 10px;
    background: color-mix(in srgb, var(--pl-card) 66%, transparent);
    box-shadow: var(--pl-shadow-xs);
  }

  .messages-body {
    margin: 10px 14px 14px;
    overflow: auto;
    border: 1px solid color-mix(in srgb, var(--pl-border) 88%, var(--pl-fg) 6%);
    border-radius: var(--pl-radius-lg);
    background: color-mix(in srgb, var(--pl-card) 88%, var(--pl-bg));
    box-shadow: var(--pl-shadow-sm);
  }

  .message-list {
    padding: 10px 12px 18px;
    gap: 8px;
  }

  .message-card {
    border-color: color-mix(in srgb, var(--pl-border) 86%, var(--pl-fg) 6%);
    border-radius: 10px;
    background: linear-gradient(180deg, var(--pl-card), color-mix(in srgb, var(--pl-card) 90%, var(--pl-muted) 10%));
    box-shadow: var(--pl-shadow-xs);
  }

  .message-head {
    padding: 8px 11px;
  }

  .message-head:hover {
    background: color-mix(in srgb, var(--pl-primary) 5%, transparent);
  }

  .message-body {
    padding: 11px;
    background: color-mix(in srgb, var(--pl-muted) 28%, transparent);
  }
</style>
