export const TIME_PRESETS = [
  { value: "15m", ms: 15 * 60 * 1000 },
  { value: "1h", ms: 60 * 60 * 1000 },
  { value: "3h", ms: 3 * 60 * 60 * 1000 },
  { value: "6h", ms: 6 * 60 * 60 * 1000 },
  { value: "24h", ms: 24 * 60 * 60 * 1000 },
  { value: "7d", ms: 7 * 24 * 60 * 60 * 1000 },
  { value: "30d", ms: 30 * 24 * 60 * 60 * 1000 },
];

export function timeRangeToWindow(preset, fromLocal, toLocal, now = Date.now()) {
  if (preset === "custom") {
    const from = fromLocal ? new Date(fromLocal).getTime() : NaN;
    const to = toLocal ? new Date(toLocal).getTime() : NaN;
    if (!Number.isFinite(from) || !Number.isFinite(to)) return { error: "invalid" };
    const clampedTo = Math.min(to, now);
    if (from >= clampedTo) return { error: "order" };
    return { fromMs: from, toMs: clampedTo };
  }
  const item = TIME_PRESETS.find((entry) => entry.value === preset) || TIME_PRESETS[1];
  return { fromMs: now - item.ms, toMs: now };
}

export function toLocalInput(ms) {
  const date = new Date(ms);
  if (Number.isNaN(date.getTime())) return "";
  const pad = (number) => String(number).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function defaultCustomRange(now = Date.now()) {
  return { fromLocal: toLocalInput(now - 60 * 60 * 1000), toLocal: toLocalInput(now) };
}

export function hasIncompleteExtend(rows) {
  return (rows || []).some((row) => {
    const field = String(row?.field ?? "").trim();
    const value = String(row?.value ?? "").trim();
    return (field && !value) || (!field && value);
  });
}

export function buildSearchPayload(form, timeWindow, page = {}) {
  const payload = {
    fromMs: timeWindow.fromMs,
    toMs: timeWindow.toMs,
    size: Number(page.size) || 100,
    offset: Number(page.offset) || 0,
    highlight: true,
    order: form.order === "asc" ? "asc" : "desc",
  };
  const stringFields = ["app", "env", "level", "traceId", "className", "serverName", "content", "index"];
  for (const key of stringFields) {
    const value = String(form[key] ?? "").trim();
    if (value) payload[key] = value;
  }
  if (form.excludeApp) payload.excludeApp = true;
  if (form.contentWildcard) payload.contentWildcard = true;
  const extend = (form.extend || [])
    .map((row) => ({ field: String(row?.field ?? "").trim(), value: String(row?.value ?? "").trim() }))
    .filter((row) => row.field && row.value);
  if (extend.length) payload.extend = extend;
  return payload;
}

export function buildTracePayload(form, timeWindow, page = {}) {
  const payload = {
    traceId: String(form.traceId ?? "").trim(),
    fromMs: timeWindow.fromMs,
    toMs: timeWindow.toMs,
  };
  const app = String(form.app ?? "").trim();
  if (app) payload.app = app;
  if (page.size) payload.size = Number(page.size);
  return payload;
}

export function extractSearchTerms(query) {
  const raw = String(query ?? "").trim();
  if (!raw) return [];
  const terms = new Set();
  const regex = /"([^"]+)"|([^\s]+)/g;
  let match;
  while ((match = regex.exec(raw))) {
    let piece = match[1] || match[2] || "";
    piece = piece.replace(/^[+\-!]+/, "");
    if (piece.includes(":")) piece = piece.slice(piece.indexOf(":") + 1);
    piece = piece.replace(/[()*?~^"]/g, "").trim();
    if (!piece) continue;
    if (["and", "or", "not"].includes(piece.toLowerCase())) continue;
    terms.add(piece);
  }
  return [...terms].sort((left, right) => right.length - left.length);
}

export function highlightParts(text, query) {
  const source = String(text ?? "");
  const terms = extractSearchTerms(query);
  if (!terms.length) return [{ text: source, match: false }];
  const escaped = terms.map((term) => term.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
  const regex = new RegExp(`(${escaped.join("|")})`, "gi");
  const pieces = source.split(regex);
  const result = [];
  for (let index = 0; index < pieces.length; index += 1) {
    if (pieces[index] === "") continue;
    result.push({ text: pieces[index], match: index % 2 === 1 });
  }
  if (!result.length) return [{ text: source, match: false }];
  return result;
}
