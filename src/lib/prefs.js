const PREFIX = "plumelog.";

function hasStorage() {
  return (
    typeof window !== "undefined" &&
    !!window.dbxPlugin?.capabilities?.storage &&
    typeof window.dbxPlugin?.storage?.get === "function" &&
    typeof window.dbxPlugin?.storage?.set === "function"
  );
}

export async function loadPrefs(key) {
  if (!hasStorage()) return {};
  try {
    const raw = await window.dbxPlugin.storage.get(PREFIX + key);
    const value = typeof raw === "string" ? JSON.parse(raw) : raw;
    return value && typeof value === "object" && !Array.isArray(value) ? value : {};
  } catch {
    return {};
  }
}

export function savePrefs(key, value) {
  if (!hasStorage()) return;
  try {
    const result = window.dbxPlugin.storage.set(PREFIX + key, JSON.stringify(value));
    if (result?.catch) result.catch(() => undefined);
  } catch {
    // Persisted preferences are best-effort only.
  }
}

export function copyText(text) {
  const value = String(text ?? "");
  if (navigator.clipboard?.writeText) {
    return navigator.clipboard.writeText(value).catch(() => fallbackCopy(value));
  }
  return Promise.resolve(fallbackCopy(value));
}

function fallbackCopy(value) {
  const textarea = document.createElement("textarea");
  textarea.value = value;
  textarea.setAttribute("readonly", "");
  textarea.style.position = "fixed";
  textarea.style.opacity = "0";
  document.body.appendChild(textarea);
  textarea.select();
  let ok = false;
  try {
    ok = document.execCommand("copy");
  } catch {
    ok = false;
  }
  document.body.removeChild(textarea);
  return ok ? undefined : Promise.reject(new Error("copy failed"));
}
