import DOMPurify from "dompurify"
import type { FullMessage } from "@/lib/api"
import { fullDate, parseAddress, parseAddressList } from "@/lib/format"
import type { ComposeDraft } from "@/stores/ui"

const BLOCK_TAGS = new Set([
  "DIV",
  "P",
  "SECTION",
  "ARTICLE",
  "HEADER",
  "FOOTER",
  "TABLE",
  "TR",
  "H1",
  "H2",
  "H3",
  "H4",
  "H5",
  "H6",
  "BLOCKQUOTE",
  "PRE",
  "HR",
  "UL",
  "OL",
])

/** Converts HTML into readable plain text preserving line breaks, paragraphs, lists, and cells. */
export function htmlToPlainText(html: string): string {
  const template = document.createElement("template")
  template.innerHTML = html
  const doc = template.content
  doc.querySelectorAll("style, script, head, noscript").forEach((el) => el.remove())

  const chunks: string[] = []
  const ensureNewline = () => {
    if (chunks.length === 0) return
    const last = chunks[chunks.length - 1]
    if (!last.endsWith("\n")) chunks.push("\n")
  }

  const walk = (node: Node) => {
    if (node.nodeType === Node.TEXT_NODE) {
      const text = node.textContent ?? ""
      if (text) chunks.push(text.replace(/\r\n/g, "\n").replace(/\r/g, "\n"))
      return
    }
    if (node.nodeType !== Node.ELEMENT_NODE) return
    const el = node as Element
    const tag = el.tagName

    if (tag === "BR") {
      chunks.push("\n")
      return
    }
    if (tag === "HR") {
      ensureNewline()
      chunks.push("---\n")
      return
    }
    if (tag === "LI") {
      ensureNewline()
      chunks.push("• ")
      el.childNodes.forEach(walk)
      ensureNewline()
      return
    }
    if (tag === "TD" || tag === "TH") {
      el.childNodes.forEach(walk)
      chunks.push(" ")
      return
    }

    const isBlock = BLOCK_TAGS.has(tag)
    if (isBlock) ensureNewline()
    el.childNodes.forEach(walk)
    if (isBlock) ensureNewline()
  }

  doc.childNodes.forEach(walk)
  return chunks
    .join("")
    .replace(/\r\n/g, "\n")
    .split("\n")
    .map((line) => line.replace(/[ \t]+$/g, ""))
    .join("\n")
    .replace(/\n{3,}/g, "\n\n")
    .trim()
}

export function plainText(m: FullMessage): string {
  if (m.text) return m.text.replace(/\r\n/g, "\n").trim()
  if (!m.html) return m.snippet ?? ""
  return htmlToPlainText(m.html)
}

function sanitizeQuotedHtml(html?: string): string {
  if (!html?.trim()) return ""
  return DOMPurify.sanitize(html, {
    FORCE_BODY: true,
    FORBID_TAGS: ["script", "style", "meta", "base", "link", "form", "iframe", "object", "embed"],
  }).trim()
}

const quote = (t: string) =>
  t
    .split("\n")
    .map((l) => `> ${l}`)
    .join("\n")

const prefixed = (prefix: string, subject = "") =>
  new RegExp(`^${prefix}:`, "i").test(subject.trim()) ? subject : `${prefix}: ${subject}`

/** Formats "On <date>, <name> <<email>> wrote:" without duplicating email <email>. */
export function formatAttribution(m: FullMessage): string {
  const from = parseAddress(m.from)
  const who =
    from.name && from.name.toLowerCase() !== from.email.toLowerCase()
      ? `${from.name} <${from.email}>`
      : from.email
  return `On ${fullDate(m.internal_date)}, ${who} wrote:`
}

export interface InlineReplyDraft {
  mode: "reply" | "reply_all" | "forward"
  to: string
  cc: string
  subject: string
  body: string
  quotedAttr: string
  quotedText: string
  quotedHtml: string
  quotedFromName: string
  quotedFromEmail: string
  quotedDate: string
  quotedSubject: string
  quotedTo: string
  threadId: string
  inReplyTo?: string
  references?: string
}

/**
 * Builds a clean inline reply/reply-all/forward draft.
 * If replying to a message sent by `me`, targets the original recipient instead of self.
 */
export function buildInlineReply(
  m: FullMessage,
  mode: "reply" | "reply_all" | "forward",
  me: string,
): InlineReplyDraft {
  const meLower = me.toLowerCase()
  const sender = parseAddress(m.reply_to || m.from)
  const fromParsed = parseAddress(m.from)
  const fromMe = sender.email.toLowerCase() === meLower
  const qDate = fullDate(m.internal_date)
  const qHtml = sanitizeQuotedHtml(m.html)

  if (mode === "forward") {
    const fwdHeader = [
      "---------- Forwarded message ---------",
      `From: ${m.from ?? ""}`,
      `Date: ${qDate}`,
      `Subject: ${m.subject ?? ""}`,
      `To: ${m.to ?? ""}`,
      "",
      plainText(m),
    ].join("\n")
    return {
      mode,
      to: "",
      cc: "",
      subject: prefixed("Fwd", m.subject),
      body: "",
      quotedAttr: "",
      quotedText: fwdHeader,
      quotedHtml: qHtml,
      quotedFromName: fromParsed.name,
      quotedFromEmail: fromParsed.email,
      quotedDate: qDate,
      quotedSubject: m.subject ?? "",
      quotedTo: m.to ?? "",
      threadId: m.thread_id,
    }
  }

  const toList = parseAddressList(m.to)
  const targetTo = fromMe
    ? toList.map((a) => a.email).join(", ") || sender.email
    : sender.email

  const ccEmails =
    mode === "reply_all"
      ? [
          ...new Set(
            [...toList, ...parseAddressList(m.cc)]
              .map((a) => a.email)
              .filter(
                (email) =>
                  email.toLowerCase() !== meLower &&
                  !targetTo.toLowerCase().includes(email.toLowerCase()),
              ),
          ),
        ].join(", ")
      : ""

  return {
    mode,
    to: targetTo,
    cc: ccEmails,
    subject: prefixed("Re", m.subject),
    body: "",
    quotedAttr: formatAttribution(m),
    quotedText: plainText(m),
    quotedHtml: qHtml,
    quotedFromName: fromParsed.name,
    quotedFromEmail: fromParsed.email,
    quotedDate: qDate,
    quotedSubject: m.subject ?? "",
    quotedTo: m.to ?? "",
    threadId: m.thread_id,
    inReplyTo: m.message_id,
    references: [m.references, m.message_id].filter(Boolean).join(" "),
  }
}

type Draft = Partial<ComposeDraft>

export function buildReply(m: FullMessage, all: boolean, me: string): Draft {
  const d = buildInlineReply(m, all ? "reply_all" : "reply", me)
  return {
    to: d.to,
    cc: d.cc,
    subject: d.subject,
    body: d.quotedText ? `\n\n${d.quotedAttr}\n${quote(d.quotedText)}` : "",
    threadId: d.threadId,
    inReplyTo: d.inReplyTo,
    references: d.references,
  }
}

export function buildForward(m: FullMessage): Draft {
  const d = buildInlineReply(m, "forward", "")
  return {
    subject: d.subject,
    body: `\n\n${d.quotedText}`,
  }
}
