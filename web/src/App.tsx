import { Loader2 } from "lucide-react"
import { lazy, Suspense, useEffect, useRef, useState } from "react"
import { ConnectScreen } from "@/components/connect-screen"
import { BrandWordmark } from "@/components/google-brand"
import { MessageList } from "@/components/message-list"
import { MessageReader } from "@/components/message-reader"
import { ShortcutsDialog } from "@/components/shortcuts-dialog"
import { Sidebar } from "@/components/sidebar"
import { ThemeSwitcher } from "@/components/theme-switcher"
import { TopBar, searchInputId } from "@/components/top-bar"
import { Sheet, SheetContent, SheetDescription, SheetTitle } from "@/components/ui/sheet"
import { WorkspaceRail } from "@/components/workspace-rail"
import {
  useAccounts,
  useFlatThreads,
  useModifyThreads,
  useThread,
  type ModifyThreadsVars,
} from "@/hooks/queries"
import { useHotkeys } from "@/hooks/use-hotkeys"
import { useMailEvents } from "@/hooks/use-mail-events"
import { ALL_ACCOUNTS, ApiError } from "@/lib/api"
import { cn } from "@/lib/utils"
import { useUI } from "@/stores/ui"

const Compose = lazy(() => import("@/components/compose").then(({ Compose }) => ({ default: Compose })))
const CommandPalette = lazy(() => import("@/components/command-palette").then(({ CommandPalette }) => ({ default: CommandPalette })))
const SignatureDialog = lazy(() => import("@/components/signature-dialog").then(({ SignatureDialog }) => ({ default: SignatureDialog })))

function LoadingScreen() {
  return (
    <div className="flex min-h-dvh flex-col bg-background">
      <header className="flex items-center justify-between px-5 py-4 sm:px-8">
        <BrandWordmark />
        <ThemeSwitcher />
      </header>
      <main className="flex flex-1 flex-col items-center justify-center gap-3 text-muted-foreground">
        <Loader2 className="size-6 animate-spin text-primary" />
        <p className="text-sm">Loading Mailfold…</p>
      </main>
    </div>
  )
}

function Mailbox() {
  useMailEvents()
  const ui = useUI()
  const { threads } = useFlatThreads()
  const { data: current } = useThread(ui.selectedId)
  const modifyThreads = useModifyThreads()
  const hasSelection = !!ui.selectedId

  const dragStartRef = useRef<{ x: number; width: number } | null>(null)
  const [resizing, setResizing] = useState(false)

  const move = (delta: 1 | -1) => {
    if (!threads.length) return
    const i = threads.findIndex((t) => t.id === ui.selectedId)
    const next =
      threads[
        Math.min(threads.length - 1, Math.max(0, i === -1 ? (delta === 1 ? 0 : threads.length - 1) : i + delta))
      ]
    ui.select(next.id, next.account)
  }
  const act = (v: Omit<ModifyThreadsVars, "threadIds">) => {
    const threadIds = ui.checked.length ? ui.checked : ui.selectedId ? [ui.selectedId] : []
    if (threadIds.length) modifyThreads({ threadIds, ...v })
  }

  useHotkeys({
    j: () => move(1),
    k: () => move(-1),
    ArrowDown: (e) => (e.preventDefault(), move(1)),
    ArrowUp: (e) => (e.preventDefault(), move(-1)),
    Escape: () => {
      if (ui.compose) return
      if (ui.labelPickerOpen) {
        ui.setLabelPickerOpen(false)
        return
      }
      if (ui.shortcutsOpen) {
        ui.setShortcutsOpen(false)
        return
      }
      if (ui.replyIntent) {
        ui.closeReply()
        return
      }
      ui.select(null)
    },
    c: () => ui.openCompose(),
    "/": (e) => (e.preventDefault(), document.getElementById(searchInputId)?.focus()),
    "?": (e) => (e.preventDefault(), ui.setShortcutsOpen(!ui.shortcutsOpen)),
    l: (e) => {
      if (!current) return
      e.preventDefault()
      ui.setLabelPickerOpen(true)
    },
    "mod+k": (e) => (e.preventDefault(), ui.setPalette(!ui.paletteOpen)),
    e: () => act({ remove: ["INBOX"], toastMessage: "Conversation archived" }),
    "#": () => act({ add: ["TRASH"], remove: ["INBOX"], toastMessage: "Moved to trash" }),
    "!": () => act({ add: ["SPAM"], remove: ["INBOX"], toastMessage: "Marked as spam" }),
    u: () => act({ add: ["UNREAD"], toastMessage: "Marked as unread" }),
    s: () => {
      const starred = current?.label_ids.includes("STARRED")
      act(starred ? { remove: ["STARRED"] } : { add: ["STARRED"] })
    },
    r: () => current && ui.openReply({ threadId: current.id, mode: "reply" }),
    a: () => current && ui.openReply({ threadId: current.id, mode: "reply_all" }),
    f: () => current && ui.openReply({ threadId: current.id, mode: "forward" }),
  })

  return (
    <div className={cn("flex h-dvh flex-col overflow-hidden bg-background", resizing && "cursor-col-resize select-none")}>
      <TopBar />

      <div className="flex min-h-0 flex-1 overflow-hidden">
        <aside
          className={cn(
            "hidden shrink-0 transition-[width] duration-200 ease-out lg:block",
            ui.sidebarCollapsed ? "w-[68px]" : "w-60",
          )}
        >
          <Sidebar collapsed={ui.sidebarCollapsed} />
        </aside>

        <Sheet open={ui.sidebarOpen} onOpenChange={ui.setSidebar}>
          <SheetContent side="left" className="w-72 border-r bg-sidebar p-0 lg:hidden">
            <SheetTitle className="sr-only">Mailboxes</SheetTitle>
            <SheetDescription className="sr-only">Navigate between mailboxes and labels</SheetDescription>
            <Sidebar mobile />
          </SheetContent>
        </Sheet>

        <main className="flex min-w-0 flex-1 overflow-hidden bg-card lg:mr-2 lg:mb-3 lg:rounded-2xl lg:border lg:shadow-xs">
          <div
            style={{ width: undefined }}
            className={cn(
              "flex min-h-0 w-full min-w-0 lg:w-[var(--list-w)] lg:shrink-0",
              hasSelection && "max-lg:hidden",
            )}
          >
            <style>{`@media (min-width: 1024px) { :root { --list-w: ${ui.listWidth}px; } }`}</style>
            <MessageList className="w-full min-w-0" />
          </div>

          {/* Draggable vertical resize handle (desktop only) */}
          <div
            role="separator"
            aria-orientation="vertical"
            aria-label="Resize conversation list"
            tabIndex={0}
            title="Drag to resize · Double-click to reset"
            onDoubleClick={() => ui.setListWidth(368)}
            onPointerDown={(e) => {
              e.currentTarget.setPointerCapture(e.pointerId)
              dragStartRef.current = { x: e.clientX, width: ui.listWidth }
              setResizing(true)
            }}
            onPointerMove={(e) => {
              if (!dragStartRef.current) return
              const delta = e.clientX - dragStartRef.current.x
              ui.setListWidth(dragStartRef.current.width + delta)
            }}
            onPointerUp={(e) => {
              if (dragStartRef.current) {
                e.currentTarget.releasePointerCapture(e.pointerId)
                dragStartRef.current = null
                setResizing(false)
              }
            }}
            onPointerCancel={() => {
              dragStartRef.current = null
              setResizing(false)
            }}
            className={cn(
              "relative hidden w-[5px] shrink-0 cursor-col-resize items-center justify-center border-r border-border transition-colors lg:flex",
              "hover:bg-primary/15 active:bg-primary/25",
              resizing && "bg-primary/25",
            )}
          />

          <MessageReader className={cn("min-w-0 flex-1", !hasSelection && "max-lg:hidden")} />
        </main>

        <WorkspaceRail />
      </div>

      <Suspense fallback={null}>
        {ui.compose && <Compose />}
        {ui.paletteOpen && <CommandPalette />}
        {ui.signatureOpen && <SignatureDialog />}
      </Suspense>
      <ShortcutsDialog />
    </div>
  )
}

export default function App() {
  const accounts = useAccounts()
  const { account, setAccount } = useUI()

  useEffect(() => {
    const list = accounts.data
    if (list?.length && (!account || (account !== ALL_ACCOUNTS && !list.some((a) => a.email === account)))) {
      setAccount(list[0].email)
    }
  }, [accounts.data, account, setAccount])

  if (accounts.isLoading) return <LoadingScreen />
  if (accounts.error instanceof ApiError && accounts.error.status === 401) return <ConnectScreen />
  if (accounts.error) return <ConnectScreen error={accounts.error.message} />
  if (!accounts.data?.length) return <ConnectScreen />
  if (!account) return <LoadingScreen />
  return <Mailbox />
}
