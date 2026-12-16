<script>
  import { onDestroy } from "svelte";
  import Icon from "./Icon.svelte";

  let {
    value = $bindable(""),
    options = [],
    placeholder = "",
    ariaLabel = "",
    title = "",
    emptyLabel = "—",
    width = "190px",
  } = $props();

  let open = $state(false);
  let activeIndex = $state(-1);
  let query = $state("");
  let rootEl = $state(null);
  let closeTimer;
  const menuId = `pl-suggest-${Math.random().toString(36).slice(2, 9)}`;

  const uniqueOptions = $derived.by(() => {
    const seen = new Set();
    const result = [];
    for (const item of options || []) {
      const text = String(item ?? "").trim();
      if (!text || seen.has(text)) continue;
      seen.add(text);
      result.push(text);
    }
    return result;
  });

  const filtered = $derived.by(() => {
    const needle = query.trim().toLowerCase();
    if (!needle) return uniqueOptions.slice(0, 80);
    return uniqueOptions.filter((option) => option.toLowerCase().includes(needle)).slice(0, 80);
  });

  function openMenu(showAll = false) {
    clearTimeout(closeTimer);
    if (showAll) query = "";
    open = true;
    const currentIndex = filtered.indexOf(String(value ?? ""));
    activeIndex = currentIndex >= 0 ? currentIndex : -1;
  }

  function closeMenu() {
    open = false;
    activeIndex = -1;
  }

  function choose(option) {
    value = option;
    query = option;
    closeMenu();
  }

  function handleFocus() {
    openMenu(true);
  }

  function handleInput(event) {
    value = event.currentTarget.value;
    query = event.currentTarget.value;
    open = true;
    activeIndex = -1;
  }

  function handleBlur() {
    closeTimer = setTimeout(() => {
      open = false;
      activeIndex = -1;
    }, 120);
  }

  function handleKeydown(event) {
    if (event.key === "ArrowDown") {
      event.preventDefault();
      if (!open) openMenu(true);
      if (filtered.length) activeIndex = (activeIndex + 1) % filtered.length;
      return;
    }
    if (event.key === "ArrowUp") {
      event.preventDefault();
      if (!open) openMenu(true);
      if (filtered.length) activeIndex = (activeIndex - 1 + filtered.length) % filtered.length;
      return;
    }
    if (event.key === "Enter") {
      if (open && activeIndex >= 0 && filtered[activeIndex]) {
        event.preventDefault();
        choose(filtered[activeIndex]);
      } else if (open) {
        closeMenu();
      }
      return;
    }
    if (event.key === "Escape") {
      if (open) {
        event.preventDefault();
        event.stopPropagation();
        closeMenu();
      }
      return;
    }
    if (event.key === "Tab") closeMenu();
  }

  function handleWindowPointerDown(event) {
    if (!open) return;
    if (rootEl && !rootEl.contains(event.target)) closeMenu();
  }

  function toggleMenu() {
    if (open) {
      closeMenu();
      return;
    }
    openMenu(true);
  }

  onDestroy(() => clearTimeout(closeTimer));
</script>

<svelte:window onpointerdown={handleWindowPointerDown} />

<div class="suggest {open ? 'is-open' : ''}" bind:this={rootEl} style:width={width}>
  <input
    class="input suggest-input"
    value={value}
    {placeholder}
    aria-label={ariaLabel || placeholder}
    {title}
    autocomplete="off"
    spellcheck="false"
    role="combobox"
    aria-controls={menuId}
    aria-expanded={open}
    aria-autocomplete="list"
    onfocus={handleFocus}
    oninput={handleInput}
    onblur={handleBlur}
    onkeydown={handleKeydown}
  />
  <button type="button" class="suggest-toggle" tabindex="-1" aria-label={ariaLabel || placeholder} onclick={toggleMenu}>
    <Icon name="chevron-down" size={13} />
  </button>
  {#if open}
    <div id={menuId} class="suggest-menu" role="listbox">
      {#if filtered.length === 0}
        <div class="suggest-empty">{emptyLabel}</div>
      {:else}
        {#each filtered as option, index (option)}
          <button
            type="button"
            role="option"
            aria-selected={index === activeIndex}
            class="suggest-option"
            class:active={index === activeIndex}
            class:selected={option === String(value ?? "")}
            onpointerdown={(event) => event.preventDefault()}
            onmouseenter={() => { activeIndex = index; }}
            onclick={() => choose(option)}
          >
            <span class="suggest-option-dot" aria-hidden="true"></span>
            <span class="suggest-option-text">{option}</span>
          </button>
        {/each}
      {/if}
    </div>
  {/if}
</div>

<style>
  .suggest {
    position: relative;
    flex: none;
    min-width: 0;
  }

  .suggest-input {
    width: 100%;
    padding-right: 28px;
  }

  .suggest-toggle {
    position: absolute;
    top: 50%;
    right: 3px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 25px;
    height: 25px;
    padding: 0;
    border: 0;
    border-radius: 5px;
    background: transparent;
    color: var(--pl-muted-fg);
    transform: translateY(-50%);
    transition: color 0.14s ease, background 0.14s ease, transform 0.16s ease;
  }

  .suggest-toggle:hover {
    background: color-mix(in srgb, var(--pl-fg) 7%, transparent);
    color: var(--pl-fg);
  }

  .is-open .suggest-toggle {
    color: var(--pl-primary);
  }

  .is-open .suggest-toggle :global(svg) {
    transform: rotate(180deg);
  }

  .suggest-menu {
    position: absolute;
    top: calc(100% + 6px);
    left: 0;
    z-index: 45;
    display: flex;
    flex-direction: column;
    gap: 1px;
    width: max-content;
    min-width: 100%;
    max-width: 340px;
    max-height: 282px;
    padding: 5px;
    overflow: auto;
    border: 1px solid color-mix(in srgb, var(--pl-border) 82%, var(--pl-fg) 12%);
    border-radius: var(--pl-radius);
    background: color-mix(in srgb, var(--pl-card) 94%, var(--pl-bg));
    box-shadow: var(--pl-shadow-md);
    backdrop-filter: blur(14px);
    animation: pl-pop 0.14s ease-out both;
  }

  .suggest-option {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    min-height: 30px;
    padding: 5px 9px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--pl-fg);
    font-size: 12.5px;
    text-align: left;
    white-space: nowrap;
    transition: background 0.12s ease, color 0.12s ease;
  }

  .suggest-option-dot {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: color-mix(in srgb, var(--pl-muted-fg) 45%, transparent);
    flex: none;
    transition: background 0.12s ease, transform 0.12s ease;
  }

  .suggest-option.selected .suggest-option-dot {
    background: var(--pl-primary);
  }

  .suggest-option.active,
  .suggest-option:not(.selected):hover {
    background: color-mix(in srgb, var(--pl-primary) 9%, transparent);
  }

  .suggest-option.active .suggest-option-dot {
    background: var(--pl-primary);
    transform: scale(1.25);
  }

  .suggest-option.selected {
    color: var(--pl-primary);
    font-weight: 600;
  }

  .suggest-option-text {
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .suggest-empty {
    padding: 8px 10px;
    color: var(--pl-muted-fg);
    font-size: 12px;
    white-space: nowrap;
  }
</style>
