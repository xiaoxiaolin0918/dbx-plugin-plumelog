<script>
  import Icon from "./Icon.svelte";

  let {
    open = false,
    title = "",
    message = "",
    detail = "",
    confirmText = "Confirm",
    cancelText = "Cancel",
    tone = "danger",
    onConfirm,
    onCancel,
  } = $props();

  function handleKeydown(event) {
    if (event.key === "Escape" && open) {
      event.preventDefault();
      onCancel?.();
    }
  }
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
  <div class="overlay" role="presentation" onclick={(event) => { if (event.target === event.currentTarget) onCancel?.(); }}>
    <div class="dialog" role="alertdialog" aria-modal="true" aria-labelledby="pl-confirm-title">
      <div class="dialog-head">
        <h2 id="pl-confirm-title">{title}</h2>
        <button type="button" class="icon-btn" aria-label={cancelText} onclick={() => onCancel?.()}>
          <Icon name="close" size={15} />
        </button>
      </div>
      <div class="dialog-body">
        <p>{message}</p>
        {#if detail}
          <p class="muted detail">{detail}</p>
        {/if}
      </div>
      <div class="dialog-actions">
        <button type="button" class="btn" onclick={() => onCancel?.()}>{cancelText}</button>
        <button type="button" class="btn" class:btn-danger={tone === "danger"} class:btn-primary={tone !== "danger"} onclick={() => onConfirm?.()}>
          {confirmText}
        </button>
      </div>
    </div>
  </div>
{/if}

<style>
  .overlay {
    position: fixed;
    inset: 0;
    z-index: 60;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
    background: rgba(9, 9, 11, 0.45);
    backdrop-filter: blur(2px);
  }

  .dialog {
    width: min(440px, 100%);
    border: 1px solid var(--pl-border);
    border-radius: 10px;
    background: var(--pl-card);
    box-shadow: 0 24px 70px rgba(0, 0, 0, 0.28);
    overflow: hidden;
  }

  .dialog-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 12px 14px 8px 16px;
  }

  .dialog-head h2 {
    margin: 0;
    font-size: 14px;
    font-weight: 650;
  }

  .dialog-body {
    padding: 0 16px 14px;
    font-size: 13px;
    line-height: 1.55;
  }

  .dialog-body p {
    margin: 0;
    overflow-wrap: anywhere;
  }

  .dialog-body .detail {
    margin-top: 6px;
    font-size: 12px;
  }

  .dialog-actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    padding: 10px 16px 14px;
    border-top: 1px solid var(--pl-border);
    background: color-mix(in srgb, var(--pl-muted) 45%, transparent);
  }

.overlay {
    background: color-mix(in srgb, var(--pl-fg) 38%, transparent);
    backdrop-filter: blur(6px);
    animation: pl-fade-up 0.16s ease-out both;
  }

  .dialog {
    border-color: color-mix(in srgb, var(--pl-border) 82%, var(--pl-fg) 10%);
    border-radius: 14px;
    box-shadow:
      0 28px 84px rgba(0, 0, 0, 0.32),
      inset 0 1px 0 color-mix(in srgb, var(--pl-bg) 30%, transparent);
    animation: pl-pop 0.18s ease-out both;
  }

  .dialog-head h2 {
    font-size: 14.5px;
    font-weight: 700;
    letter-spacing: -0.01em;
  }

  .dialog-body p {
    line-height: 1.6;
  }

  .dialog-actions {
    padding: 12px 16px 14px;
    background: color-mix(in srgb, var(--pl-muted) 38%, transparent);
  }
</style>
