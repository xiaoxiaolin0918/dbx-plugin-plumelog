import assert from "node:assert/strict";
import test from "node:test";

import { buildSearchPayload, extractSearchTerms, hasIncompleteExtend, highlightParts, timeRangeToWindow, toLocalInput } from "./search.js";
import { extraFields, formatDuration, formatTimestamp, levelKey, prettyContent, ruleEnabled, summarizeTrace } from "./format.js";

test("timeRangeToWindow resolves presets and custom ranges", () => {
  const now = new Date("2026-12-16T10:00:00Z").getTime();
  const window = timeRangeToWindow("1h", "", "", now);
  assert.equal(window.toMs, now);
  assert.equal(window.fromMs, now - 60 * 60 * 1000);

  const custom = timeRangeToWindow("custom", "2026-12-16T09:00", "2026-12-16T10:00", now);
  assert.ok(custom.fromMs < custom.toMs);
  assert.equal(timeRangeToWindow("custom", "2026-12-16T10:00", "2026-12-16T09:00", now).error, "order");
  assert.equal(timeRangeToWindow("custom", "", "", now).error, "invalid");
});

test("toLocalInput produces datetime-local values", () => {
  assert.match(toLocalInput(Date.now()), /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/);
});

test("buildSearchPayload trims fields and keeps complete extend rows", () => {
  const payload = buildSearchPayload(
    {
      app: " demo ",
      env: "",
      level: "ERROR",
      content: " timeout ",
      excludeApp: true,
      contentWildcard: true,
      order: "asc",
      extend: [
        { field: "userId", value: "42" },
        { field: "empty", value: "" },
        { field: "", value: "" },
      ],
    },
    { fromMs: 1, toMs: 2 },
    { size: 50, offset: 100 },
  );
  assert.deepEqual(payload, {
    fromMs: 1,
    toMs: 2,
    size: 50,
    offset: 100,
    highlight: true,
    order: "asc",
    app: "demo",
    level: "ERROR",
    content: "timeout",
    excludeApp: true,
    contentWildcard: true,
    extend: [{ field: "userId", value: "42" }],
  });
  assert.equal(hasIncompleteExtend([{ field: "x", value: "" }]), true);
  assert.equal(hasIncompleteExtend([{ field: "x", value: "y" }, { field: "", value: "" }]), false);
});

test("extractSearchTerms handles quotes, field queries and operators", () => {
  assert.deepEqual(extractSearchTerms('timeout AND "connection reset" field:value'), ["connection reset", "timeout", "value"]);
  assert.deepEqual(extractSearchTerms("java.lang.NullPointerException"), ["java.lang.NullPointerException"]);
  assert.deepEqual(extractSearchTerms(""), []);
});

test("highlightParts marks case-insensitive matches", () => {
  const parts = highlightParts("Timeout: connection reset by peer", "timeout AND reset");
  assert.deepEqual(parts, [
    { text: "Timeout", match: true },
    { text: ": connection ", match: false },
    { text: "reset", match: true },
    { text: " by peer", match: false },
  ]);
  assert.deepEqual(highlightParts("abc", "xyz"), [{ text: "abc", match: false }]);
});

test("format helpers", () => {
  assert.equal(levelKey("error"), "error");
  assert.equal(levelKey("WARNING"), "warn");
  assert.equal(levelKey("debug"), "muted");
  assert.equal(levelKey("custom"), "other");
  assert.equal(formatDuration(150), "150 ms");
  assert.equal(formatDuration(1500), "1.50 s");
  assert.equal(formatDuration(65_000), "1m 5s");
  assert.equal(prettyContent('{"a":1}'), '{\n  "a": 1\n}');
  assert.equal(prettyContent("plain"), "plain");
  assert.equal(formatTimestamp(1700000000000).startsWith("2023-11-1"), true);
  assert.deepEqual(extraFields({ appName: "a", content: "c", userId: "1" }), [["userId", "1"]]);
  assert.equal(ruleEnabled({ status: 1 }), true);
  assert.equal(ruleEnabled({ status: "0" }), false);
});

test("summarizeTrace computes unique metadata and duration", () => {
  const summary = summarizeTrace([
    { source: { appName: "a", serverName: "s1", logLevel: "INFO", dtTime: 1700000000000 } },
    { source: { appName: "b", serverName: "s2", logLevel: "ERROR", dtTime: 1700000004000 } },
    { source: { appName: "a", serverName: "s1", logLevel: "INFO", dtTime: 1700000002500 } },
  ]);
  assert.equal(summary.count, 3);
  assert.equal(summary.apps, "a, b");
  assert.equal(summary.servers, "s1, s2");
  assert.equal(summary.levels, "INFO, ERROR");
  assert.equal(summary.duration, "4.00 s");
});
