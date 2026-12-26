import {
  addMonths,
  eachDayOfInterval,
  endOfMonth,
  endOfWeek,
  format,
  isSameDay,
  isSameMonth,
  isToday,
  isTomorrow,
  parseISO,
  startOfMonth,
  startOfWeek,
  subMonths,
} from "date-fns"
import {
  CalendarDays,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ExternalLink,
  Loader2,
  MapPin,
  Plus,
  RefreshCw,
  Trash2,
  Video,
  X,
} from "lucide-react"
import { useMemo, useState } from "react"
import { ConfirmDialog } from "@/components/confirm-dialog"
import { GoogleGLogo, isZohoProvider, ZohoLogo } from "@/components/google-brand"
import { IconAction } from "@/components/icon-action"
import { RecipientInput } from "@/components/recipient-input"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import {
  useAccounts,
  useCalendarEvents,
  useCreateCalendarEvent,
  useDeleteCalendarEvent,
  useSyncCalendar,
} from "@/hooks/queries"
import { ALL_ACCOUNTS, type CalendarEvent } from "@/lib/api"
import { cn } from "@/lib/utils"
import { useUI } from "@/stores/ui"

function dayHeading(raw?: string): string {
  if (!raw) return "Upcoming"
  const d = parseISO(raw)
  if (Number.isNaN(d.getTime())) return "Upcoming"
  if (isToday(d)) return `Today · ${format(d, "MMM d")}`
  if (isTomorrow(d)) return `Tomorrow · ${format(d, "MMM d")}`
  return format(d, "EEE, MMM d")
}

function eventTimeLabel(ev: CalendarEvent): string {
  if (ev.all_day) return "All day"
  if (!ev.start) return ""
  const s = parseISO(ev.start)
  if (Number.isNaN(s.getTime())) return ""
  const e = ev.end ? parseISO(ev.end) : null
  if (e && !Number.isNaN(e.getTime())) {
    return `${format(s, "h:mm a")} – ${format(e, "h:mm a")}`
  }
  return format(s, "h:mm a")
}

const WEEKDAYS = ["Su", "Mo", "Tu", "We", "Th", "Fr", "Sa"]

export function CalendarPanel({ onClose }: { onClose: () => void }) {
  const activeAccount = useUI((s) => s.account)
  const accounts = useAccounts()
  const allAccounts = useMemo(() => accounts.data ?? [], [accounts.data])
  const defaultScope =
    activeAccount && allAccounts.some((a) => a.email === activeAccount) ? activeAccount : ALL_ACCOUNTS
  const [scope, setScope] = useState(defaultScope)
  const [creating, setCreating] = useState(false)
  const [pendingDelete, setPendingDelete] = useState<CalendarEvent | null>(null)
  const [monthCursor, setMonthCursor] = useState(() => startOfMonth(new Date()))
  const [selectedDay, setSelectedDay] = useState<Date | null>(null)

  const today = format(new Date(), "yyyy-MM-dd")
  const [summary, setSummary] = useState("")
  const [date, setDate] = useState(today)
  const [startTime, setStartTime] = useState("10:00")
  const [endTime, setEndTime] = useState("11:00")
  const [allDay, setAllDay] = useState(false)
  const [location, setLocation] = useState("")
  const [attendeesRaw, setAttendeesRaw] = useState("")
  const [targetEmail, setTargetEmail] = useState(allAccounts[0]?.email ?? "")

  const events = useCalendarEvents(allAccounts.length > 0 ? scope : "")
  const sync = useSyncCalendar()
  const createEvent = useCreateCalendarEvent()
  const deleteEvent = useDeleteCalendarEvent()

  const eventDays = useMemo(() => {
    const set = new Set<string>()
    for (const ev of events.data ?? []) {
      if (!ev.start) continue
      const d = parseISO(ev.start)
      if (!Number.isNaN(d.getTime())) set.add(format(d, "yyyy-MM-dd"))
    }
    return set
  }, [events.data])

  const monthDays = useMemo(() => {
    const start = startOfWeek(startOfMonth(monthCursor))
    const end = endOfWeek(endOfMonth(monthCursor))
    return eachDayOfInterval({ start, end })
  }, [monthCursor])

  const visibleEvents = useMemo(() => {
    const list = events.data ?? []
    if (!selectedDay) return list
    return list.filter((ev) => {
      if (!ev.start) return false
      const d = parseISO(ev.start)
      return !Number.isNaN(d.getTime()) && isSameDay(d, selectedDay)
    })
  }, [events.data, selectedDay])

  const grouped = useMemo(() => {
    const map = new Map<string, CalendarEvent[]>()
    for (const ev of visibleEvents) {
      const key = dayHeading(ev.start)
      const list = map.get(key) ?? []
      list.push(ev)
      map.set(key, list)
    }
    return Array.from(map.entries())
  }, [visibleEvents])

  const targetAcct = allAccounts.find((a) => a.email === targetEmail) ?? allAccounts[0]

  const submitCreate = () => {
    const target = targetEmail || allAccounts[0]?.email
    if (!target || !summary.trim() || createEvent.isPending) return
    const attendees = attendeesRaw
      .split(",")
      .map((s) => s.trim())
      .filter((s) => s.includes("@"))

    const startISO = allDay ? date : new Date(`${date}T${startTime}:00`).toISOString()
    const endISO = allDay ? "" : new Date(`${date}T${endTime}:00`).toISOString()

    createEvent.mutate(
      {
        email: target,
        payload: {
          summary: summary.trim(),
          location: location.trim() || undefined,
          start: startISO,
          end: endISO || undefined,
          all_day: allDay,
          attendees: attendees.length > 0 ? attendees : undefined,
        },
      },
      {
        onSuccess: () => {
          setCreating(false)
          setSummary("")
          setLocation("")
          setAttendeesRaw("")
        },
      },
    )
  }

  return (
    <aside className="flex h-full w-full shrink-0 flex-col border-l bg-card lg:w-80 xl:w-96" aria-label="Calendar">
      <header className="flex h-12 shrink-0 items-center gap-1.5 border-b px-3">
        <CalendarDays className="size-4 text-primary" />
        <h2 className="text-sm font-semibold text-foreground">Calendar</h2>
        <div className="ml-auto flex items-center gap-0.5">
          {allAccounts.length > 0 && (
            <>
              <IconAction
                icon={Plus}
                label="New event"
                className="size-7 rounded-full"
                onClick={() => {
                  setTargetEmail(scope !== ALL_ACCOUNTS ? scope : (allAccounts[0]?.email ?? ""))
                  if (selectedDay) setDate(format(selectedDay, "yyyy-MM-dd"))
                  setCreating((v) => !v)
                }}
              />
              <IconAction
                icon={RefreshCw}
                label="Sync calendar"
                className="size-7 rounded-full"
                iconClassName={sync.isPending || events.isFetching ? "animate-spin" : ""}
                onClick={() => sync.mutate(scope)}
              />
            </>
          )}
          <IconAction icon={X} label="Close calendar" className="size-7 rounded-full" onClick={onClose} />
        </div>
      </header>

      {allAccounts.length > 1 && (
        <div className="border-b px-3 py-2">
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <button
                type="button"
                aria-label="Filter calendar account"
                className="flex h-8 w-full items-center gap-2 rounded-lg border border-border bg-background px-2.5 text-left text-xs text-foreground outline-none hover:bg-accent/60"
              >
                <span className="flex-1 truncate">
                  {scope === ALL_ACCOUNTS ? `All calendars (${allAccounts.length})` : scope}
                </span>
                <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" />
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-72">
              <DropdownMenuItem onSelect={() => setScope(ALL_ACCOUNTS)}>
                <span className="flex-1">All calendars ({allAccounts.length})</span>
                {scope === ALL_ACCOUNTS && <Check className="size-4 text-primary" />}
              </DropdownMenuItem>
              {allAccounts.map((a) => (
                <DropdownMenuItem key={a.email} onSelect={() => setScope(a.email)}>
                  {isZohoProvider(a.provider) ? (
                    <ZohoLogo className="h-3 w-6 shrink-0" />
                  ) : (
                    <GoogleGLogo className="size-3.5 shrink-0" />
                  )}
                  <span className="flex-1 truncate">{a.email}</span>
                  {scope === a.email && <Check className="size-4 text-primary" />}
                </DropdownMenuItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      )}

      {/* Compact interactive mini-month grid */}
      <div className="border-b px-3 py-2.5">
        <div className="mb-1.5 flex items-center gap-1">
          <span className="text-xs font-semibold text-foreground">{format(monthCursor, "MMMM yyyy")}</span>
          <div className="ml-auto flex items-center gap-0.5">
            <button
              type="button"
              onClick={() => {
                setMonthCursor(startOfMonth(new Date()))
                setSelectedDay(null)
              }}
              className="rounded-md px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground hover:bg-accent hover:text-foreground"
            >
              Today
            </button>
            <button
              type="button"
              aria-label="Previous month"
              onClick={() => setMonthCursor((m) => subMonths(m, 1))}
              className="rounded-full p-1 text-muted-foreground hover:bg-accent hover:text-foreground"
            >
              <ChevronLeft className="size-3.5" />
            </button>
            <button
              type="button"
              aria-label="Next month"
              onClick={() => setMonthCursor((m) => addMonths(m, 1))}
              className="rounded-full p-1 text-muted-foreground hover:bg-accent hover:text-foreground"
            >
              <ChevronRight className="size-3.5" />
            </button>
          </div>
        </div>
        <div className="grid grid-cols-7 text-center text-[10px] font-medium text-muted-foreground">
          {WEEKDAYS.map((d) => (
            <span key={d} className="py-0.5">
              {d}
            </span>
          ))}
        </div>
        <div className="grid grid-cols-7 gap-y-0.5 text-center">
          {monthDays.map((d) => {
            const key = format(d, "yyyy-MM-dd")
            const hasEv = eventDays.has(key)
            const inMonth = isSameMonth(d, monthCursor)
            const todayFlag = isToday(d)
            const active = selectedDay ? isSameDay(d, selectedDay) : false
            return (
              <button
                key={key}
                type="button"
                onClick={() => setSelectedDay((cur) => (cur && isSameDay(cur, d) ? null : d))}
                className={cn(
                  "relative mx-auto flex size-7 flex-col items-center justify-center rounded-full text-[11px] tabular-nums transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring",
                  !inMonth && "text-muted-foreground/40",
                  inMonth && !active && !todayFlag && "text-foreground hover:bg-accent",
                  todayFlag && !active && "font-bold text-primary ring-1 ring-primary/40",
                  active && "bg-primary font-semibold text-primary-foreground",
                )}
              >
                <span>{format(d, "d")}</span>
                {hasEv && (
                  <span
                    className={cn(
                      "absolute bottom-0.5 size-1 rounded-full",
                      active ? "bg-primary-foreground" : "bg-primary",
                    )}
                  />
                )}
              </button>
            )
          })}
        </div>
      </div>

      {creating && allAccounts.length > 0 && (
        <div className="space-y-2 border-b bg-muted/25 p-3">
          <Input
            value={summary}
            onChange={(e) => setSummary(e.target.value)}
            placeholder="Event title"
            className="h-8 text-xs"
            autoFocus
          />
          {allAccounts.length > 1 && (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <button
                  type="button"
                  className="flex h-8 w-full items-center gap-2 rounded-md border border-border bg-background px-2.5 text-left text-xs text-foreground outline-none hover:bg-accent/60"
                >
                  {targetAcct && isZohoProvider(targetAcct.provider) ? (
                    <ZohoLogo className="h-2.5 w-5 shrink-0" />
                  ) : (
                    <GoogleGLogo className="size-3 shrink-0" />
                  )}
                  <span className="flex-1 truncate">{targetAcct?.email}</span>
                  <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" />
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="start" className="w-72">
                {allAccounts.map((a) => (
                  <DropdownMenuItem key={a.email} onSelect={() => setTargetEmail(a.email)}>
                    {isZohoProvider(a.provider) ? (
                      <ZohoLogo className="h-2.5 w-5 shrink-0" />
                    ) : (
                      <GoogleGLogo className="size-3 shrink-0" />
                    )}
                    <span className="flex-1 truncate">{a.email}</span>
                    {targetAcct?.email === a.email && <Check className="size-4 text-primary" />}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          )}
          <div className="flex items-center gap-2">
            <Input type="date" value={date} onChange={(e) => setDate(e.target.value)} className="h-8 flex-1 text-xs" />
            <label className="flex shrink-0 items-center gap-1 text-[11px] text-muted-foreground">
              <input
                type="checkbox"
                checked={allDay}
                onChange={(e) => setAllDay(e.target.checked)}
                className="accent-primary"
              />
              All day
            </label>
          </div>
          {!allDay && (
            <div className="flex items-center gap-2">
              <Input
                type="time"
                value={startTime}
                onChange={(e) => setStartTime(e.target.value)}
                className="h-8 flex-1 text-xs"
              />
              <span className="text-xs text-muted-foreground">–</span>
              <Input
                type="time"
                value={endTime}
                onChange={(e) => setEndTime(e.target.value)}
                className="h-8 flex-1 text-xs"
              />
            </div>
          )}
          <Input
            value={location}
            onChange={(e) => setLocation(e.target.value)}
            placeholder="Location (optional)"
            className="h-8 text-xs"
          />
          <div className="rounded-md border border-border bg-background px-2">
            <RecipientInput
              value={attendeesRaw}
              onChange={setAttendeesRaw}
              placeholder="Guests (optional)"
              ariaLabel="Event guests"
              className="min-h-8 py-0.5 text-xs"
            />
          </div>
          <div className="flex justify-end gap-1.5 pt-1">
            <Button variant="ghost" size="sm" className="h-7 rounded-full text-xs" onClick={() => setCreating(false)}>
              Cancel
            </Button>
            <Button
              size="sm"
              className="h-7 rounded-full px-3.5 text-xs"
              disabled={!summary.trim() || createEvent.isPending}
              onClick={submitCreate}
            >
              {createEvent.isPending && <Loader2 className="size-3 animate-spin" />}
              Save
            </Button>
          </div>
        </div>
      )}

      <div className="min-h-0 flex-1 overflow-y-auto p-3">
        {selectedDay && (
          <div className="mb-2 flex items-center justify-between px-1">
            <span className="text-[11px] font-medium text-primary">{format(selectedDay, "EEE, MMM d")}</span>
            <button
              type="button"
              onClick={() => setSelectedDay(null)}
              className="text-[11px] text-muted-foreground hover:text-foreground"
            >
              Show all
            </button>
          </div>
        )}

        {allAccounts.length === 0 ? (
          <div className="p-6 text-center text-xs text-muted-foreground">
            Connect a Google or Zoho account to sync Calendar.
          </div>
        ) : events.isLoading ? (
          <div className="space-y-3">
            {Array.from({ length: 5 }, (_, i) => (
              <Skeleton key={i} className="h-16 w-full rounded-xl" />
            ))}
          </div>
        ) : grouped.length === 0 ? (
          <div className="p-6 text-center text-xs text-muted-foreground">
            {selectedDay ? "No events on this day." : "No upcoming events in the next 60 days."}
          </div>
        ) : (
          <div className="space-y-4">
            {grouped.map(([heading, items]) => (
              <div key={heading} className="space-y-2">
                <p className="px-1 text-[11px] font-semibold tracking-wide text-muted-foreground uppercase">
                  {heading}
                </p>
                {items.map((ev) => (
                  <div
                    key={`${ev.account ?? ""}:${ev.id}`}
                    className="group rounded-xl border border-border/70 bg-background/60 p-3 transition-colors hover:bg-accent/45"
                  >
                    <div className="flex items-start gap-2">
                      <div className="min-w-0 flex-1">
                        <p className="truncate text-[13px] font-medium text-foreground">
                          {ev.summary || "(no title)"}
                        </p>
                        <p className="mt-0.5 text-[11px] text-muted-foreground tabular-nums">
                          {eventTimeLabel(ev)}
                          {scope === ALL_ACCOUNTS && ev.account ? ` · ${ev.account.split("@")[0]}` : ""}
                        </p>
                      </div>
                      <div className="flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity group-hover:opacity-100">
                        {ev.html_link && (
                          <a
                            href={ev.html_link}
                            target="_blank"
                            rel="noopener noreferrer"
                            aria-label="Open event"
                            className="rounded-full p-1 text-muted-foreground hover:bg-accent hover:text-foreground"
                          >
                            <ExternalLink className="size-3.5" />
                          </a>
                        )}
                        {ev.account && (
                          <button
                            type="button"
                            aria-label="Delete event"
                            onClick={() => setPendingDelete(ev)}
                            className="rounded-full p-1 text-muted-foreground hover:bg-accent hover:text-destructive"
                          >
                            <Trash2 className="size-3.5" />
                          </button>
                        )}
                      </div>
                    </div>
                    {ev.location && (
                      <p className="mt-1.5 flex items-center gap-1 truncate text-[11px] text-muted-foreground">
                        <MapPin className="size-3 shrink-0" />
                        <span className="truncate">{ev.location}</span>
                      </p>
                    )}
                    {ev.hangout_link && (
                      <a
                        href={ev.hangout_link}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="mt-1.5 inline-flex items-center gap-1 text-[11px] font-medium text-primary hover:underline"
                      >
                        <Video className="size-3" />
                        Join video call
                      </a>
                    )}
                  </div>
                ))}
              </div>
            ))}
          </div>
        )}
      </div>

      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(o) => !o && setPendingDelete(null)}
        title="Delete event?"
        description={`"${pendingDelete?.summary || "This event"}" will be permanently removed from your calendar.`}
        confirmLabel="Delete"
        destructive
        onConfirm={() => {
          if (pendingDelete?.account) {
            deleteEvent.mutate({ email: pendingDelete.account, eventId: pendingDelete.id })
          }
          setPendingDelete(null)
        }}
      />
    </aside>
  )
}
