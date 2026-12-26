import { Keyboard } from "lucide-react"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { useUI } from "@/stores/ui"

const GROUPS: { title: string; items: { keys: string[]; desc: string }[] }[] = [
  {
    title: "Navigation",
    items: [
      { keys: ["J", "↓"], desc: "Next conversation" },
      { keys: ["K", "↑"], desc: "Previous conversation" },
      { keys: ["Esc"], desc: "Close reply or deselect" },
      { keys: ["/"], desc: "Focus search" },
      { keys: ["⌘K"], desc: "Command palette" },
      { keys: ["?"], desc: "Show keyboard shortcuts" },
    ],
  },
  {
    title: "Actions",
    items: [
      { keys: ["E"], desc: "Archive" },
      { keys: ["#"], desc: "Move to trash" },
      { keys: ["!"], desc: "Report spam" },
      { keys: ["U"], desc: "Mark as unread" },
      { keys: ["S"], desc: "Star / unstar" },
      { keys: ["L"], desc: "Manage labels" },
    ],
  },
  {
    title: "Conversation",
    items: [
      { keys: ["R"], desc: "Reply" },
      { keys: ["A"], desc: "Reply all" },
      { keys: ["F"], desc: "Forward" },
    ],
  },
  {
    title: "Compose",
    items: [
      { keys: ["C"], desc: "New message" },
      { keys: ["⌘↵"], desc: "Send message" },
      { keys: ["⌘J"], desc: "Write with AI" },
      { keys: ["⌘B / I / U"], desc: "Bold / italic / underline" },
    ],
  },
]

export function ShortcutsDialog() {
  const open = useUI((s) => s.shortcutsOpen)
  const setOpen = useUI((s) => s.setShortcutsOpen)

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Keyboard className="size-4 text-primary" />
            Keyboard shortcuts
          </DialogTitle>
          <DialogDescription>Navigate and triage faster without leaving the keyboard.</DialogDescription>
        </DialogHeader>
        <div className="grid gap-4 pt-1 sm:grid-cols-2">
          {GROUPS.map((g) => (
            <div key={g.title} className="space-y-2">
              <p className="text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">{g.title}</p>
              <div className="space-y-1.5">
                {g.items.map((item) => (
                  <div key={item.desc} className="flex items-center justify-between gap-2 text-xs">
                    <span className="text-foreground/85">{item.desc}</span>
                    <div className="flex shrink-0 items-center gap-1">
                      {item.keys.map((k) => (
                        <kbd
                          key={k}
                          className="rounded border border-border bg-muted px-1.5 py-0.5 font-mono text-[10px] font-medium text-foreground/85"
                        >
                          {k}
                        </kbd>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          ))}
        </div>
      </DialogContent>
    </Dialog>
  )
}
