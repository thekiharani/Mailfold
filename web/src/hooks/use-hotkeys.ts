import { useEffect } from "react"

type Handler = (e: KeyboardEvent) => void

/** Registers single-key shortcuts that are ignored while typing in a field. */
export function useHotkeys(map: Record<string, Handler>) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null
      const typing = !!t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.isContentEditable)
      const mod = e.metaKey || e.ctrlKey
      const key = (mod ? "mod+" : "") + (e.shiftKey && e.key.length > 1 ? "shift+" : "") + e.key
      const fn = map[key]
      if (!fn) return
      if (typing && !mod && key !== "Escape") return
      if (!mod && (e.altKey || e.metaKey || e.ctrlKey)) return
      fn(e)
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  })
}
