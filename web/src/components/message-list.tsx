import { useVirtualizer } from "@tanstack/react-virtual"
import {
  Archive,
  Inbox,
  Loader2,
  Mail,
  MailOpen,
  OctagonAlert,
  RefreshCw,
  Rows3,
  Star,
  Trash2,
  X,
} from "lucide-react"
import { useEffect, useRef } from "react"
import { GoogleGLogo, isZohoProvider, ZohoLogo } from "@/components/google-brand"
import { IconAction } from "@/components/icon-action"
import { SenderAvatar } from "@/components/sender-avatar"
import { Checkbox } from "@/components/ui/checkbox"
import { Skeleton } from "@/components/ui/skeleton"
import {
  folderLabel,
  useFlatThreads,
  useLabels,
  useModifyThreads,
  usePrefetchThread,
  useSync,
} from "@/hooks/queries"
import { ALL_ACCOUNTS, type ThreadSummary } from "@/lib/api"
import { folderById } from "@/lib/folders"
import { listDate, parseAddress, parseAddressList } from "@/lib/format"
import { cn } from "@/lib/utils"
import { type Density, useUI } from "@/stores/ui"

const HOVER_PREFETCH_DELAY_MS = 150

function formatParticipants(
  t: ThreadSummary,
  account: string,
  isSent: boolean,
): { display: string; avatarName: string; avatarEmail: string } {
  const meLower = account.toLowerCase()
  const rawList = isSent && t.message_count === 1 ? parseAddressList(t.to) : t.participants.map(parseAddress)
  if (rawList.length === 0) {
    return { display: "(unknown)", avatarName: "?", avatarEmail: "" }
  }

  const names: string[] = []
  for (const p of rawList) {
    const label = p.email.toLowerCase() === meLower ? "me" : p.name
    if (!names.includes(label)) names.push(label)
  }

  const primary = rawList.find((p) => p.email.toLowerCase() !== meLower) ?? rawList[0]

  const display =
    isSent && t.message_count === 1
      ? `To: ${names.join(", ")}`
      : names.length <= 2
        ? names.join(", ")
        : `${names[0]}, ${names[1]}, …`

  return { display, avatarName: primary.name, avatarEmail: primary.email }
}

function Row({
  t,
  account,
  isUnified,
  isSent,
  density,
}: {
  t: ThreadSummary
  account: string
  isUnified: boolean
  isSent: boolean
  density: Density
}) {
  const rowOwner = t.account || account
  const selected = useUI((s) => s.selectedId === t.id && (!isUnified || s.selectedAccount === rowOwner))
  const checked = useUI((s) => s.checked.includes(t.id))
  const select = useUI((s) => s.select)
  const toggleChecked = useUI((s) => s.toggleChecked)
  const modifyThreads = useModifyThreads()
  const prefetch = usePrefetchThread()
  const hoverTimer = useRef<number | null>(null)

  useEffect(() => {
    return () => {
      if (hoverTimer.current !== null) window.clearTimeout(hoverTimer.current)
    }
  }, [])

  const unread = t.has_unread
  const starred = t.has_starred
  const compact = density === "compact"
  const { display, avatarName, avatarEmail } = formatParticipants(t, rowOwner, isSent)

  return (
    <div
      role="option"
      aria-selected={selected}
      data-id={t.id}
      onMouseEnter={() => {
        if (hoverTimer.current !== null) window.clearTimeout(hoverTimer.current)
        hoverTimer.current = window.setTimeout(() => {
          hoverTimer.current = null
          prefetch(t.id, rowOwner)
        }, HOVER_PREFETCH_DELAY_MS)
      }}
      onMouseLeave={() => {
        if (hoverTimer.current !== null) {
          window.clearTimeout(hoverTimer.current)
          hoverTimer.current = null
        }
      }}
      onClick={() => select(t.id, rowOwner)}
      className={cn(
        "group relative flex cursor-pointer border-b border-border/70 px-4 transition-colors",
        compact ? "items-center gap-2.5 py-2" : "gap-3 py-3",
        "hover:bg-accent/55",
        (selected || checked) && "bg-selected hover:bg-selected",
        selected && "ring-1 ring-inset ring-primary/30",
      )}
    >
      {(unread || selected) && (
        <span
          className={cn(
            "absolute top-2 bottom-2 left-0 w-[3px] rounded-r-full",
            selected ? "bg-primary" : "bg-primary/80",
          )}
        />
      )}

      <div
        className={cn("relative shrink-0", compact ? "size-7" : "mt-0.5 size-9")}
        onClick={(e) => e.stopPropagation()}
      >
        <SenderAvatar
          name={avatarName}
          email={avatarEmail}
          className={cn(
            "absolute inset-0 transition-opacity",
            compact && "size-7 text-[10px]",
            checked ? "opacity-0" : "group-hover:opacity-0",
          )}
        />
        <div
          className={cn(
            "absolute inset-0 flex items-center justify-center opacity-0 transition-opacity group-hover:opacity-100",
            checked && "opacity-100",
          )}
        >
          <Checkbox checked={checked} onCheckedChange={() => toggleChecked(t.id)} aria-label="Select conversation" />
        </div>
      </div>

      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-1.5">
          {unread && <span className="size-1.5 shrink-0 rounded-full bg-primary" aria-hidden="true" />}
          <span
            className={cn(
              "truncate",
              compact ? "text-[13px]" : "text-[13.5px]",
              unread ? "font-semibold text-foreground" : "text-foreground/80",
            )}
          >
            {display}
          </span>
          {t.message_count > 1 && (
            <span className="shrink-0 text-[11px] font-medium text-muted-foreground tabular-nums">
              {t.message_count}
            </span>
          )}
          <span
            className={cn(
              "ml-auto shrink-0 text-[11px] tabular-nums transition-opacity group-hover:opacity-0",
              unread ? "font-semibold text-foreground" : "text-muted-foreground",
            )}
          >
            {listDate(t.internal_date)}
          </span>
        </div>

        <div
          className={cn(
            "truncate",
            compact ? "text-[12.5px]" : "mt-0.5 text-[13px]",
            unread ? "font-medium text-foreground" : "text-foreground/80",
          )}
        >
          {t.subject || "(no subject)"}
        </div>

        {!compact && (
          <>
            {isUnified && t.account && (
              <span className="mt-1 inline-flex items-center gap-1 rounded-full bg-secondary/80 px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground">
                {t.provider && isZohoProvider(t.provider) ? (
                  <ZohoLogo className="h-2 w-4" />
                ) : (
                  <GoogleGLogo className="size-2.5" />
                )}
                <span className="max-w-32 truncate">{t.account.split("@")[0]}</span>
              </span>
            )}
            <div className="mt-0.5 flex items-center gap-2">
              <p className="min-w-0 flex-1 truncate text-xs text-muted-foreground">{t.snippet}</p>
              <button
                type="button"
                aria-label={starred ? "Unstar" : "Star"}
                onClick={(e) => {
                  e.stopPropagation()
                  modifyThreads(
                    starred
                      ? { threadIds: [t.id], targetAccount: rowOwner, remove: ["STARRED"] }
                      : { threadIds: [t.id], targetAccount: rowOwner, add: ["STARRED"] },
                  )
                }}
                className={cn(
                  "shrink-0 rounded-full p-1 transition-all outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring",
                  starred ? "opacity-100" : "opacity-0 group-hover:opacity-100",
                )}
              >
                <Star
                  className={cn(
                    "size-3.5 transition-colors",
                    starred ? "fill-amber-400 text-amber-400" : "text-muted-foreground hover:text-foreground",
                  )}
                />
              </button>
            </div>
          </>
        )}
      </div>

      {/* Gradient-masked hover actions so they fade cleanly over text */}
      <div
        className={cn(
          "absolute top-0 right-0 bottom-0 hidden items-center pr-2.5 pl-10 group-hover:flex",
          selected || checked
            ? "bg-gradient-to-l from-selected via-selected/95 to-transparent"
            : "bg-gradient-to-l from-card via-card/95 to-transparent dark:from-accent dark:via-accent/95",
        )}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center gap-0.5 rounded-full border bg-card px-1 py-0.5 shadow-sm">
          <IconAction
            icon={Archive}
            label="Archive"
            className="size-7 rounded-full"
            onClick={() =>
              modifyThreads({
                threadIds: [t.id],
                targetAccount: rowOwner,
                remove: ["INBOX"],
                toastMessage: "Conversation archived",
              })
            }
          />
          <IconAction
            icon={Trash2}
            label="Delete"
            className="size-7 rounded-full"
            onClick={() =>
              modifyThreads({
                threadIds: [t.id],
                targetAccount: rowOwner,
                add: ["TRASH"],
                remove: ["INBOX"],
                toastMessage: "Moved to trash",
              })
            }
          />
          <IconAction
            icon={unread ? MailOpen : Mail}
            label={unread ? "Mark as read" : "Mark as unread"}
            className="size-7 rounded-full"
            onClick={() =>
              modifyThreads(
                unread
                  ? { threadIds: [t.id], targetAccount: rowOwner, remove: ["UNREAD"] }
                  : { threadIds: [t.id], targetAccount: rowOwner, add: ["UNREAD"] },
              )
            }
          />
        </div>
      </div>
    </div>
  )
}

export function MessageList({ className }: { className?: string }) {
  const {
    account,
    folder,
    query,
    setQuery,
    unreadOnly,
    setUnreadOnly,
    checked,
    setChecked,
    density,
    setDensity,
    selectedId,
  } = useUI()
  const { data, threads, isLoading, isFetching, isFetchingNextPage, hasNextPage, fetchNextPage, refetch, error } =
    useFlatThreads()
  const labels = useLabels()
  const modifyThreads = useModifyThreads()
  const sync = useSync()
  const listRef = useRef<HTMLDivElement>(null)
  const lastPageTokenRef = useRef<string | null>(null)

  useEffect(() => {
    lastPageTokenRef.current = null
  }, [account, folder, query, unreadOnly])

  const label = folderLabel(folder)
  const isSent = label === "SENT" || label === "DRAFT"
  const customLabelName = folder.startsWith("label:")
    ? (labels.data?.find((l) => l.id === label)?.name ?? "Label")
    : undefined
  const title = query ? "Search results" : (customLabelName ?? folderById(folder).name)

  const activeLabelInfo = !query && label ? labels.data?.find((l) => l.id === label) : undefined
  const labelTotalCount = activeLabelInfo
    ? unreadOnly
      ? activeLabelInfo.messages_unread
      : activeLabelInfo.messages_total
    : undefined
  const estimateCount = data?.pages[0]?.result_size_estimate
  const totalCount =
    labelTotalCount !== undefined && labelTotalCount > 0
      ? labelTotalCount
      : estimateCount !== undefined && estimateCount > 0
        ? estimateCount
        : undefined
  const countText =
    threads.length > 0
      ? totalCount && totalCount > threads.length
        ? `${threads.length.toLocaleString()} of ${totalCount.toLocaleString()}`
        : threads.length.toLocaleString()
      : ""

  const isUnified = account === ALL_ACCOUNTS
  const estimatedRowSize = density === "compact" ? 54 : isUnified ? 106 : 86

  const rowVirtualizer = useVirtualizer({
    count: threads.length,
    getScrollElement: () => listRef.current,
    estimateSize: () => estimatedRowSize,
    overscan: 8,
  })

  // Keep keyboard-selected row visible even when virtualized off-screen.
  useEffect(() => {
    if (!selectedId) return
    const idx = threads.findIndex((t) => t.id === selectedId)
    if (idx !== -1) {
      rowVirtualizer.scrollToIndex(idx, { align: "auto" })
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedId])

  const lastToken = data?.pages[data.pages.length - 1]?.next_page_token || ""
  const autoFetchStalled = Boolean(
    hasNextPage && !isFetchingNextPage && lastToken && lastPageTokenRef.current === lastToken,
  )

  const virtualItems = rowVirtualizer.getVirtualItems()
  const lastVirtualIdx = virtualItems[virtualItems.length - 1]?.index ?? -1

  useEffect(() => {
    if (lastVirtualIdx < 0 || !hasNextPage || isFetchingNextPage) return
    if (lastVirtualIdx < threads.length - 6) return
    if (lastToken && lastPageTokenRef.current === lastToken) return
    lastPageTokenRef.current = lastToken
    void fetchNextPage()
  }, [lastVirtualIdx, threads.length, hasNextPage, isFetchingNextPage, fetchNextPage, lastToken])

  const allChecked = threads.length > 0 && checked.length === threads.length
  const bulk = checked.length > 0

  return (
    <section className={cn("flex h-full min-h-0 flex-col bg-card", className)} aria-label="Conversations">
      <header className="flex h-12 shrink-0 items-center gap-1.5 border-b px-3">
        <Checkbox
          checked={allChecked ? true : bulk ? "indeterminate" : false}
          onCheckedChange={() => setChecked(allChecked || bulk ? [] : threads.map((t) => t.id))}
          aria-label="Select all"
          className="mx-1.5"
        />

        {bulk ? (
          <>
            <span className="mr-1 text-xs font-semibold text-foreground tabular-nums">{checked.length} selected</span>
            <IconAction
              icon={Archive}
              label="Archive"
              className="size-8 rounded-full"
              onClick={() =>
                modifyThreads({ threadIds: checked, remove: ["INBOX"], toastMessage: `${checked.length} archived` })
              }
            />
            <IconAction
              icon={OctagonAlert}
              label="Report spam"
              className="size-8 rounded-full"
              onClick={() =>
                modifyThreads({
                  threadIds: checked,
                  add: ["SPAM"],
                  remove: ["INBOX"],
                  toastMessage: `${checked.length} marked as spam`,
                })
              }
            />
            <IconAction
              icon={Trash2}
              label="Delete"
              className="size-8 rounded-full"
              onClick={() =>
                modifyThreads({
                  threadIds: checked,
                  add: ["TRASH"],
                  remove: ["INBOX"],
                  toastMessage: `${checked.length} moved to trash`,
                })
              }
            />
            <IconAction
              icon={MailOpen}
              label="Mark as read"
              className="size-8 rounded-full"
              onClick={() => modifyThreads({ threadIds: checked, remove: ["UNREAD"] })}
            />
            <IconAction
              icon={Mail}
              label="Mark as unread"
              className="size-8 rounded-full"
              onClick={() => modifyThreads({ threadIds: checked, add: ["UNREAD"] })}
            />
            <IconAction
              icon={Star}
              label="Add star"
              className="size-8 rounded-full"
              onClick={() => modifyThreads({ threadIds: checked, add: ["STARRED"] })}
            />
          </>
        ) : (
          <>
            <h2 className="truncate text-sm font-semibold text-foreground">{title}</h2>
            {query ? (
              <button
                type="button"
                onClick={() => setQuery("")}
                className="inline-flex max-w-36 items-center gap-1 rounded-full bg-secondary px-2 py-0.5 text-[11px] font-medium text-foreground transition-colors hover:bg-accent"
              >
                <span className="truncate">{query}</span>
                <X className="size-3 shrink-0" />
              </button>
            ) : (
              countText && <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{countText}</span>
            )}

            <div className="ml-auto flex items-center gap-0.5">
              <button
                type="button"
                onClick={() => setUnreadOnly(!unreadOnly)}
                aria-pressed={unreadOnly}
                className={cn(
                  "h-7 rounded-full px-2.5 text-[11px] font-medium transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring",
                  unreadOnly
                    ? "bg-nav-active text-nav-active-foreground"
                    : "text-muted-foreground hover:bg-accent hover:text-foreground",
                )}
              >
                Unread
              </button>
              <IconAction
                icon={Rows3}
                label={density === "compact" ? "Comfortable density" : "Compact density"}
                className={cn("size-8 rounded-full", density === "compact" && "text-primary")}
                onClick={() => setDensity(density === "compact" ? "comfortable" : "compact")}
              />
              <IconAction
                icon={RefreshCw}
                label="Refresh"
                className="size-8 rounded-full"
                iconClassName={isFetching || sync.isPending ? "animate-spin" : ""}
                onClick={() => {
                  lastPageTokenRef.current = null
                  sync.mutate()
                }}
              />
            </div>
          </>
        )}
      </header>

      <div ref={listRef} role="listbox" aria-label={title} className="min-h-0 flex-1 overflow-y-auto">
        {isLoading ? (
          Array.from({ length: 9 }, (_, i) => (
            <div key={i} className="flex gap-3 border-b border-border/60 px-4 py-3.5">
              <Skeleton className="size-9 rounded-full" />
              <div className="flex-1 space-y-2">
                <Skeleton className="h-3.5 w-1/3" />
                <Skeleton className="h-3.5 w-2/3" />
                <Skeleton className="h-3 w-full" />
              </div>
            </div>
          ))
        ) : error ? (
          <Empty icon={Mail} title="Couldn’t load conversations" hint={error.message} action={() => void refetch()} />
        ) : threads.length === 0 ? (
          <Empty
            icon={Inbox}
            title={unreadOnly ? "All caught up" : query ? "No matching conversations" : "Nothing here"}
            hint={
              unreadOnly
                ? "No unread conversations in this view."
                : query
                  ? "Try a different search query or filter."
                  : "This mailbox is empty."
            }
            action={unreadOnly ? () => setUnreadOnly(false) : undefined}
            actionLabel={unreadOnly ? "Show all conversations" : undefined}
          />
        ) : (
          <div style={{ height: rowVirtualizer.getTotalSize(), position: "relative", width: "100%" }}>
            {virtualItems.map((vi) => {
              const t = threads[vi.index]
              return (
                <div
                  key={`${t.account ?? ""}:${t.id}`}
                  data-index={vi.index}
                  ref={rowVirtualizer.measureElement}
                  style={{
                    position: "absolute",
                    top: 0,
                    left: 0,
                    width: "100%",
                    transform: `translateY(${vi.start}px)`,
                  }}
                >
                  <Row
                    t={t}
                    account={account ?? ""}
                    isUnified={isUnified}
                    isSent={isSent}
                    density={density}
                  />
                </div>
              )
            })}
          </div>
        )}

        <div className="flex h-12 items-center justify-center">
          {isFetchingNextPage ? (
            <Loader2 className="size-4 animate-spin text-muted-foreground" />
          ) : (hasNextPage && autoFetchStalled) || (hasNextPage && threads.length > 0 && threads.length < 15) ? (
            <button
              type="button"
              onClick={() => {
                lastPageTokenRef.current = null
                void fetchNextPage()
              }}
              className="rounded-full border px-3 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
            >
              Load more
            </button>
          ) : null}
        </div>
      </div>
    </section>
  )
}

function Empty({
  icon: Icon,
  title,
  hint,
  action,
  actionLabel = "Try again",
}: {
  icon: typeof Inbox
  title: string
  hint: string
  action?: () => void
  actionLabel?: string
}) {
  return (
    <div className="flex h-full min-h-64 flex-col items-center justify-center gap-2.5 p-8 text-center">
      <div className="rounded-full bg-secondary p-3.5">
        <Icon className="size-5 text-muted-foreground" />
      </div>
      <p className="text-sm font-medium text-foreground">{title}</p>
      <p className="max-w-64 text-xs leading-relaxed text-muted-foreground">{hint}</p>
      {action && (
        <button
          type="button"
          onClick={action}
          className="mt-1 rounded-full px-3 py-1 text-xs font-medium text-primary transition-colors hover:bg-secondary"
        >
          {actionLabel}
        </button>
      )}
    </div>
  )
}
