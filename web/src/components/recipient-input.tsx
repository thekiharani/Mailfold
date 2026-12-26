import { X } from "lucide-react"
import { useEffect, useMemo, useRef, useState, type RefObject } from "react"
import { SenderAvatar } from "@/components/sender-avatar"
import { api, type ContactSuggestion } from "@/lib/api"
import { parseAddress } from "@/lib/format"
import { cn } from "@/lib/utils"

const EMAIL_RE = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

function parseChips(raw: string): string[] {
  return raw
    .split(/[,;]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

function joinChips(chips: string[]): string {
  return chips.join(", ")
}

export function RecipientInput({
  inputRef,
  value,
  onChange,
  placeholder,
  ariaLabel,
  className,
}: {
  inputRef?: RefObject<HTMLInputElement | null>
  value: string
  onChange: (next: string) => void
  placeholder?: string
  ariaLabel?: string
  className?: string
}) {
  const internalRef = useRef<HTMLInputElement>(null)
  const ref = inputRef ?? internalRef
  const wrapRef = useRef<HTMLDivElement>(null)

  const chips = useMemo(() => parseChips(value), [value])
  const [draft, setDraft] = useState("")
  const [open, setOpen] = useState(false)
  const [items, setItems] = useState<ContactSuggestion[]>([])
  const [activeIdx, setActiveIdx] = useState(0)

  const token = draft.trim()

  useEffect(() => {
    if (!open || !token) {
      setItems([])
      return
    }
    const timer = window.setTimeout(() => {
      void api
        .suggestContacts(token, undefined, 6)
        .then((res) => {
          const existing = new Set(chips.map((c) => parseAddress(c).email.toLowerCase()))
          setItems(res.filter((c) => !existing.has(c.email.toLowerCase())))
          setActiveIdx(0)
        })
        .catch(() => setItems([]))
    }, 150)
    return () => window.clearTimeout(timer)
  }, [token, open, chips])

  useEffect(() => {
    const onDocDown = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setOpen(false)
      }
    }
    document.addEventListener("mousedown", onDocDown)
    return () => document.removeEventListener("mousedown", onDocDown)
  }, [])

  const addChip = (raw: string) => {
    const parts = parseChips(raw)
    if (parts.length === 0) return
    const existing = new Set(chips.map((c) => c.toLowerCase()))
    const added = parts.filter((p) => !existing.has(p.toLowerCase()))
    if (added.length > 0) {
      onChange(joinChips([...chips, ...added]))
    }
    setDraft("")
    setOpen(false)
  }

  const removeChip = (idx: number) => {
    onChange(joinChips(chips.filter((_, i) => i !== idx)))
    ref.current?.focus()
  }

  return (
    <div
      ref={wrapRef}
      onClick={() => ref.current?.focus()}
      className={cn(
        "relative flex min-h-10 min-w-36 flex-1 flex-wrap items-center gap-1.5 py-1.5",
        className,
      )}
    >
      {chips.map((chip, idx) => {
        const parsed = parseAddress(chip)
        const isValid = EMAIL_RE.test(parsed.email)
        return (
          <span
            key={`${chip}-${idx}`}
            className={cn(
              "inline-flex max-w-full items-center gap-1 rounded-full border px-1.5 py-0.5 text-xs transition-colors",
              isValid
                ? "border-border/80 bg-secondary/80 text-foreground"
                : "border-destructive/50 bg-destructive/10 text-destructive",
            )}
          >
            <SenderAvatar name={parsed.name || parsed.email} email={parsed.email} className="size-4 text-[9px]" />
            <span className="max-w-48 truncate">{parsed.email}</span>
            <button
              type="button"
              aria-label={`Remove ${parsed.email}`}
              onClick={(e) => {
                e.stopPropagation()
                removeChip(idx)
              }}
              className="rounded-full p-0.5 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
            >
              <X className="size-3" />
            </button>
          </span>
        )
      })}

      <input
        ref={ref}
        value={draft}
        onFocus={() => setOpen(true)}
        onBlur={() => {
          if (draft.trim()) addChip(draft)
        }}
        onChange={(e) => {
          const val = e.target.value
          if (val.includes(",") || val.includes(";")) {
            const pieces = val.split(/[,;]+/)
            const tail = pieces.pop() ?? ""
            const complete = pieces.join(",")
            if (complete.trim()) addChip(complete)
            setDraft(tail.trimStart())
          } else {
            setDraft(val)
          }
          setOpen(true)
        }}
        onPaste={(e) => {
          const text = e.clipboardData.getData("text/plain")
          if (text && /[,;\n\s]/.test(text.trim())) {
            e.preventDefault()
            addChip(text.replace(/[\n\r\t]+/g, ","))
          }
        }}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown" && open && items.length > 0) {
            e.preventDefault()
            setActiveIdx((i) => (i + 1) % items.length)
          } else if (e.key === "ArrowUp" && open && items.length > 0) {
            e.preventDefault()
            setActiveIdx((i) => (i - 1 + items.length) % items.length)
          } else if (e.key === "Enter" || e.key === "Tab") {
            if (open && items.length > 0 && token.length > 0) {
              e.preventDefault()
              addChip(items[activeIdx].email)
            } else if (token.length > 0 && e.key === "Enter") {
              e.preventDefault()
              addChip(token)
            } else if (token.length > 0 && e.key === "Tab") {
              addChip(token)
            }
          } else if (e.key === "Backspace" && draft === "" && chips.length > 0) {
            removeChip(chips.length - 1)
          } else if (e.key === "Escape") {
            setOpen(false)
          }
        }}
        placeholder={chips.length === 0 ? placeholder : ""}
        aria-label={ariaLabel}
        autoComplete="off"
        className="min-w-28 flex-1 bg-transparent text-sm text-foreground outline-none placeholder:text-muted-foreground"
      />

      {open && items.length > 0 && token.length > 0 && (
        <div className="absolute top-full left-0 z-50 mt-1 w-72 overflow-hidden rounded-xl border border-border bg-popover p-1 shadow-lg">
          {items.map((c, idx) => (
            <button
              key={c.email}
              type="button"
              onMouseDown={(e) => {
                e.preventDefault()
                addChip(c.email)
              }}
              className={cn(
                "flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors",
                idx === activeIdx ? "bg-accent text-accent-foreground" : "hover:bg-accent/60",
              )}
            >
              <SenderAvatar name={c.name || c.email} email={c.email} className="size-6 shrink-0 text-[10px]" />
              <div className="min-w-0 flex-1">
                {c.name && <p className="truncate font-medium text-foreground">{c.name}</p>}
                <p className="truncate text-[11px] text-muted-foreground">{c.email}</p>
              </div>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
