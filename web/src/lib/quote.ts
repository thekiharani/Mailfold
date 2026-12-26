import DOMPurify from "dompurify"
import { escapeHtml, textToHtml } from "@/lib/format"

const QUOTE_HEADER_RE =
  /^(On .+wrote:\s*|-{3,}\s*On .+wrote\s*-{3,}|-{3,}\s*Original Message\s*-{3,}|-{5,}\s*Forwarded message\s*-{5,})/i

const ZOHO_QUOTE_LINE_RE = /^-{3,}\s*On .+wrote\s*-{3,}\s*$/i

/**
 * Splits a plain-text email into the fresh message and the trimmed quoted reply/forward tail.
 */
export function splitQuotedText(raw: string): { main: string; quoted: string } {
  const text = raw.replace(/\r\n/g, "\n")
  const lines = text.split("\n")

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i].trim()
    if (QUOTE_HEADER_RE.test(line)) {
      const main = lines.slice(0, i).join("\n").trimEnd()
      const quoted = lines.slice(i).join("\n").trim()
      if (main && quoted) return { main, quoted }
      break
    }
    // Check two-line wrapped Gmail attribution: "On Fri, Dec 25, ...,\nuser@example.com wrote:"
    if (i + 1 < lines.length && /^On\s+.+,\s*$/i.test(line) && /wrote:\s*$/i.test(lines[i + 1].trim())) {
      const main = lines.slice(0, i).join("\n").trimEnd()
      const quoted = lines.slice(i).join("\n").trim()
      if (main && quoted) return { main, quoted }
      break
    }
  }

  // Fallback: detect trailing block of '>' quoted lines.
  let end = lines.length - 1
  while (end >= 0 && lines[end].trim() === "") end--
  let start = end
  while (start >= 0 && (lines[start].trimStart().startsWith(">") || lines[start].trim() === "")) {
    start--
  }
  const quoteLines = lines.slice(start + 1, end + 1)
  const hasRealQuote = quoteLines.some((l) => l.trimStart().startsWith(">"))
  if (hasRealQuote && start >= 0) {
    const main = lines.slice(0, start + 1).join("\n").trimEnd()
    const quoted = quoteLines.join("\n").trim()
    if (main && quoted) return { main, quoted }
  }

  return { main: text.trimEnd(), quoted: "" }
}

export interface SplitHtmlResult {
  main: string
  quoted: string
  /** True for newsletters, marketing layouts, or emails with explicit colors/tables/images. */
  isRichLayout: boolean
}

const RICH_BG_RE = /background(?:-color)?\s*:/i

function detectRichLayout(doc: DocumentFragment): boolean {
  if (doc.querySelector("style")) return true
  if (doc.querySelector("img")) return true
  for (const table of Array.from(doc.querySelectorAll("table"))) {
    if (
      table.hasAttribute("bgcolor") ||
      table.hasAttribute("background") ||
      table.hasAttribute("width") ||
      table.hasAttribute("cellpadding") ||
      table.getAttribute("role") === "presentation"
    ) {
      return true
    }
  }
  for (const el of Array.from(doc.querySelectorAll("[style], [bgcolor]"))) {
    if (el.hasAttribute("bgcolor")) return true
    const st = el.getAttribute("style") ?? ""
    if (RICH_BG_RE.test(st)) return true
  }
  return false
}

const QUOTE_SELECTOR = '.gmail_quote, .gmail_extra, .zm_quote, #zmail_quote, [id*="blockquote"], blockquote'

/**
 * Splits an HTML email into fresh content and trimmed Gmail/Zoho/standard quoted history,
 * and reports whether the email uses a rich marketing/styled layout.
 */
export function splitQuotedHtml(rawHtml: string): SplitHtmlResult {
  const sanitized = DOMPurify.sanitize(rawHtml, {
    FORCE_BODY: true,
    FORBID_TAGS: ["form", "iframe", "object", "embed", "base", "meta", "link"],
  })
  const template = document.createElement("template")
  template.innerHTML = sanitized
  const doc = template.content
  const isRichLayout = detectRichLayout(doc)

  const quotedParts: string[] = []
  const quoteNodes = doc.querySelectorAll(QUOTE_SELECTOR)
  for (const node of Array.from(quoteNodes)) {
    // Only extract top-level quote nodes (don't duplicate nested blockquotes).
    if (node.parentElement?.closest(QUOTE_SELECTOR)) continue
    quotedParts.push(node.outerHTML)
    node.remove()
  }

  // Also strip Zoho Mail inline quote headers ("---- On ... wrote ----") and everything following them.
  if (quotedParts.length === 0) {
    const candidates = Array.from(doc.querySelectorAll("div, p"))
    for (const el of candidates) {
      const txt = (el.textContent ?? "").trim()
      if (!ZOHO_QUOTE_LINE_RE.test(txt)) continue
      const parent = el.parentElement
      if (!parent) continue
      const collected: string[] = []
      let cur: Element | null = el
      while (cur) {
        collected.push(cur.outerHTML)
        const next: Element | null = cur.nextElementSibling
        cur.remove()
        cur = next
      }
      if (collected.length > 0) {
        quotedParts.push(collected.join("\n"))
        break
      }
    }
  }

  // Handle simple HTML replies that wrap plain text with "On ... wrote:\n> ..." (no blockquote tag).
  if (quotedParts.length === 0 && !isRichLayout) {
    const plain = doc.textContent || ""
    const split = splitQuotedText(plain)
    if (split.quoted) {
      return {
        main: textToHtml(split.main),
        quoted: textToHtml(split.quoted),
        isRichLayout: false,
      }
    }
  }

  // Trim trailing empty breaks left behind after extracting quote containers.
  const main = template.innerHTML.replace(/(?:\s*<br\s*\/?>\s*|\s*<div>\s*<\/div>\s*)+$/gi, "").trim()
  const quoted = quotedParts.join("\n").trim()
  return { main: main || sanitized, quoted, isRichLayout }
}

export interface ReplyHtmlOptions {
  mode: "reply" | "reply_all" | "forward"
  attrName?: string
  attrEmail?: string
  date?: string
  subject?: string
  to?: string
  bodyHtml?: string
  quotedHtml?: string
  quotedPlain?: string
}

function formatSenderHtml(name?: string, email?: string): string {
  const cleanEmail = (email ?? "").trim()
  const cleanName = (name ?? "").trim()
  if (!cleanEmail) return escapeHtml(cleanName)
  const link = `<a href="mailto:${escapeHtml(cleanEmail)}">${escapeHtml(cleanEmail)}</a>`
  if (cleanName && cleanName.toLowerCase() !== cleanEmail.toLowerCase()) {
    return `${escapeHtml(cleanName)} &lt;${link}&gt;`
  }
  return link
}

/**
 * Builds canonical Gmail/Zoho/Apple Mail/Outlook-compatible HTML for an outgoing reply or forward.
 */
export function buildReplyHtml(replyText: string, opts?: ReplyHtmlOptions): string {
  const bodyHtml = opts?.bodyHtml ? opts.bodyHtml : textToHtml(replyText)
  if (!opts || (!opts.quotedHtml?.trim() && !opts.quotedPlain?.trim())) {
    return bodyHtml
  }
  const innerHtml = opts.quotedHtml?.trim() ? opts.quotedHtml.trim() : textToHtml(opts.quotedPlain ?? "")

  if (opts.mode === "forward") {
    const fromHtml = formatSenderHtml(opts.attrName, opts.attrEmail)
    return `${bodyHtml}<br><div class="gmail_quote gmail_quote_container"><div dir="ltr" class="gmail_attr">---------- Forwarded message ---------<br>From: ${fromHtml}<br>Date: ${escapeHtml(opts.date ?? "")}<br>Subject: ${escapeHtml(opts.subject ?? "")}<br>To: ${escapeHtml(opts.to ?? "")}<br></div><br><br>${innerHtml}</div>`
  }

  const whoHtml = formatSenderHtml(opts.attrName, opts.attrEmail)
  return `${bodyHtml}<br><div class="gmail_quote gmail_quote_container"><div dir="ltr" class="gmail_attr">On ${escapeHtml(opts.date ?? "")}, ${whoHtml} wrote:<br></div><blockquote class="gmail_quote" style="margin:0px 0px 0px 0.8ex;border-left:1px solid rgb(204,204,204);padding-left:1ex">${innerHtml}</blockquote></div>`
}
