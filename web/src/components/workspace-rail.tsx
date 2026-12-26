import { CalendarDays, Users } from "lucide-react"
import { lazy, Suspense } from "react"
import { Sheet, SheetContent, SheetDescription, SheetTitle } from "@/components/ui/sheet"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { cn } from "@/lib/utils"
import { useUI } from "@/stores/ui"

const CalendarPanel = lazy(() => import("@/components/calendar-panel").then(({ CalendarPanel }) => ({ default: CalendarPanel })))
const ContactsPanel = lazy(() => import("@/components/contacts-panel").then(({ ContactsPanel }) => ({ default: ContactsPanel })))

export function WorkspaceRail() {
  const rightPanel = useUI((s) => s.rightPanel)
  const setRightPanel = useUI((s) => s.setRightPanel)

  const toggle = (p: "calendar" | "contacts") => {
    setRightPanel(rightPanel === p ? null : p)
  }

  return (
    <Suspense fallback={null}>
      {/* Narrow / split-screen sheet overlay */}
      <div className="lg:hidden">
        <Sheet open={rightPanel !== null} onOpenChange={(open) => !open && setRightPanel(null)}>
          <SheetContent side="right" className="w-full max-w-sm border-l bg-card p-0">
            <SheetTitle className="sr-only">
              {rightPanel === "calendar" ? "Calendar" : "Contacts"}
            </SheetTitle>
            <SheetDescription className="sr-only">
              {rightPanel === "calendar"
                ? "View and manage synced Calendar events"
                : "Browse and manage synced Contacts"}
            </SheetDescription>
            {rightPanel === "calendar" && <CalendarPanel onClose={() => setRightPanel(null)} />}
            {rightPanel === "contacts" && <ContactsPanel onClose={() => setRightPanel(null)} />}
          </SheetContent>
        </Sheet>
      </div>

      {/* Desktop docked panel + right icon rail */}
      <div className="hidden shrink-0 lg:flex">
        {rightPanel === "calendar" && (
          <div className="mb-3 overflow-hidden rounded-2xl border shadow-xs">
            <CalendarPanel onClose={() => setRightPanel(null)} />
          </div>
        )}
        {rightPanel === "contacts" && (
          <div className="mb-3 overflow-hidden rounded-2xl border shadow-xs">
            <ContactsPanel onClose={() => setRightPanel(null)} />
          </div>
        )}

        <nav
          aria-label="Workspace tools"
          className="flex w-12 shrink-0 flex-col items-center gap-2 pt-1"
        >
          <Tooltip>
            <TooltipTrigger asChild>
              <button
                type="button"
                aria-label="Calendar"
                aria-pressed={rightPanel === "calendar"}
                onClick={() => toggle("calendar")}
                className={cn(
                  "flex size-9 items-center justify-center rounded-full border transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring",
                  rightPanel === "calendar"
                    ? "border-primary/40 bg-nav-active text-[#1a73e8] dark:text-[#8ab4f8]"
                    : "border-transparent text-[#1a73e8] hover:border-border hover:bg-accent dark:text-[#8ab4f8]",
                )}
              >
                <CalendarDays className="size-[18px]" />
              </button>
            </TooltipTrigger>
            <TooltipContent side="left">Calendar</TooltipContent>
          </Tooltip>

          <Tooltip>
            <TooltipTrigger asChild>
              <button
                type="button"
                aria-label="Contacts"
                aria-pressed={rightPanel === "contacts"}
                onClick={() => toggle("contacts")}
                className={cn(
                  "flex size-9 items-center justify-center rounded-full border transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring",
                  rightPanel === "contacts"
                    ? "border-primary/40 bg-nav-active text-[#0b57d0] dark:text-[#7fcfff]"
                    : "border-transparent text-[#0b57d0] hover:border-border hover:bg-accent dark:text-[#7fcfff]",
                )}
              >
                <Users className="size-[18px]" />
              </button>
            </TooltipTrigger>
            <TooltipContent side="left">Contacts</TooltipContent>
          </Tooltip>
        </nav>
      </div>
    </Suspense>
  )
}
