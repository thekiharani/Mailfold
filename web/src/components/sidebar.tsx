import { CalendarDays, Command, Keyboard, Pencil, Tag, Users } from "lucide-react"
import { BrandWordmark } from "@/components/google-brand"
import { Skeleton } from "@/components/ui/skeleton"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { useLabels } from "@/hooks/queries"
import { FOLDERS, SYSTEM_LABELS } from "@/lib/folders"
import { cn } from "@/lib/utils"
import { useUI } from "@/stores/ui"

function NavItem({
  id,
  name,
  icon: Icon,
  count,
  collapsed = false,
}: {
  id: string
  name: string
  icon: typeof Tag
  count?: number
  collapsed?: boolean
}) {
  const active = useUI((s) => s.folder === id && !s.query)
  const setFolder = useUI((s) => s.setFolder)

  const button = (
    <button
      type="button"
      onClick={() => setFolder(id)}
      aria-current={active ? "page" : undefined}
      aria-label={name}
      className={cn(
        "group relative flex h-9 items-center rounded-full text-sm transition-colors outline-none",
        "focus-visible:ring-2 focus-visible:ring-ring",
        collapsed ? "mx-auto w-10 justify-center px-0" : "w-full gap-3 px-4",
        active
          ? "bg-nav-active font-semibold text-nav-active-foreground"
          : "text-foreground/80 hover:bg-accent/80 hover:text-foreground",
      )}
    >
      <Icon className={cn("size-4 shrink-0", active ? "text-nav-active-foreground" : "text-muted-foreground")} />
      {!collapsed && (
        <>
          <span className="flex-1 truncate text-left">{name}</span>
          {!!count && (
            <span
              className={cn(
                "text-xs tabular-nums",
                active ? "font-bold text-nav-active-foreground" : "font-semibold text-foreground/80",
              )}
            >
              {count > 999 ? "999+" : count}
            </span>
          )}
        </>
      )}
      {collapsed && !!count && (
        <span className="absolute top-1.5 right-1.5 size-2 rounded-full bg-primary" aria-hidden="true" />
      )}
    </button>
  )

  if (!collapsed) return button
  return (
    <Tooltip>
      <TooltipTrigger asChild>{button}</TooltipTrigger>
      <TooltipContent side="right">
        {name}
        {count ? ` (${count > 999 ? "999+" : count})` : ""}
      </TooltipContent>
    </Tooltip>
  )
}

export function Sidebar({ mobile = false, collapsed = false }: { mobile?: boolean; collapsed?: boolean }) {
  const openCompose = useUI((s) => s.openCompose)
  const setPalette = useUI((s) => s.setPalette)
  const setShortcutsOpen = useUI((s) => s.setShortcutsOpen)
  const setSidebar = useUI((s) => s.setSidebar)
  const rightPanel = useUI((s) => s.rightPanel)
  const setRightPanel = useUI((s) => s.setRightPanel)
  const labels = useLabels()

  const unread = new Map((labels.data ?? []).map((l) => [l.id, l.messages_unread]))
  const userLabels = (labels.data ?? [])
    .filter((l) => l.type === "user" && !SYSTEM_LABELS.has(l.id))
    .sort((a, b) => a.name.localeCompare(b.name))

  const composeBtn = (
    <button
      type="button"
      onClick={() => {
        setSidebar(false)
        openCompose()
      }}
      aria-label="Compose"
      className={cn(
        "inline-flex items-center justify-center rounded-2xl bg-compose text-sm font-semibold text-compose-foreground shadow-xs transition-all outline-none",
        "hover:shadow-md hover:brightness-[0.98] dark:hover:brightness-105 active:scale-[0.99]",
        "focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-sidebar",
        collapsed ? "mx-auto size-11" : "h-13 w-fit gap-3 px-5",
      )}
    >
      <Pencil className="size-4 shrink-0" />
      {!collapsed && (
        <>
          <span>Compose</span>
          <kbd className="ml-1 rounded bg-compose-foreground/10 px-1.5 py-0.5 font-mono text-[10px] font-medium">
            C
          </kbd>
        </>
      )}
    </button>
  )

  return (
    <div className={cn("flex h-full flex-col gap-3 bg-sidebar pb-3 pt-1", collapsed ? "px-2" : "px-3")}>
      {mobile && (
        <div className="flex items-center px-2 pt-3 pb-1">
          <BrandWordmark />
        </div>
      )}

      {collapsed ? (
        <Tooltip>
          <TooltipTrigger asChild>{composeBtn}</TooltipTrigger>
          <TooltipContent side="right">Compose (C)</TooltipContent>
        </Tooltip>
      ) : (
        composeBtn
      )}

      <nav className="flex-1 space-y-0.5 overflow-y-auto pr-0.5" aria-label="Mailboxes">
        {labels.isLoading
          ? FOLDERS.map((f) => <Skeleton key={f.id} className={cn("my-1 h-9 rounded-full", collapsed ? "mx-auto w-10" : "w-full")} />)
          : FOLDERS.map((f) => (
              <NavItem
                key={f.id}
                id={f.id}
                name={f.name}
                icon={f.icon}
                collapsed={collapsed}
                count={f.label === "INBOX" || f.label === "SPAM" ? unread.get(f.label) : undefined}
              />
            ))}

        {userLabels.length > 0 && (
          <>
            {!collapsed && (
              <div className="px-4 pt-5 pb-1.5 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
                Labels
              </div>
            )}
            {collapsed && <div className="my-2 border-t border-border/60" />}
            {userLabels.map((l) => (
              <NavItem key={l.id} id={`label:${l.id}`} name={l.name} icon={Tag} collapsed={collapsed} count={l.messages_unread} />
            ))}
          </>
        )}

        {/* Workspace tools shown in Sidebar only on < lg viewports (desktop uses WorkspaceRail). */}
        <div className="lg:hidden">
          <div className="px-4 pt-5 pb-1.5 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
            Workspace
          </div>
          <button
            type="button"
            onClick={() => {
              setSidebar(false)
              setRightPanel(rightPanel === "calendar" ? null : "calendar")
            }}
            aria-pressed={rightPanel === "calendar"}
            className={cn(
              "group flex h-9 w-full items-center gap-3 rounded-full px-4 text-sm transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring",
              rightPanel === "calendar"
                ? "bg-nav-active font-semibold text-nav-active-foreground"
                : "text-foreground/80 hover:bg-accent/80 hover:text-foreground",
            )}
          >
            <CalendarDays className={cn("size-4 shrink-0", rightPanel === "calendar" ? "text-nav-active-foreground" : "text-muted-foreground")} />
            <span className="flex-1 truncate text-left">Calendar</span>
          </button>
          <button
            type="button"
            onClick={() => {
              setSidebar(false)
              setRightPanel(rightPanel === "contacts" ? null : "contacts")
            }}
            aria-pressed={rightPanel === "contacts"}
            className={cn(
              "group flex h-9 w-full items-center gap-3 rounded-full px-4 text-sm transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring",
              rightPanel === "contacts"
                ? "bg-nav-active font-semibold text-nav-active-foreground"
                : "text-foreground/80 hover:bg-accent/80 hover:text-foreground",
            )}
          >
            <Users className={cn("size-4 shrink-0", rightPanel === "contacts" ? "text-nav-active-foreground" : "text-muted-foreground")} />
            <span className="flex-1 truncate text-left">Contacts</span>
          </button>
        </div>
      </nav>

      <div className="space-y-0.5">
        {collapsed ? (
          <>
            <Tooltip>
              <TooltipTrigger asChild>
                <button
                  type="button"
                  aria-label="Commands"
                  onClick={() => setPalette(true)}
                  className="mx-auto flex size-9 items-center justify-center rounded-full text-muted-foreground transition-colors outline-none hover:bg-accent/80 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                >
                  <Command className="size-4" />
                </button>
              </TooltipTrigger>
              <TooltipContent side="right">Commands (⌘K)</TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger asChild>
                <button
                  type="button"
                  aria-label="Keyboard shortcuts"
                  onClick={() => setShortcutsOpen(true)}
                  className="mx-auto flex size-9 items-center justify-center rounded-full text-muted-foreground transition-colors outline-none hover:bg-accent/80 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                >
                  <Keyboard className="size-4" />
                </button>
              </TooltipTrigger>
              <TooltipContent side="right">Shortcuts (?)</TooltipContent>
            </Tooltip>
          </>
        ) : (
          <>
            <button
              type="button"
              onClick={() => {
                setSidebar(false)
                setPalette(true)
              }}
              className="flex h-9 w-full items-center gap-2.5 rounded-full px-4 text-xs text-muted-foreground transition-colors outline-none hover:bg-accent/80 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
            >
              <Command className="size-3.5 shrink-0" />
              <span className="flex-1 text-left">Commands</span>
              <kbd className="rounded border bg-card/70 px-1.5 py-0.5 font-mono text-[10px]">⌘K</kbd>
            </button>
            <button
              type="button"
              onClick={() => {
                setSidebar(false)
                setShortcutsOpen(true)
              }}
              className="flex h-9 w-full items-center gap-2.5 rounded-full px-4 text-xs text-muted-foreground transition-colors outline-none hover:bg-accent/80 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
            >
              <Keyboard className="size-3.5 shrink-0" />
              <span className="flex-1 text-left">Shortcuts</span>
              <kbd className="rounded border bg-card/70 px-1.5 py-0.5 font-mono text-[10px]">?</kbd>
            </button>
          </>
        )}
      </div>
    </div>
  )
}
