import DOMPurify from "dompurify"
import { MoreHorizontal, Moon, Sun } from "lucide-react"
import { useEffect, useMemo, useRef, useState } from "react"
import { escapeHtml } from "@/lib/format"
import { splitQuotedHtml, splitQuotedText } from "@/lib/quote"
import { cn } from "@/lib/utils"
import type { Theme } from "@/stores/ui"

DOMPurify.addHook("afterSanitizeAttributes", (node) => {
  if (node.tagName === "A") {
    node.setAttribute("target", "_blank")
    node.setAttribute("rel", "noopener noreferrer")
  }
})

const REMOTE = /<img[^>]+src\s*=\s*["']?https?:|url\(\s*["']?https?:|<img[^>]+srcset/i

export function hasRemoteContent(html: string): boolean {
  return REMOTE.test(html)
}

function TrimmedQuoteToggle({ expanded, onToggle }: { expanded: boolean; onToggle: () => void }) {
  return (
    <button
      type="button"
      onClick={onToggle}
      aria-expanded={expanded}
      aria-label={expanded ? "Hide trimmed content" : "Show trimmed content"}
      title={expanded ? "Hide trimmed content" : "Show trimmed content"}
      className="mt-3 inline-flex h-5 items-center justify-center rounded-full border border-border/80 bg-muted/80 px-2 text-muted-foreground transition-colors outline-none hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
    >
      <MoreHorizontal className="size-3.5" />
    </button>
  )
}

function RichIframe({
  html,
  allowImages,
  darkAdapted,
}: {
  html: string
  allowImages: boolean
  darkAdapted: boolean
}) {
  const ref = useRef<HTMLIFrameElement>(null)
  const [height, setHeight] = useState(120)

  const srcDoc = useMemo(() => {
    const clean = DOMPurify.sanitize(html, {
      FORCE_BODY: true,
      FORBID_TAGS: ["form", "iframe", "object", "embed", "base", "meta", "link"],
    })
    const img = allowImages ? "data: cid: https:" : "data: cid:"
    const darkCss = darkAdapted
      ? `html{filter:invert(0.91) hue-rotate(180deg);background:#fff}img,video,picture{filter:invert(1) hue-rotate(180deg)}`
      : ""
    return `<!doctype html><html><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src ${img}; style-src 'unsafe-inline'; font-src data:">
<meta name="referrer" content="no-referrer">
<base target="_blank">
<style>
html{color-scheme:light;overflow:hidden}
body{margin:0;padding:16px;background:#fff;color:#1f1f1f;font:14px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI",Inter,sans-serif;overflow-wrap:anywhere;overflow:hidden}
img{max-width:100%;height:auto}a{color:#0b57d0}blockquote{margin:0 0 0 .5em;padding-left:1em;border-left:2px solid #dadce0;color:#5f6368}
table{max-width:100%}pre{overflow-x:auto}
${darkCss}
</style></head><body>${clean}</body></html>`
  }, [html, allowImages, darkAdapted])

  useEffect(() => {
    const frame = ref.current
    if (!frame) return
    let ro: ResizeObserver | undefined
    const measure = () => {
      const d = frame.contentDocument
      if (!d) return
      const next = Math.max(d.body?.scrollHeight ?? 0, d.documentElement.scrollHeight)
      if (next > 0) setHeight(next)
    }
    const onLoad = () => {
      measure()
      const d = frame.contentDocument
      if (d?.body) {
        ro = new ResizeObserver(measure)
        ro.observe(d.body)
      }
      d?.querySelectorAll("img").forEach((i) => i.addEventListener("load", measure))
    }
    frame.addEventListener("load", onLoad)
    return () => {
      frame.removeEventListener("load", onLoad)
      ro?.disconnect()
    }
  }, [srcDoc])

  return (
    <iframe
      ref={ref}
      title="Message content"
      sandbox="allow-same-origin allow-popups allow-popups-to-escape-sandbox"
      scrolling="no"
      srcDoc={srcDoc}
      style={{ height }}
      className={cn(
        "block w-full overflow-hidden rounded-xl border border-border/80 shadow-xs",
        darkAdapted ? "bg-[#1a1c21]" : "bg-white",
      )}
    />
  )
}

/**
 * Renders email content the way Gmail does:
 * - Conversational / plain-text replies render directly on the native light/dark surface
 *   with zero white-box wrapper and zero inner scrollbars.
 * - Rich marketing/newsletter HTML renders inside a sandboxed white-paper iframe with
 *   exact ResizeObserver height (no vertical scrollbar).
 * - Quoted reply history is collapsed behind Gmail's `•••` trimmed-content toggle.
 */
export function EmailFrame({
  html,
  text,
  allowImages,
  theme,
}: {
  html?: string
  text?: string
  allowImages: boolean
  theme: Theme
}) {
  const [showQuoted, setShowQuoted] = useState(false)
  const [forceLight, setForceLight] = useState(false)
  const darkAdapted = theme === "dark" && !forceLight

  const parsedHtml = useMemo(() => (html ? splitQuotedHtml(html) : null), [html])
  const parsedText = useMemo(() => (!html ? splitQuotedText(text ?? "") : null), [html, text])

  // Simple conversational HTML: strip hardcoded colors/styles so it blends seamlessly in Dark & Light mode.
  const cleanMain = useMemo(() => {
    if (!parsedHtml || parsedHtml.isRichLayout) return ""
    const raw = parsedHtml.main || `<pre>${escapeHtml(text ?? "")}</pre>`
    return DOMPurify.sanitize(raw, {
      FORCE_BODY: true,
      FORBID_TAGS: ["form", "iframe", "object", "embed", "base", "meta", "link", "style", "script"],
      FORBID_ATTR: ["style", "bgcolor", "color", "background"],
    })
  }, [parsedHtml, text])

  const cleanQuoted = useMemo(() => {
    if (!parsedHtml || parsedHtml.isRichLayout || !parsedHtml.quoted) return ""
    return DOMPurify.sanitize(parsedHtml.quoted, {
      FORCE_BODY: true,
      FORBID_TAGS: ["form", "iframe", "object", "embed", "base", "meta", "link", "style", "script"],
      FORBID_ATTR: ["style", "bgcolor", "color", "background"],
    })
  }, [parsedHtml])

  // Plain-text email: native surface + Gmail trimmed-quote toggle.
  if (parsedText) {
    return (
      <div className="min-w-0">
        <div className="whitespace-pre-wrap break-words text-[14px] leading-relaxed text-foreground">
          {parsedText.main || "(empty message)"}
        </div>
        {parsedText.quoted && (
          <>
            <TrimmedQuoteToggle expanded={showQuoted} onToggle={() => setShowQuoted((v) => !v)} />
            {showQuoted && (
              <div className="mt-2 border-l-2 border-border pl-3 whitespace-pre-wrap break-words text-[13px] leading-relaxed text-muted-foreground">
                {parsedText.quoted}
              </div>
            )}
          </>
        )}
      </div>
    )
  }

  // Rich newsletter/marketing HTML: sandboxed iframe with exact height and dark-mode toggle.
  if (parsedHtml?.isRichLayout) {
    return (
      <div className="relative min-w-0">
        {theme === "dark" && (
          <button
            type="button"
            onClick={() => setForceLight((v) => !v)}
            className="absolute top-2.5 right-2.5 z-10 inline-flex items-center gap-1 rounded-full border border-border/80 bg-popover/90 px-2.5 py-1 text-[11px] font-medium text-foreground shadow-sm backdrop-blur-xs transition-colors hover:bg-accent"
          >
            {forceLight ? <Moon className="size-3" /> : <Sun className="size-3" />}
            {forceLight ? "Dark view" : "Original light"}
          </button>
        )}
        <RichIframe html={parsedHtml.main} allowImages={allowImages} darkAdapted={darkAdapted} />
        {parsedHtml.quoted && (
          <>
            <TrimmedQuoteToggle expanded={showQuoted} onToggle={() => setShowQuoted((v) => !v)} />
            {showQuoted && (
              <div className="mt-2">
                <RichIframe html={parsedHtml.quoted} allowImages={allowImages} darkAdapted={darkAdapted} />
              </div>
            )}
          </>
        )}
      </div>
    )
  }

  return (
    <div className="min-w-0">
      <div
        className={cn("email-prose")}
        dangerouslySetInnerHTML={{ __html: cleanMain }}
      />
      {cleanQuoted && (
        <>
          <TrimmedQuoteToggle expanded={showQuoted} onToggle={() => setShowQuoted((v) => !v)} />
          {showQuoted && (
            <div
              className="email-prose mt-2 border-l-2 border-border pl-3 text-[13px] text-muted-foreground [&_blockquote]:border-0 [&_blockquote]:pl-0"
              dangerouslySetInnerHTML={{ __html: cleanQuoted }}
            />
          )}
        </>
      )}
    </div>
  )
}
