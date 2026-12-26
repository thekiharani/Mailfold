import {
  Archive,
  ArrowLeft,
  ChevronDown,
  ChevronsDownUp,
  ChevronsUpDown,
  Download,
  Eye,
  Forward,
  ImageOff,
  Loader2,
  Mail,
  MailOpen,
  OctagonAlert,
  Paperclip,
  RefreshCw,
  Reply,
  ReplyAll,
  Sparkles,
  Star,
  Tag,
  Trash2,
  X,
} from "lucide-react"
import { lazy, Suspense, useEffect, useState } from "react"
import { AttachmentPreview, isPreviewableAttachment } from "@/components/attachment-preview"
import { EmailFrame, hasRemoteContent } from "@/components/email-frame"
import { GmailLogo, isZohoProvider, ZohoLogo } from "@/components/google-brand"
import { IconAction } from "@/components/icon-action"
import { SenderAvatar } from "@/components/sender-avatar"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Separator } from "@/components/ui/separator"
import { Skeleton } from "@/components/ui/skeleton"
import {
  useAccounts,
  useActiveThreadAccount,
  useAccountSettings,
  useAIReplies,
  useAISummarize,
  useFlatThreads,
  useLabels,
  useModify,
  useModifyThreads,
  usePrefetchThread,
  useProviders,
  useThread,
} from "@/hooks/queries"
import { api, type AISummary, type Attachment, type FullMessage } from "@/lib/api"
import { bytes, fullDate, listDate, parseAddress, parseAddressList } from "@/lib/format"
import { SYSTEM_LABELS } from "@/lib/folders"
import { cn } from "@/lib/utils"
import { useUI } from "@/stores/ui"

const InlineReply = lazy(() => import("@/components/inline-reply").then(({ InlineReply }) => ({ default: InlineReply })))

const HIDDEN_CHIPS = new Set([
  "UNREAD",
  "STARRED",
  "IMPORTANT",
  "CATEGORY_PERSONAL",
  "CATEGORY_SOCIAL",
  "CATEGORY_PROMOTIONS",
  "CATEGORY_UPDATES",
  "CATEGORY_FORUMS",
  "CHAT",
])

const SYSTEM_CHIP_NAMES: Record<string, string> = {
  INBOX: "Inbox",
  SENT: "Sent",
  DRAFT: "Draft",
  SPAM: "Spam",
  TRASH: "Trash",
}

const SHORTCUT_HINTS = [
  { keys: ["J", "K"], label: "Navigate" },
  { keys: ["R"], label: "Reply" },
  { keys: ["C"], label: "Compose" },
  { keys: ["⌘K"], label: "Commands" },
]

function MessageCard({
  m,
  threadId,
  account,
  expanded,
  isLatest,
  onToggleExpand,
  onReply,
  onPreviewAttachment,
}: {
  m: FullMessage
  threadId: string
  account: string
  expanded: boolean
  isLatest: boolean
  onToggleExpand: () => void
  onReply: (mode: "reply" | "reply_all" | "forward") => void
  onPreviewAttachment: (att: Attachment, msgId: string) => void
}) {
  const { alwaysLoadImages, loadImagesFor, allowImages, theme } = useUI()
  const modify = useModify()
  const [showOnce, setShowOnce] = useState(false)
  const [showDetails, setShowDetails] = useState(false)

  const sender = parseAddress(m.from)
  const isMe = sender.email.toLowerCase() === account.toLowerCase()
  const displaySender = isMe ? sender.name || account : sender.name
  const starred = m.label_ids.includes("STARRED")
  const imagesOk = alwaysLoadImages || loadImagesFor.includes(sender.email.toLowerCase()) || showOnce
  const remote = !!m.html && hasRemoteContent(m.html)
  const to = parseAddressList(m.to)
  const cc = parseAddressList(m.cc)

  if (!expanded) {
    return (
      <div
        role="button"
        tabIndex={0}
        onClick={onToggleExpand}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault()
            onToggleExpand()
          }
        }}
        className="flex cursor-pointer items-center gap-3 rounded-2xl border border-border/70 bg-muted/25 px-4 py-3 transition-colors outline-none hover:bg-accent/55 focus-visible:ring-2 focus-visible:ring-ring"
      >
        <SenderAvatar name={displaySender} email={sender.email} className="size-9 text-xs" />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <span className="truncate text-[13.5px] font-medium text-foreground">{displaySender}</span>
            {m.attachments.length > 0 && <Paperclip className="size-3.5 shrink-0 text-muted-foreground" />}
            <time className="ml-auto shrink-0 text-xs text-muted-foreground tabular-nums">
              {listDate(m.internal_date)}
            </time>
          </div>
          <p className="truncate text-xs text-muted-foreground">{m.snippet}</p>
        </div>
      </div>
    )
  }

  return (
    <section
      className={cn(
        "rounded-2xl border border-border/75 bg-card p-5 transition-colors",
        !isLatest && "shadow-xs",
      )}
    >
      <div className="flex items-start gap-3">
        <button
          type="button"
          onClick={isLatest ? undefined : onToggleExpand}
          className={cn("shrink-0 rounded-full outline-none", !isLatest && "cursor-pointer focus-visible:ring-2 focus-visible:ring-ring")}
        >
          <SenderAvatar name={displaySender} email={sender.email} className="size-10 text-sm" />
        </button>

        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
            <button
              type="button"
              onClick={isLatest ? undefined : onToggleExpand}
              className={cn("truncate text-left text-sm font-semibold text-foreground", !isLatest && "hover:underline")}
            >
              {displaySender}
            </button>
            {sender.name && sender.name.toLowerCase() !== sender.email.toLowerCase() && (
              <span className="truncate text-xs text-muted-foreground">&lt;{sender.email}&gt;</span>
            )}
          </div>

          <div className="flex items-center gap-1 text-xs text-muted-foreground">
            <span className="truncate">
              to {to.map((a) => (a.email.toLowerCase() === account.toLowerCase() ? "me" : a.name)).join(", ") || "undisclosed recipients"}
              {cc.length > 0 && <> · cc {cc.map((a) => a.name).join(", ")}</>}
            </span>
            <button
              type="button"
              aria-label="Toggle message details"
              onClick={() => setShowDetails((v) => !v)}
              className="rounded p-0.5 hover:bg-accent hover:text-foreground"
            >
              <ChevronDown className={cn("size-3.5 transition-transform", showDetails && "rotate-180")} />
            </button>
          </div>

          {showDetails && (
            <dl className="mt-2 grid grid-cols-[4rem_1fr] gap-x-2 gap-y-1 rounded-xl border bg-muted/40 p-3 text-xs">
              <dt className="text-muted-foreground">from</dt>
              <dd className="break-all text-foreground">{m.from}</dd>
              <dt className="text-muted-foreground">to</dt>
              <dd className="break-all text-foreground">{m.to}</dd>
              {m.cc && (
                <>
                  <dt className="text-muted-foreground">cc</dt>
                  <dd className="break-all text-foreground">{m.cc}</dd>
                </>
              )}
              <dt className="text-muted-foreground">date</dt>
              <dd className="text-foreground">{fullDate(m.internal_date)}</dd>
              <dt className="text-muted-foreground">subject</dt>
              <dd className="text-foreground">{m.subject || "(no subject)"}</dd>
            </dl>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-0.5">
          <time className="mr-1 hidden text-xs text-muted-foreground tabular-nums sm:inline">
            {fullDate(m.internal_date)}
          </time>
          <IconAction
            icon={Star}
            label={starred ? "Unstar" : "Star"}
            className="size-8 rounded-full"
            iconClassName={starred ? "fill-amber-400 text-amber-400" : ""}
            onClick={() =>
              modify(
                starred
                  ? { ids: [m.id], threadId, remove: ["STARRED"] }
                  : { ids: [m.id], threadId, add: ["STARRED"] },
              )
            }
          />
          <IconAction
            icon={Reply}
            label="Reply to this message"
            className="size-8 rounded-full"
            onClick={() => onReply("reply")}
          />
        </div>
      </div>

      <div className="mt-4 space-y-4 sm:pl-[52px]">
        {remote && !imagesOk && (
          <div className="flex flex-wrap items-center gap-2 rounded-xl border bg-secondary/70 px-3.5 py-2.5 text-xs text-muted-foreground">
            <ImageOff className="size-4 shrink-0" />
            <span className="min-w-44 flex-1">Remote images are blocked to protect your privacy.</span>
            <div className="flex items-center gap-1.5">
              <Button
                size="sm"
                variant="secondary"
                className="h-7 rounded-full border border-border/80 bg-card px-3 text-xs hover:bg-accent"
                onClick={() => setShowOnce(true)}
              >
                Show once
              </Button>
              <Button
                size="sm"
                variant="outline"
                className="h-7 rounded-full px-3 text-xs"
                onClick={() => allowImages(sender.email.toLowerCase())}
              >
                Always from sender
              </Button>
            </div>
          </div>
        )}

        <EmailFrame html={m.html} text={m.text} allowImages={imagesOk} theme={theme} />

        {m.attachments.length > 0 && (
          <div className="space-y-2 pt-1">
            <div className="flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
              <Paperclip className="size-3.5" />
              {m.attachments.length} attachment{m.attachments.length > 1 ? "s" : ""}
            </div>
            <div className="flex flex-wrap gap-2">
              {m.attachments.map((a) => {
                const previewable = !!isPreviewableAttachment(a)
                return (
                  <div
                    key={a.id}
                    className="group flex max-w-64 items-center gap-2 rounded-xl border bg-background/70 px-2.5 py-2 text-sm transition-colors hover:bg-accent"
                  >
                    {previewable ? (
                      <button
                        type="button"
                        onClick={() => onPreviewAttachment(a, m.id)}
                        className="flex min-w-0 flex-1 items-center gap-2.5 text-left outline-none"
                      >
                        <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-secondary text-primary">
                          <Eye className="size-4" />
                        </span>
                        <span className="min-w-0">
                          <span className="block truncate text-[13px] font-medium text-foreground">{a.filename}</span>
                          <span className="block text-[11px] text-muted-foreground tabular-nums">{bytes(a.size)}</span>
                        </span>
                      </button>
                    ) : (
                      <a
                        href={api.attachmentUrl(account, m.id, a)}
                        download={a.filename}
                        className="flex min-w-0 flex-1 items-center gap-2.5"
                      >
                        <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-secondary text-primary">
                          <Download className="size-4" />
                        </span>
                        <span className="min-w-0">
                          <span className="block truncate text-[13px] font-medium text-foreground">{a.filename}</span>
                          <span className="block text-[11px] text-muted-foreground tabular-nums">{bytes(a.size)}</span>
                        </span>
                      </a>
                    )}
                    {previewable && (
                      <a
                        href={api.attachmentUrl(account, m.id, a)}
                        download={a.filename}
                        aria-label={`Download ${a.filename}`}
                        className="shrink-0 rounded-full p-1 text-muted-foreground transition-colors hover:bg-background hover:text-foreground"
                      >
                        <Download className="size-3.5" />
                      </a>
                    )}
                  </div>
                )
              })}
            </div>
          </div>
        )}
      </div>
    </section>
  )
}

export function MessageReader({ className }: { className?: string }) {
  const { selectedId, select, replyIntent, openReply, closeReply, labelPickerOpen, setLabelPickerOpen } = useUI()
  const activeEmail = useActiveThreadAccount()
  const accounts = useAccounts()
  const providers = useProviders()
  const sigSettings = useAccountSettings(activeEmail)
  const aiEnabled = !!providers.data?.ai && !!sigSettings.data?.ai_enabled
  const currentAccount = accounts.data?.find((a) => a.email === activeEmail) ?? null
  const { data: thread, isLoading, error } = useThread(selectedId)
  const { threads } = useFlatThreads()
  const labelsQuery = useLabels()
  const modifyThreads = useModifyThreads()
  const modify = useModify()
  const prefetchThread = usePrefetchThread()
  const aiSummarize = useAISummarize()
  const aiReplies = useAIReplies()
  const [expandedIds, setExpandedIds] = useState<Set<string>>(new Set())
  const [summary, setSummary] = useState<AISummary | null>(null)
  const [smartReplies, setSmartReplies] = useState<string[]>([])
  const [preview, setPreview] = useState<{ att: Attachment; msgId: string } | null>(null)

  // Clear per-thread AI state whenever selection changes.
  useEffect(() => {
    setSummary(null)
    setSmartReplies([])
  }, [selectedId])

  // Prefetch adjacent conversation threads so J/K navigation opens instantly.
  useEffect(() => {
    if (!selectedId || threads.length === 0) return
    const idx = threads.findIndex((t) => t.id === selectedId)
    if (idx === -1) return
    if (idx > 0) prefetchThread(threads[idx - 1].id, threads[idx - 1].account)
    if (idx + 1 < threads.length) prefetchThread(threads[idx + 1].id, threads[idx + 1].account)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedId, threads.length])

  // Expand the latest message and all unread messages by default whenever a new thread opens.
  useEffect(() => {
    if (!thread || thread.messages.length === 0) return
    const defaults = new Set<string>()
    thread.messages.forEach((m, i) => {
      if (i === thread.messages.length - 1 || m.label_ids.includes("UNREAD")) {
        defaults.add(m.id)
      }
    })
    setExpandedIds(defaults)
  }, [thread?.id, thread?.messages.length])

  // Mark all unread messages in this thread as read when opened.
  const unreadIds = thread?.messages.filter((m) => m.label_ids.includes("UNREAD")).map((m) => m.id) ?? []
  useEffect(() => {
    if (thread && unreadIds.length > 0) {
      modify({ ids: unreadIds, threadId: thread.id, remove: ["UNREAD"] })
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [thread?.id, unreadIds.length])

  if (!selectedId) {
    return (
      <div className={cn("flex h-full flex-col items-center justify-center gap-5 bg-card p-8 text-center", className)}>
        <div className="flex size-16 items-center justify-center rounded-2xl border border-border/70 bg-background shadow-xs">
          {currentAccount && isZohoProvider(currentAccount.provider) ? (
            <ZohoLogo className="h-7 w-14 opacity-90" />
          ) : (
            <GmailLogo className="h-8 w-11 opacity-90" />
          )}
        </div>
        <div className="space-y-1.5">
          <p className="text-base font-medium text-foreground">Select a conversation</p>
          <p className="max-w-xs text-xs text-muted-foreground">
            Choose a conversation from the list to read the full thread, or press{" "}
            <kbd className="rounded border bg-muted px-1 py-0.5 font-mono text-[10px]">C</kbd> to write a new email.
          </p>
        </div>
        <div className="flex flex-wrap items-center justify-center gap-x-4 gap-y-2 pt-1">
          {SHORTCUT_HINTS.map(({ keys, label }) => (
            <span key={label} className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
              {keys.map((k) => (
                <kbd key={k} className="rounded-md border bg-muted/80 px-1.5 py-0.5 font-mono text-[10px] text-foreground/80">
                  {k}
                </kbd>
              ))}
              <span>{label}</span>
            </span>
          ))}
        </div>
      </div>
    )
  }

  const messages = thread?.messages ?? []
  const latestMsg = messages[messages.length - 1]
  const hasMultiple = messages.length > 1
  const allExpanded = hasMultiple && expandedIds.size === messages.length
  const starred = thread?.label_ids.includes("STARRED") ?? false
  const inTrash = thread?.label_ids.includes("TRASH") ?? false

  const userLabels = (labelsQuery.data ?? [])
    .filter((l) => l.type === "user" && !SYSTEM_LABELS.has(l.id))
    .sort((a, b) => a.name.localeCompare(b.name))
  const labelMap = new Map((labelsQuery.data ?? []).map((l) => [l.id, l.name]))
  const chips = (thread?.label_ids ?? [])
    .filter((id) => !HIDDEN_CHIPS.has(id))
    .map((id) => ({
      id,
      name: SYSTEM_CHIP_NAMES[id] ?? labelMap.get(id) ?? id,
      removable: !(id in SYSTEM_CHIP_NAMES) || id === "INBOX",
    }))

  const activeReply =
    thread && replyIntent && replyIntent.threadId === thread.id ? replyIntent : null
  const replyTarget =
    (activeReply?.messageId
      ? messages.find((m) => m.id === activeReply.messageId)
      : undefined) ?? latestMsg

  const toggleAll = () => {
    if (!thread) return
    if (allExpanded) {
      setExpandedIds(new Set(latestMsg ? [latestMsg.id] : []))
    } else {
      setExpandedIds(new Set(messages.map((m) => m.id)))
    }
  }

  const toggleOne = (id: string) => {
    setExpandedIds((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  return (
    <article className={cn("flex h-full min-h-0 flex-col bg-card", className)} aria-label="Conversation">
      <header className="flex h-12 shrink-0 items-center gap-1 border-b px-3">
        <IconAction icon={ArrowLeft} label="Back" className="rounded-full lg:hidden" onClick={() => select(null)} />
        <IconAction
          icon={Archive}
          label="Archive"
          shortcut="E"
          className="rounded-full"
          disabled={!thread}
          onClick={() =>
            thread && modifyThreads({ threadIds: [thread.id], remove: ["INBOX"], toastMessage: "Conversation archived" })
          }
        />
        <IconAction
          icon={OctagonAlert}
          label="Report spam"
          shortcut="!"
          className="rounded-full"
          disabled={!thread}
          onClick={() =>
            thread &&
            modifyThreads({ threadIds: [thread.id], add: ["SPAM"], remove: ["INBOX"], toastMessage: "Marked as spam" })
          }
        />
        <IconAction
          icon={Trash2}
          label={inTrash ? "Delete" : "Move to trash"}
          shortcut="#"
          className="rounded-full"
          disabled={!thread}
          onClick={() =>
            thread &&
            modifyThreads({ threadIds: [thread.id], add: ["TRASH"], remove: ["INBOX"], toastMessage: "Moved to trash" })
          }
        />
        <Separator orientation="vertical" className="mx-1 h-5" />
        <IconAction
          icon={unreadIds.length > 0 ? MailOpen : Mail}
          label="Mark as unread"
          shortcut="U"
          className="rounded-full"
          disabled={!thread}
          onClick={() =>
            thread && modifyThreads({ threadIds: [thread.id], add: ["UNREAD"], toastMessage: "Marked as unread" })
          }
        />
        <IconAction
          icon={Star}
          label={starred ? "Unstar conversation" : "Star conversation"}
          shortcut="S"
          className="rounded-full"
          disabled={!thread}
          iconClassName={starred ? "fill-amber-400 text-amber-400" : ""}
          onClick={() =>
            thread &&
            modifyThreads(
              starred
                ? { threadIds: [thread.id], remove: ["STARRED"] }
                : { threadIds: [thread.id], add: ["STARRED"] },
            )
          }
        />
        <Popover open={labelPickerOpen && !!thread} onOpenChange={setLabelPickerOpen}>
          <PopoverTrigger asChild>
            <span className="inline-flex">
              <IconAction
                icon={Tag}
                label="Labels"
                shortcut="L"
                className="rounded-full"
                disabled={!thread}
                onClick={() => setLabelPickerOpen(!labelPickerOpen)}
              />
            </span>
          </PopoverTrigger>
          <PopoverContent align="start" className="w-56 p-1.5">
            <p className="px-2 py-1 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
              Labels
            </p>
            {userLabels.length === 0 ? (
              <p className="px-2 py-3 text-xs text-muted-foreground">No custom labels yet.</p>
            ) : (
              <div className="max-h-60 space-y-0.5 overflow-y-auto">
                {userLabels.map((l) => {
                  const has = thread?.label_ids.includes(l.id) ?? false
                  return (
                    <button
                      key={l.id}
                      type="button"
                      onClick={() =>
                        thread &&
                        modifyThreads(
                          has
                            ? { threadIds: [thread.id], remove: [l.id] }
                            : { threadIds: [thread.id], add: [l.id] },
                        )
                      }
                      className="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left text-xs transition-colors hover:bg-accent"
                    >
                      <Checkbox checked={has} className="pointer-events-none" />
                      <span className="truncate text-foreground">{l.name}</span>
                    </button>
                  )
                })}
              </div>
            )}
          </PopoverContent>
        </Popover>

        <div className="ml-auto flex items-center gap-1">
          {aiEnabled && thread && activeEmail && (
            <IconAction
              icon={aiSummarize.isPending ? Loader2 : Sparkles}
              label="Summarize thread (AI)"
              className="rounded-full text-primary"
              iconClassName={aiSummarize.isPending ? "animate-spin" : ""}
              disabled={aiSummarize.isPending}
              onClick={() =>
                aiSummarize.mutate(
                  { email: activeEmail, threadId: thread.id, force: !!summary },
                  { onSuccess: (res) => setSummary(res) },
                )
              }
            />
          )}
          {hasMultiple && (
            <IconAction
              icon={allExpanded ? ChevronsDownUp : ChevronsUpDown}
              label={allExpanded ? "Collapse all" : "Expand all"}
              className="rounded-full"
              onClick={toggleAll}
            />
          )}
          <IconAction
            icon={Reply}
            label="Reply"
            shortcut="R"
            className="rounded-full"
            disabled={!latestMsg}
            onClick={() => thread && openReply({ threadId: thread.id, messageId: latestMsg?.id, mode: "reply" })}
          />
          <IconAction
            icon={ReplyAll}
            label="Reply all"
            shortcut="A"
            className="rounded-full"
            disabled={!latestMsg}
            onClick={() => thread && openReply({ threadId: thread.id, messageId: latestMsg?.id, mode: "reply_all" })}
          />
          <IconAction
            icon={Forward}
            label="Forward"
            shortcut="F"
            className="rounded-full"
            disabled={!latestMsg}
            onClick={() => thread && openReply({ threadId: thread.id, messageId: latestMsg?.id, mode: "forward" })}
          />
        </div>
      </header>

      <div className="min-h-0 flex-1 overflow-y-auto">
        {isLoading ? (
          <div className="mx-auto max-w-3xl space-y-5 p-6">
            <Skeleton className="h-7 w-2/3 rounded-lg" />
            <div className="flex gap-3">
              <Skeleton className="size-10 rounded-full" />
              <div className="flex-1 space-y-2">
                <Skeleton className="h-4 w-1/3" />
                <Skeleton className="h-3 w-1/2" />
              </div>
            </div>
            <Skeleton className="h-56 w-full rounded-xl" />
          </div>
        ) : error || !thread ? (
          <div className="p-8 text-center text-sm text-muted-foreground">Couldn’t load this conversation.</div>
        ) : (
          <div className="mx-auto max-w-3xl space-y-4 p-5 sm:p-6">
            {/* Thread subject + label chips */}
            <div className="flex flex-wrap items-center gap-2.5 px-1 pb-1">
              <h1 className="min-w-0 flex-1 text-[22px] leading-snug font-normal tracking-[-0.015em] text-foreground">
                {thread.subject || "(no subject)"}
              </h1>
              {chips.length > 0 && (
                <div className="flex flex-wrap items-center gap-1.5">
                  {chips.map((c) => (
                    <Badge
                      key={c.id}
                      variant="secondary"
                      className="gap-1 rounded-md px-2 py-0.5 text-[11px] font-medium"
                    >
                      <span>{c.name}</span>
                      {c.removable && (
                        <button
                          type="button"
                          aria-label={`Remove ${c.name}`}
                          onClick={() => modifyThreads({ threadIds: [thread.id], remove: [c.id] })}
                          className="rounded-sm text-muted-foreground transition-colors hover:text-foreground"
                        >
                          <X className="size-3" />
                        </button>
                      )}
                    </Badge>
                  ))}
                </div>
              )}
            </div>

            {/* AI Thread Summary Card */}
            {summary && (
              <div className="rounded-2xl border border-primary/25 bg-primary/[0.04] p-4">
                <div className="flex items-center gap-2 text-xs font-semibold text-primary">
                  <Sparkles className="size-3.5" />
                  <span>AI Summary</span>
                  <span className="text-[10px] font-normal text-muted-foreground">
                    {summary.model}{summary.cached ? " · cached" : ""}
                  </span>
                  {activeEmail && (
                    <button
                      type="button"
                      disabled={aiSummarize.isPending}
                      onClick={() =>
                        aiSummarize.mutate(
                          { email: activeEmail, threadId: thread.id, force: true },
                          { onSuccess: (res) => setSummary(res) },
                        )
                      }
                      aria-label="Regenerate summary"
                      className="ml-auto rounded-full p-1 text-muted-foreground hover:bg-accent hover:text-foreground"
                    >
                      <RefreshCw className={cn("size-3", aiSummarize.isPending && "animate-spin")} />
                    </button>
                  )}
                </div>
                <p className="mt-1.5 text-sm leading-relaxed text-foreground">{summary.summary}</p>
                {summary.key_points.length > 0 && (
                  <ul className="mt-2 list-disc space-y-1 pl-5 text-xs text-foreground/85">
                    {summary.key_points.map((pt, idx) => (
                      <li key={idx}>{pt}</li>
                    ))}
                  </ul>
                )}
                {summary.action_items.length > 0 && (
                  <div className="mt-2.5 border-t border-primary/15 pt-2">
                    <p className="text-[11px] font-semibold text-primary">Action items</p>
                    <ul className="mt-1 list-disc space-y-0.5 pl-5 text-xs text-foreground/90">
                      {summary.action_items.map((item, idx) => (
                        <li key={idx}>{item}</li>
                      ))}
                    </ul>
                  </div>
                )}
              </div>
            )}

            {/* Conversation message stack */}
            <div className="space-y-3">
              {messages.map((m, i) => (
                <MessageCard
                  key={m.id}
                  m={m}
                  threadId={thread.id}
                  account={activeEmail ?? ""}
                  expanded={expandedIds.has(m.id) || i === messages.length - 1}
                  isLatest={i === messages.length - 1}
                  onToggleExpand={() => toggleOne(m.id)}
                  onReply={(mode) => openReply({ threadId: thread.id, messageId: m.id, mode })}
                  onPreviewAttachment={(att, msgId) => setPreview({ att, msgId })}
                />
              ))}
            </div>

            {/* Inline Reply Composer or Action Pills */}
            <div className="space-y-2.5 pt-2 pb-6">
              {!activeReply && aiEnabled && activeEmail && (
                <div className="flex flex-wrap items-center gap-1.5">
                  {smartReplies.length > 0 ? (
                    smartReplies.map((suggestion, idx) => (
                      <button
                        key={idx}
                        type="button"
                        onClick={() =>
                          openReply({
                            threadId: thread.id,
                            messageId: latestMsg?.id,
                            mode: "reply",
                            initialBody: suggestion,
                          })
                        }
                        className="max-w-full rounded-full border border-primary/30 bg-primary/[0.04] px-3.5 py-1.5 text-left text-xs text-foreground transition-colors hover:border-primary/60 hover:bg-primary/10"
                      >
                        {suggestion}
                      </button>
                    ))
                  ) : (
                    <button
                      type="button"
                      disabled={aiReplies.isPending}
                      onClick={() =>
                        aiReplies.mutate(
                          { email: activeEmail, threadId: thread.id },
                          { onSuccess: (res) => setSmartReplies(res.replies) },
                        )
                      }
                      className="inline-flex items-center gap-1.5 rounded-full border border-border/80 bg-muted/40 px-3 py-1 text-xs font-medium text-muted-foreground transition-colors hover:border-primary/40 hover:text-foreground disabled:opacity-50"
                    >
                      {aiReplies.isPending ? (
                        <Loader2 className="size-3 animate-spin" />
                      ) : (
                        <Sparkles className="size-3 text-primary" />
                      )}
                      Suggest replies
                    </button>
                  )}
                </div>
              )}

              {activeReply && replyTarget ? (
                <Suspense fallback={<Loader2 className="size-4 animate-spin" />}>
                  <InlineReply
                    key={activeReply.key}
                    targetMessage={replyTarget}
                    initialMode={activeReply.mode}
                    initialBody={activeReply.initialBody}
                    account={activeEmail ?? ""}
                    onClose={closeReply}
                  />
                </Suspense>
              ) : (
                <div className="flex flex-wrap gap-2">
                  <Button
                    variant="outline"
                    className="h-9 gap-2 rounded-full px-5"
                    disabled={!latestMsg}
                    onClick={() => openReply({ threadId: thread.id, messageId: latestMsg?.id, mode: "reply" })}
                  >
                    <Reply className="size-4" /> Reply
                  </Button>
                  <Button
                    variant="outline"
                    className="h-9 gap-2 rounded-full px-5"
                    disabled={!latestMsg}
                    onClick={() => openReply({ threadId: thread.id, messageId: latestMsg?.id, mode: "reply_all" })}
                  >
                    <ReplyAll className="size-4" /> Reply all
                  </Button>
                  <Button
                    variant="outline"
                    className="h-9 gap-2 rounded-full px-5"
                    disabled={!latestMsg}
                    onClick={() => openReply({ threadId: thread.id, messageId: latestMsg?.id, mode: "forward" })}
                  >
                    <Forward className="size-4" /> Forward
                  </Button>
                </div>
              )}
            </div>
          </div>
        )}
      </div>

      <AttachmentPreview
        account={activeEmail ?? ""}
        messageId={preview?.msgId ?? ""}
        attachment={preview?.att ?? null}
        onClose={() => setPreview(null)}
      />
    </article>
  )
}
