import DOMPurify from "dompurify"
import {
  Bold,
  Italic,
  Link2,
  List,
  ListOrdered,
  Quote,
  RemoveFormatting,
  Underline,
} from "lucide-react"
import { useEffect, useRef, useState, type RefObject } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { textToHtml } from "@/lib/format"
import { htmlToPlainText } from "@/lib/reply"
import { cn } from "@/lib/utils"

const ALLOWED_TAGS = [
  "div",
  "p",
  "br",
  "b",
  "strong",
  "i",
  "em",
  "u",
  "s",
  "ul",
  "ol",
  "li",
  "a",
  "blockquote",
  "code",
  "pre",
  "span",
]

const ALLOWED_ATTR = ["href", "target", "rel", "dir"]

const HAS_HTML_RE = /<\/?(div|p|br|b|strong|i|em|u|s|ul|ol|li|a|blockquote|code|pre|span)\b/i

export function sanitizeEmailHtml(html: string): string {
  return DOMPurify.sanitize(html, {
    ALLOWED_TAGS,
    ALLOWED_ATTR,
    FORBID_ATTR: ["style", "class", "id"],
  })
}

export function normalizeEditorHtml(raw: string): string {
  const trimmed = raw.trim()
  if (!trimmed) return ""
  if (HAS_HTML_RE.test(trimmed)) return sanitizeEmailHtml(trimmed)
  return textToHtml(trimmed)
}

export function richContentToPayload(raw: string): { text: string; html: string } {
  const trimmed = raw.trim()
  if (!trimmed) return { text: "", html: "" }
  if (!HAS_HTML_RE.test(trimmed)) {
    return { text: raw, html: textToHtml(raw) }
  }
  const clean = sanitizeEmailHtml(trimmed)
  const html = clean.startsWith('<div dir="ltr">') ? clean : `<div dir="ltr">${clean}</div>`
  const text = htmlToPlainText(clean).replace(/\n{3,}/g, "\n\n").trim()
  return { text, html }
}

function ToolbarBtn({
  icon: Icon,
  label,
  onAction,
}: {
  icon: typeof Bold
  label: string
  onAction: () => void
}) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <button
          type="button"
          aria-label={label}
          onMouseDown={(e) => {
            e.preventDefault()
            onAction()
          }}
          className="flex size-7 items-center justify-center rounded-md text-muted-foreground transition-colors outline-none hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
        >
          <Icon className="size-3.5" />
        </button>
      </TooltipTrigger>
      <TooltipContent side="top">{label}</TooltipContent>
    </Tooltip>
  )
}

export function RichEditor({
  editorRef,
  value,
  onChange,
  onPasteFiles,
  placeholder = "Write your message…",
  ariaLabel = "Message body",
  minHeight = 140,
  className,
  autoFocus = false,
}: {
  editorRef?: RefObject<HTMLDivElement | null>
  value: string
  onChange: (html: string, plainText: string) => void
  onPasteFiles?: (files: FileList) => void
  placeholder?: string
  ariaLabel?: string
  minHeight?: number
  className?: string
  autoFocus?: boolean
}) {
  const internalRef = useRef<HTMLDivElement>(null)
  const ref = editorRef ?? internalRef
  const lastEmittedRef = useRef<string | null>(null)
  const [linkOpen, setLinkOpen] = useState(false)
  const [linkUrl, setLinkUrl] = useState("")
  const savedRangeRef = useRef<Range | null>(null)
  const [empty, setEmpty] = useState(() => !value.trim())

  // Hydrate content on mount or when value changes externally (AI draft, undo, reset).
  useEffect(() => {
    const el = ref.current
    if (!el) return
    if (lastEmittedRef.current === value) return
    const nextHtml = normalizeEditorHtml(value)
    if (el.innerHTML !== nextHtml) {
      el.innerHTML = nextHtml
    }
    lastEmittedRef.current = value
    setEmpty(!htmlToPlainText(el.innerHTML).trim())
  }, [value, ref])

  useEffect(() => {
    if (autoFocus) ref.current?.focus()
  }, [autoFocus, ref])

  const emit = () => {
    const el = ref.current
    if (!el) return
    const rawHtml = el.innerHTML
    const plain = htmlToPlainText(rawHtml).replace(/\u00a0/g, " ")
    const isEmpty = !plain.trim() && !/<(img|hr)\b/i.test(rawHtml)
    setEmpty(isEmpty)
    const clean = isEmpty ? "" : sanitizeEmailHtml(rawHtml)
    lastEmittedRef.current = clean
    onChange(clean, isEmpty ? "" : plain.trimEnd())
  }

  const exec = (cmd: string, arg?: string) => {
    ref.current?.focus()
    document.execCommand(cmd, false, arg)
    emit()
  }

  const saveSelection = () => {
    const sel = window.getSelection()
    if (sel && sel.rangeCount > 0) {
      savedRangeRef.current = sel.getRangeAt(0).cloneRange()
    }
  }

  const applyLink = () => {
    const trimmed = linkUrl.trim()
    setLinkOpen(false)
    setLinkUrl("")
    if (!trimmed) return
    const safeUrl = /^(https?:|mailto:)/i.test(trimmed) ? trimmed : `https://${trimmed}`
    ref.current?.focus()
    const sel = window.getSelection()
    if (sel && savedRangeRef.current) {
      sel.removeAllRanges()
      sel.addRange(savedRangeRef.current)
    }
    if (sel && sel.isCollapsed) {
      const a = document.createElement("a")
      a.href = safeUrl
      a.target = "_blank"
      a.rel = "noopener noreferrer"
      a.textContent = trimmed
      const range = sel.getRangeAt(0)
      range.insertNode(a)
      range.setStartAfter(a)
      range.collapse(true)
      sel.removeAllRanges()
      sel.addRange(range)
    } else {
      document.execCommand("createLink", false, safeUrl)
    }
    savedRangeRef.current = null
    emit()
  }

  return (
    <div className={cn("flex min-h-0 flex-1 flex-col", className)}>
      <div className="relative min-h-0 flex-1 overflow-y-auto">
        {empty && (
          <div className="pointer-events-none absolute top-3.5 left-4 text-sm text-muted-foreground select-none">
            {placeholder}
          </div>
        )}
        <div
          ref={ref}
          contentEditable
          suppressContentEditableWarning
          role="textbox"
          aria-multiline="true"
          aria-label={ariaLabel}
          onInput={emit}
          onKeyDown={(e) => {
            if (e.metaKey || e.ctrlKey) {
              const k = e.key.toLowerCase()
              if (k === "b") {
                e.preventDefault()
                exec("bold")
              } else if (k === "i") {
                e.preventDefault()
                exec("italic")
              } else if (k === "u") {
                e.preventDefault()
                exec("underline")
              }
            }
          }}
          onPaste={(e) => {
            if (e.clipboardData.files.length > 0 && onPasteFiles) {
              e.preventDefault()
              onPasteFiles(e.clipboardData.files)
              return
            }
            e.preventDefault()
            const text = e.clipboardData.getData("text/plain")
            if (text) {
              document.execCommand("insertText", false, text)
              emit()
            }
          }}
          style={{ minHeight }}
          className={cn(
            "h-full w-full px-4 py-3.5 text-sm leading-relaxed text-foreground outline-none",
            "[&_a]:text-primary [&_a]:underline [&_blockquote]:my-1 [&_blockquote]:border-l-2 [&_blockquote]:border-border [&_blockquote]:pl-3 [&_blockquote]:text-muted-foreground",
            "[&_ol]:my-1 [&_ol]:list-decimal [&_ol]:pl-5 [&_ul]:my-1 [&_ul]:list-disc [&_ul]:pl-5",
          )}
        />
      </div>

      <div className="flex shrink-0 items-center gap-0.5 border-t border-border/60 bg-muted/20 px-2.5 py-1">
        <ToolbarBtn icon={Bold} label="Bold (⌘B)" onAction={() => exec("bold")} />
        <ToolbarBtn icon={Italic} label="Italic (⌘I)" onAction={() => exec("italic")} />
        <ToolbarBtn icon={Underline} label="Underline (⌘U)" onAction={() => exec("underline")} />
        <span className="mx-1 h-4 w-px bg-border" />
        <ToolbarBtn icon={List} label="Bulleted list" onAction={() => exec("insertUnorderedList")} />
        <ToolbarBtn icon={ListOrdered} label="Numbered list" onAction={() => exec("insertOrderedList")} />
        <ToolbarBtn icon={Quote} label="Quote" onAction={() => exec("formatBlock", "blockquote")} />
        <Popover
          open={linkOpen}
          onOpenChange={(o) => {
            if (o) saveSelection()
            setLinkOpen(o)
          }}
        >
          <PopoverTrigger asChild>
            <button
              type="button"
              aria-label="Insert link"
              className="flex size-7 items-center justify-center rounded-md text-muted-foreground transition-colors outline-none hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
            >
              <Link2 className="size-3.5" />
            </button>
          </PopoverTrigger>
          <PopoverContent align="start" className="w-72 p-2.5">
            <form
              className="flex items-center gap-1.5"
              onSubmit={(e) => {
                e.preventDefault()
                applyLink()
              }}
            >
              <Input
                value={linkUrl}
                onChange={(e) => setLinkUrl(e.target.value)}
                placeholder="https://example.com"
                className="h-8 text-xs"
                autoFocus
              />
              <Button type="submit" size="sm" className="h-8 rounded-lg px-3 text-xs">
                Add
              </Button>
            </form>
          </PopoverContent>
        </Popover>
        <ToolbarBtn icon={RemoveFormatting} label="Clear formatting" onAction={() => exec("removeFormat")} />
      </div>
    </div>
  )
}
