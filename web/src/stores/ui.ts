import { create } from "zustand"
import { persist } from "zustand/middleware"

export type Theme = "light" | "dark"
export type ThemePref = Theme | "system"
export type RightPanel = "calendar" | "contacts" | null
export type Density = "comfortable" | "compact"

export interface ComposeDraft {
  key: number
  to: string
  cc: string
  bcc: string
  subject: string
  body: string
  threadId?: string
  inReplyTo?: string
  references?: string
}

export interface ReplyIntent {
  threadId: string
  messageId?: string
  mode: "reply" | "reply_all" | "forward"
  initialBody?: string
  key: number
}

interface UIState {
  account: string | null
  folder: string // folder id or `label:<id>`
  query: string
  unreadOnly: boolean
  selectedId: string | null
  selectedAccount: string | null
  checked: string[]
  themePref: ThemePref
  theme: Theme
  alwaysLoadImages: boolean
  loadImagesFor: string[]
  compose: ComposeDraft | null
  replyIntent: ReplyIntent | null
  drafts: Record<string, string>
  paletteOpen: boolean
  sidebarOpen: boolean
  sidebarCollapsed: boolean
  listWidth: number
  density: Density
  signatureOpen: boolean
  shortcutsOpen: boolean
  labelPickerOpen: boolean
  rightPanel: RightPanel

  setAccount: (a: string) => void
  setFolder: (f: string) => void
  setQuery: (q: string) => void
  setUnreadOnly: (v: boolean) => void
  select: (id: string | null, ownerAccount?: string | null) => void
  toggleChecked: (id: string) => void
  setChecked: (ids: string[]) => void
  setThemePref: (t: ThemePref) => void
  setAlwaysLoadImages: (v: boolean) => void
  allowImages: (sender: string) => void
  openCompose: (d?: Partial<ComposeDraft>) => void
  closeCompose: () => void
  openReply: (intent: Omit<ReplyIntent, "key">) => void
  closeReply: () => void
  saveDraft: (key: string, text: string) => void
  clearDraft: (key: string) => void
  clearPrivateData: () => void
  setPalette: (o: boolean) => void
  setSidebar: (o: boolean) => void
  setSidebarCollapsed: (c: boolean) => void
  setListWidth: (w: number) => void
  setDensity: (d: Density) => void
  setSignatureOpen: (o: boolean) => void
  setShortcutsOpen: (o: boolean) => void
  setLabelPickerOpen: (o: boolean) => void
  setRightPanel: (p: RightPanel) => void
}

const systemTheme = (): Theme => (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light")
const resolve = (p: ThemePref): Theme => (p === "system" ? systemTheme() : p)

export const useUI = create<UIState>()(
  persist(
    (set) => ({
      account: null,
      folder: "inbox",
      query: "",
      unreadOnly: false,
      selectedId: null,
      selectedAccount: null,
      checked: [],
      themePref: "system",
      theme: resolve("system"),
      alwaysLoadImages: false,
      loadImagesFor: [],
      compose: null,
      replyIntent: null,
      drafts: {},
      paletteOpen: false,
      sidebarOpen: false,
      sidebarCollapsed: false,
      listWidth: 368,
      density: "comfortable",
      signatureOpen: false,
      shortcutsOpen: false,
      labelPickerOpen: false,
      rightPanel: null,

      setAccount: (account) => set({ account, unreadOnly: false, selectedId: null, selectedAccount: null, checked: [], replyIntent: null }),
      setFolder: (folder) => set({ folder, query: "", unreadOnly: false, selectedId: null, selectedAccount: null, checked: [], replyIntent: null, sidebarOpen: false }),
      setQuery: (query) => set({ query, unreadOnly: false, selectedId: null, selectedAccount: null, checked: [], replyIntent: null }),
      setUnreadOnly: (unreadOnly) => set({ unreadOnly, checked: [] }),
      select: (selectedId, ownerAccount) =>
        set((s) => ({
          selectedId,
          selectedAccount: selectedId ? (ownerAccount ?? s.selectedAccount) : null,
          replyIntent: s.selectedId === selectedId ? s.replyIntent : null,
        })),
      toggleChecked: (id) =>
        set((s) => ({ checked: s.checked.includes(id) ? s.checked.filter((x) => x !== id) : [...s.checked, id] })),
      setChecked: (checked) => set({ checked }),
      setThemePref: (themePref) => set({ themePref, theme: resolve(themePref) }),
      setAlwaysLoadImages: (alwaysLoadImages) => set({ alwaysLoadImages }),
      allowImages: (sender) => set((s) => ({ loadImagesFor: [...new Set([...s.loadImagesFor, sender])] })),
      openCompose: (d) =>
        set({
          compose: { key: Date.now(), to: "", cc: "", bcc: "", subject: "", body: "", ...d },
        }),
      closeCompose: () => set({ compose: null }),
      openReply: (intent) => set({ replyIntent: { ...intent, key: Date.now() } }),
      closeReply: () => set({ replyIntent: null }),
      clearPrivateData: () => {
        set({
          account: null, selectedAccount: null, selectedId: null, checked: [], query: "",
          folder: "inbox", drafts: {}, compose: null, replyIntent: null,
          alwaysLoadImages: false, loadImagesFor: [],
        })
        localStorage.setItem("mail-session-ended", String(Date.now()))
      },
      saveDraft: (key, text) =>
        set((s) => {
          if (!text.trim()) {
            const next = { ...s.drafts }
            delete next[key]
            return { drafts: next }
          }
          return { drafts: { ...s.drafts, [key]: text } }
        }),
      clearDraft: (key) =>
        set((s) => {
          if (!(key in s.drafts)) return s
          const next = { ...s.drafts }
          delete next[key]
          return { drafts: next }
        }),
      setPalette: (paletteOpen) => set({ paletteOpen }),
      setSidebar: (sidebarOpen) => set({ sidebarOpen }),
      setSidebarCollapsed: (sidebarCollapsed) => set({ sidebarCollapsed }),
      setListWidth: (w) => set({ listWidth: Math.min(540, Math.max(280, Math.round(w))) }),
      setDensity: (density) => set({ density }),
      setSignatureOpen: (signatureOpen) => set({ signatureOpen }),
      setShortcutsOpen: (shortcutsOpen) => set({ shortcutsOpen }),
      setLabelPickerOpen: (labelPickerOpen) => set({ labelPickerOpen }),
      setRightPanel: (rightPanel) => set({ rightPanel }),
    }),
    {
      name: "mail-ui",
      // Discard old persisted drafts and the previous remote-image default.
      version: 1,
      migrate: (old) => {
        const { themePref, sidebarCollapsed, listWidth, density } = old as UIState
        return { themePref, sidebarCollapsed, listWidth, density }
      },
      partialize: (s) => ({
        themePref: s.themePref,
        sidebarCollapsed: s.sidebarCollapsed,
        listWidth: s.listWidth,
        density: s.density,
        rightPanel: s.rightPanel,
      }),
      onRehydrateStorage: () => (s) => s?.setThemePref(s.themePref),
    },
  ),
)

/** Keeps the <html> class in sync with the theme and the OS preference. */
export function initTheme() {
  window.addEventListener("storage", (event) => {
    if (event.key === "mail-session-ended") location.replace("/")
  })
  const apply = () => {
    const { theme } = useUI.getState()
    document.documentElement.classList.toggle("dark", theme === "dark")
    localStorage.setItem("theme", useUI.getState().themePref)
  }
  apply()
  useUI.subscribe(apply)
  matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => {
    const s = useUI.getState()
    if (s.themePref === "system") s.setThemePref("system")
  })
}
