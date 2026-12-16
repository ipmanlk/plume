/**
 * Tests for ui/src/features/chat/utils.ts
 */
import { strictEqual as assertEquals } from "node:assert/strict";
import { it } from "vitest";
import {
  formatRelativeTime,
  sameDay,
  stripHtml,
} from "@/features/chat/utils.ts";

// ── stripHtml ──────────────────────────────────────────────────────

it("stripHtml / empty string returns empty", () => {
  assertEquals(stripHtml(""), "");
});

it("stripHtml / removes simple tags", () => {
  assertEquals(stripHtml("<b>bold</b>"), "bold");
});

it("stripHtml / removes tags with attributes", () => {
  assertEquals(stripHtml('<img src="x" onerror="alert(1)">'), "");
});

it("stripHtml / nested tags", () => {
  assertEquals(stripHtml("<div><strong>nested</strong></div>"), "nested");
});

it("stripHtml / multiple tags", () => {
  assertEquals(stripHtml("before <b>mid</b> after"), "before mid after");
});

it("stripHtml / no HTML returns same string", () => {
  assertEquals(stripHtml("plain text"), "plain text");
});

it("stripHtml / self-closing tag", () => {
  assertEquals(stripHtml("hello<br>world"), "helloworld");
});

// ── formatRelativeTime ──────────────────────────────────────────────

it("formatRelativeTime / 'now' for very recent", () => {
  const result = formatRelativeTime(new Date().toISOString());
  assertEquals(result, "now");
});

// ── sameDay ─────────────────────────────────────────────────────────

it("sameDay / same timestamp returns true", () => {
  const ts = new Date().toISOString();
  assertEquals(sameDay(ts, ts), true);
});

it("sameDay / different days returns false", () => {
  const a = "2024-01-01T00:00:00Z";
  const b = "2024-01-02T00:00:00Z";
  assertEquals(sameDay(a, b), false);
});
