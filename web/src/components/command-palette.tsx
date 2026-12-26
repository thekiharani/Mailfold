import {
  Archive,
  CalendarDays,
  Forward,
  Image,
  ImageOff,
  Keyboard,
  Layers,
  Mail,
  Monitor,
  Moon,
  PanelLeft,
  PenSquare,
  Reply,
  ReplyAll,
  Rows3,
  Search,
  Star,
  Sun,
  Tag,
  Trash2,
  Users,
} from "lucide-react"
import { searchInputId } from "@/components/top-bar"
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
  CommandShortcut,
} from "@/components/ui/command"
import { useAccounts, useLabels, useModifyThreads, useThread } from "@/hooks/queries"
import { ALL_ACCOUNTS } from "@/lib/api"
import { FOLDERS, SYSTEM_LABELS } from "@/lib/folders"
import { useUI } from "@/stores/ui"

export function CommandPalette() {
  const {
    paletteOpen,
    setPalette,
    setFolder,
    setAccount,
    setThemePref,
    density,
    setDensity,
    sidebarCollapsed,
    setSidebarCollapsed,
    unreadOnly,
    setUnreadOnly,
    alwaysLoadImages,
    setAlwaysLoadImages,
    openCompose,
    openReply,
    selectedId,
    setRightPanel,
    setShortcutsOpen,
    setLabelPickerOpen,
  } = useUI()
  const accounts = useAccounts()
  const labelsQuery = useLabels()
  const current = useThread(selectedId).data
  const modifyThreads = useModifyThreads()
  const labels = (labelsQuery.data ?? []).filter((l) => l.type === "user" && !SYSTEM_LABELS.has(l.id))
  const run = (fn: () => void) => () => {
    setPalette(false)
    fn()
  }
  const starred = current?.label_ids.includes("STARRED") ?? false

  return (
    <CommandDialog open={paletteOpen} onOpenChange={setPalette}>
      <CommandInput placeholder="Type a command, action, or mailbox…" />
      <CommandList>
        <CommandEmpty>No results found.</CommandEmpty>

        {current && (
          <CommandGroup heading="Current conversation">
            <CommandItem onSelect={run(() => openReply({ threadId: current.id, mode: "reply" }))}>
              <Reply /> Reply <CommandShortcut>R</CommandShortcut>
            </CommandItem>
            <CommandItem onSelect={run(() => openReply({ threadId: current.id, mode: "reply_all" }))}>
              <ReplyAll /> Reply all <CommandShortcut>A</CommandShortcut>
            </CommandItem>
            <CommandItem onSelect={run(() => openReply({ threadId: current.id, mode: "forward" }))}>
              <Forward /> Forward <CommandShortcut>F</CommandShortcut>
            </CommandItem>
            <CommandItem
              onSelect={run(() =>
                modifyThreads({ threadIds: [current.id], remove: ["INBOX"], toastMessage: "Conversation archived" }),
              )}
            >
              <Archive /> Archive <CommandShortcut>E</CommandShortcut>
            </CommandItem>
            <CommandItem
              onSelect={run(() =>
                modifyThreads(
                  starred
                    ? { threadIds: [current.id], remove: ["STARRED"] }
                    : { threadIds: [current.id], add: ["STARRED"] },
                ),
              )}
            >
              <Star /> {starred ? "Unstar" : "Star"} <CommandShortcut>S</CommandShortcut>
            </CommandItem>
            <CommandItem
              onSelect={run(() =>
                modifyThreads({ threadIds: [current.id], add: ["UNREAD"], toastMessage: "Marked as unread" }),
              )}
            >
              <Mail /> Mark as unread <CommandShortcut>U</CommandShortcut>
            </CommandItem>
            <CommandItem onSelect={run(() => setLabelPickerOpen(true))}>
              <Tag /> Manage labels <CommandShortcut>L</CommandShortcut>
            </CommandItem>
            <CommandItem
              onSelect={run(() =>
                modifyThreads({
                  threadIds: [current.id],
                  add: ["TRASH"],
                  remove: ["INBOX"],
                  toastMessage: "Moved to trash",
                }),
              )}
            >
              <Trash2 /> Move to trash <CommandShortcut>#</CommandShortcut>
            </CommandItem>
          </CommandGroup>
        )}

        <CommandGroup heading="Actions">
          <CommandItem onSelect={run(() => openCompose())}>
            <PenSquare /> Compose new message <CommandShortcut>C</CommandShortcut>
          </CommandItem>
          <CommandItem onSelect={run(() => setTimeout(() => document.getElementById(searchInputId)?.focus(), 50))}>
            <Search /> Search mail <CommandShortcut>/</CommandShortcut>
          </CommandItem>
          <CommandItem onSelect={run(() => setRightPanel("calendar"))}>
            <CalendarDays /> Open Calendar
          </CommandItem>
          <CommandItem onSelect={run(() => setRightPanel("contacts"))}>
            <Users /> Open Contacts
          </CommandItem>
          <CommandItem onSelect={run(() => setShortcutsOpen(true))}>
            <Keyboard /> Keyboard shortcuts <CommandShortcut>?</CommandShortcut>
          </CommandItem>
        </CommandGroup>

        <CommandSeparator />

        <CommandGroup heading="Go to">
          {FOLDERS.map((f) => (
            <CommandItem key={f.id} onSelect={run(() => setFolder(f.id))}>
              <f.icon /> {f.name}
            </CommandItem>
          ))}
          {labels.map((l) => (
            <CommandItem key={l.id} onSelect={run(() => setFolder(`label:${l.id}`))}>
              <Tag /> {l.name}
            </CommandItem>
          ))}
        </CommandGroup>

        {(accounts.data?.length ?? 0) > 1 && (
          <>
            <CommandSeparator />
            <CommandGroup heading="Switch account">
              <CommandItem onSelect={run(() => setAccount(ALL_ACCOUNTS))}>
                <Layers /> All inboxes
              </CommandItem>
              {accounts.data?.map((a) => (
                <CommandItem key={a.email} onSelect={run(() => setAccount(a.email))}>
                  <Mail /> {a.email}
                </CommandItem>
              ))}
            </CommandGroup>
          </>
        )}

        <CommandSeparator />

        <CommandGroup heading="Appearance & layout">
          <CommandItem onSelect={run(() => setUnreadOnly(!unreadOnly))}>
            <Mail /> {unreadOnly ? "Show all conversations" : "Filter unread only"}
          </CommandItem>
          <CommandItem onSelect={run(() => setAlwaysLoadImages(!alwaysLoadImages))}>
            {alwaysLoadImages ? <ImageOff /> : <Image />}
            {alwaysLoadImages ? "Block remote images" : "Load remote images by default"}
          </CommandItem>
          <CommandItem onSelect={run(() => setDensity(density === "compact" ? "comfortable" : "compact"))}>
            <Rows3 /> Switch to {density === "compact" ? "comfortable" : "compact"} density
          </CommandItem>
          <CommandItem onSelect={run(() => setSidebarCollapsed(!sidebarCollapsed))}>
            <PanelLeft /> {sidebarCollapsed ? "Expand sidebar" : "Collapse sidebar"}
          </CommandItem>
          <CommandItem onSelect={run(() => setThemePref("light"))}>
            <Sun /> Theme: Light
          </CommandItem>
          <CommandItem onSelect={run(() => setThemePref("dark"))}>
            <Moon /> Theme: Dark
          </CommandItem>
          <CommandItem onSelect={run(() => setThemePref("system"))}>
            <Monitor /> Theme: System
          </CommandItem>
        </CommandGroup>
      </CommandList>
    </CommandDialog>
  )
}
