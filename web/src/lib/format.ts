import { format, isThisYear, isToday, isYesterday } from "date-fns"

export interface Address {
  name: string
  email: string
}

/** Parses `"Name" <a@b.c>` or `a@b.c`. */
export function parseAddress(raw = ""): Address {
  const m = raw.match(/^\s*"?([^"<]*?)"?\s*<([^>]+)>\s*$/)
  if (m) return { name: m[1].trim() || m[2], email: m[2].trim() }
  const email = raw.trim()
  return { name: email, email }
}

/** Splits a header list on commas that are outside quotes/angle brackets. */
export function parseAddressList(raw = ""): Address[] {
  const out: string[] = []
  let cur = ""
  let quoted = false
  let angle = false
  for (const ch of raw) {
    if (ch === '"') quoted = !quoted
    else if (ch === "<" && !quoted) angle = true
    else if (ch === ">" && !quoted) angle = false
    if (ch === "," && !quoted && !angle) {
      out.push(cur)
      cur = ""
    } else cur += ch
  }
  if (cur.trim()) out.push(cur)
  return out.map(parseAddress).filter((a) => a.email)
}

export function initials(name: string): string {
  const parts = name.replace(/[^\p{L}\p{N}\s]/gu, "").trim().split(/\s+/)
  return ((parts[0]?.[0] ?? "?") + (parts.length > 1 ? parts[parts.length - 1][0] : "")).toUpperCase()
}

/** Stable hue from a string, for avatar colours. */
export function hue(s: string): number {
  let h = 0
  for (const c of s) h = (h * 31 + c.charCodeAt(0)) % 360
  return h
}

export function listDate(ms?: number): string {
  if (!ms) return ""
  const d = new Date(ms)
  if (isToday(d)) return format(d, "h:mm a")
  if (isYesterday(d)) return "Yesterday"
  if (isThisYear(d)) return format(d, "MMM d")
  return format(d, "MMM d, yyyy")
}

export function fullDate(ms?: number): string {
  return ms ? format(new Date(ms), "EEE, MMM d, yyyy 'at' h:mm a") : ""
}

export function bytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}

export function escapeHtml(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]!)
}

const URL_RE = /https?:\/\/[^\s<>"']+/g

function linkifyEscapedLine(line: string): string {
  const escaped = escapeHtml(line).replace(/ {2,}/g, (m) => "&nbsp;".repeat(m.length - 1) + " ")
  // Match URLs on raw text? Better to walk raw line so trailing punctuation & entities stay exact.
  let out = ""
  let last = 0
  for (const match of line.matchAll(URL_RE)) {
    const idx = match.index ?? 0
    let rawUrl = match[0]
    let trail = ""
    while (rawUrl.length > 0 && /[.,);!?]/.test(rawUrl[rawUrl.length - 1])) {
      trail = rawUrl[rawUrl.length - 1] + trail
      rawUrl = rawUrl.slice(0, -1)
    }
    const before = line.slice(last, idx)
    out += escapeHtml(before).replace(/ {2,}/g, (m) => "&nbsp;".repeat(m.length - 1) + " ")
    const safeUrl = escapeHtml(rawUrl)
    out += `<a href="${safeUrl}" target="_blank" rel="noopener noreferrer">${safeUrl}</a>`
    if (trail) out += escapeHtml(trail)
    last = idx + match[0].length
  }
  if (last === 0) return escaped
  out += escapeHtml(line.slice(last)).replace(/ {2,}/g, (m) => "&nbsp;".repeat(m.length - 1) + " ")
  return out
}

export function textToHtml(text: string): string {
  const lines = text.replace(/\r\n/g, "\n").replace(/\r/g, "\n").split("\n")
  const html = lines.map((line) => (line === "" ? "<div><br></div>" : `<div>${linkifyEscapedLine(line)}</div>`)).join("")
  return `<div dir="ltr">${html}</div>`
}

export function appendSignature(
  plain: string,
  sigText?: string,
  sigEnabled?: boolean,
): { bodyWithSig: string; sigHtml: string } {
  const sig = sigText?.trim() ?? ""
  if (!sigEnabled || !sig) return { bodyWithSig: plain, sigHtml: "" }
  return {
    bodyWithSig: plain ? `${plain}\n\n--\n${sig}` : `--\n${sig}`,
    sigHtml: `<br><div class="gmail_signature" dir="ltr" style="color:#666">--<br>${textToHtml(sig)}</div>`,
  }
}
