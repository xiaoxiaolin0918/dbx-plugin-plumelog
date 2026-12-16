export const STANDARD_FIELDS = new Set([
  "dtTime",
  "appName",
  "env",
  "logLevel",
  "traceId",
  "className",
  "serverName",
  "content",
  "seq",
]);

export function toMillis(value) {
  if (value === null || value === undefined || value === "") return NaN;
  if (typeof value === "number") {
    if (!Number.isFinite(value)) return NaN;
    return value < 100_000_000_000 ? value * 1000 : value;
  }
  const text = String(value).trim();
  if (/^\d+$/.test(text)) {
    const number = Number(text);
    return number < 100_000_000_000 ? number * 1000 : number;
  }
  return Date.parse(text);
}

export function formatTimestamp(value) {
  const ms = toMillis(value);
  if (!Number.isFinite(ms)) return value === null || value === undefined || value === "" ? "—" : String(value);
  const date = new Date(ms);
  if (Number.isNaN(date.getTime())) return String(value);
  const pad = (number, length = 2) => String(number).padStart(length, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}.${pad(date.getMilliseconds(), 3)}`;
}

export function levelKey(value) {
  const level = String(value ?? "").toUpperCase();
  if (level === "ERROR" || level === "FATAL" || level === "SEVERE") return "error";
  if (level === "WARN" || level === "WARNING") return "warn";
  if (level === "INFO") return "info";
  if (level === "DEBUG" || level === "TRACE") return "muted";
  return "other";
}

export function sourceString(source, key) {
  const value = source?.[key];
  if (value === null || value === undefined) return "";
  return typeof value === "string" ? value : formatValue(value);
}

export function formatValue(value) {
  if (value === null || value === undefined) return "";
  if (typeof value === "object") {
    try {
      return JSON.stringify(value, null, 2);
    } catch {
      return String(value);
    }
  }
  return String(value);
}

export function prettyContent(content) {
  const text = String(content ?? "");
  const trimmed = text.trim();
  if (trimmed.length > 1 && (trimmed.startsWith("{") || trimmed.startsWith("["))) {
    try {
      return JSON.stringify(JSON.parse(trimmed), null, 2);
    } catch {
      return text;
    }
  }
  return text;
}

export function extraFields(source) {
  if (!source || typeof source !== "object") return [];
  return Object.entries(source).filter(([key]) => !STANDARD_FIELDS.has(key));
}

export function formatCount(value) {
  const number = Number(value);
  if (!Number.isFinite(number)) return String(value ?? 0);
  return number.toLocaleString();
}

export function formatDuration(ms) {
  const value = Number(ms);
  if (!Number.isFinite(value) || value < 0) return "—";
  if (value < 1000) return `${Math.round(value)} ms`;
  if (value < 60_000) return `${(value / 1000).toFixed(2)} s`;
  const minutes = Math.floor(value / 60_000);
  const seconds = Math.round((value % 60_000) / 1000);
  if (minutes < 60) return `${minutes}m ${seconds}s`;
  const hours = Math.floor(minutes / 60);
  return `${hours}h ${minutes % 60}m`;
}

export function summarizeTrace(hits, text) {
  const sources = hits.map((hit) => hit.source || {});
  const apps = new Set();
  const servers = new Set();
  const levels = new Set();
  let first = Infinity;
  let last = -Infinity;
  for (const source of sources) {
    if (source.appName) apps.add(String(source.appName));
    if (source.serverName) servers.add(String(source.serverName));
    if (source.logLevel) levels.add(String(source.logLevel).toUpperCase());
    const ms = toMillis(source.dtTime);
    if (Number.isFinite(ms)) {
      if (ms < first) first = ms;
      if (ms > last) last = ms;
    }
  }
  return {
    count: hits.length,
    apps: [...apps].join(", ") || "—",
    servers: [...servers].join(", ") || "—",
    levels: [...levels].join(", ") || "—",
    duration: Number.isFinite(first) && Number.isFinite(last) ? formatDuration(last - first) : "—",
  };
}

export function hookLabel(rule, text) {
  const value = Number(rule?.hookServe);
  if (value === 1) return text.alarmHookDingTalk;
  if (value === 2) return text.alarmHookWeCom;
  if (value === 3) return text.alarmHookFeishu;
  return text.alarmHookUnknown.replace("{value}", rule?.hookServe ?? "—");
}

export function ruleEnabled(rule) {
  const value = rule?.status;
  return value === true || value === 1 || value === "1" || String(value).toLowerCase() === "true";
}

export function shortText(value, maxLength = 180) {
  const text = String(value ?? "");
  if (text.length <= maxLength) return text;
  return `${text.slice(0, maxLength)}…`;
}
