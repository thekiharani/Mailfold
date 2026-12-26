import {
  ChevronDown,
  CornerUpLeft,
  ExternalLink,
  Forward,
  Loader2,
  MoreHorizontal,
  Paperclip,
  ReplyAll,
  Send,
  Sparkles,
  Trash2,
  Upload,
  X,
} from "lucide-react"
import { useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import { AIDraftBar } from "@/components/ai-draft-bar"
import { isZohoProvider } from "@/components/google-brand"
import { IconAction } from "@/components/icon-action"
import { RecipientInput } from "@/components/recipient-input"
import { RichEditor, richContentToPayload } from "@/components/rich-editor"
import { SenderAvatar } from "@/components/sender-avatar"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { useAccounts, useAccountSettings, useProviders, useSend } from "@/hooks/queries"
import type { FullMessage } from "@/lib/api"
import { type PendingAttachment, readAttachments } from "@/lib/attachments"
import { appendSignature, bytes } from "@/lib/format"
import { buildReplyHtml } from "@/lib/quote"
import { buildInlineReply } from "@/lib/reply"
import { useUI } from "@/stores/ui"

const EMAIL_RE = /\S+@\S+\.\S+/

const MODE_META = {
  reply: { label: "Reply", icon: CornerUpLeft },
  reply_all: { label: "Reply all", icon: ReplyAll },
  forward: { label: "Forward", icon: Forward },
} as const

export function InlineReply({
  targetMessage,
  initialMode,
  initialBody,
  account,
  onClose,
}: {
  targetMessage: FullMessage
  initialMode: "reply" | "reply_all" | "forward"
  initialBody?: string
  account: string
  onClose: () => void
}) {
  const openCompose = useUI((s) => s.openCompose)
  const openReply = useUI((s) => s.openReply)
  const saveDraft = useUI((s) => s.saveDraft)
  const clearDraft = useUI((s) => s.clearDraft)
  const accounts = useAccounts()
  const providers = useProviders()
  const sigSettings = useAccountSettings(account)
  const owner = accounts.data?.find((a) => a.email === account)
  const isZoho = owner ? isZohoProvider(owner.provider) : false
  const aiEnabled = !!providers.data?.ai && !!sigSettings.data?.ai_enabled
  const send = useSend()
  const [mode, setMode] = useState<"reply" | "reply_all" | "forward">(initialMode)
  const draft = useMemo(() => buildInlineReply(targetMessage, mode, account), [targetMessage, mode, account])
  const draftKey = `reply:${account}:${targetMessage.thread_id}:${mode}`

  const [to, setTo] = useState(draft.to)
  const [cc, setCc] = useState(draft.cc)
  const [bcc, setBcc] = useState("")
  const [subject, setSubject] = useState(draft.subject)
  const [body, setBody] = useState(() => initialBody ?? useUI.getState().drafts[draftKey] ?? "")
  const [attachments, setAttachments] = useState<PendingAttachment[]>([])
  const [showCc, setShowCc] = useState(!!draft.cc)
  const [showSubject, setShowSubject] = useState(mode === "forward")
  const [showQuote, setShowQuote] = useState(false)
  const [includeQuote, setIncludeQuote] = useState(true)
  const [showAI, setShowAI] = useState(false)
  const [dragging, setDragging] = useState(false)
  const dragDepth = useRef(0)

  const containerRef = useRef<HTMLDivElement>(null)
  const toRef = useRef<HTMLInputElement>(null)
  const bodyRef = useRef<HTMLDivElement>(null)
  const fileRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    setTo(draft.to)
    setCc(draft.cc)
    setSubject(draft.subject)
    setShowCc(!!draft.cc)
    setShowSubject(mode === "forward")
    if (initialBody && mode === initialMode) return
    const saved = useUI.getState().drafts[`reply:${account}:${targetMessage.thread_id}:${mode}`]
    if (saved !== undefined) setBody(saved)
  }, [draft.to, draft.cc, draft.subject, mode, account, targetMessage.thread_id, initialBody, initialMode])

  useEffect(() => {
    const t = setTimeout(() => saveDraft(draftKey, body), 250)
    return () => clearTimeout(t)
  }, [draftKey, body, saveDraft])

  useEffect(() => {
    containerRef.current?.scrollIntoView({ behavior: "smooth", block: "nearest" })
    if (mode === "forward") {
      toRef.current?.focus()
    } else {
      bodyRef.current?.focus()
    }
  }, [mode])

  const { text: plainBody, html: htmlBody } = richContentToPayload(body)
  const valid = EMAIL_RE.test(to)
  const ModeIcon = MODE_META[mode].icon

  const onFilesSelected = async (files: FileList | null) => {
    if (!files || files.length === 0) return
    const { added, error } = await readAttachments(files, attachments)
    if (error) toast.error(error)
    if (added.length > 0) setAttachments((prev) => [...prev, ...added])
    if (fileRef.current) fileRef.current.value = ""
  }

  const discard = () => {
    const savedBody = body
    const hadContent = !!(plainBody.trim() || attachments.length > 0)
    clearDraft(draftKey)
    onClose()
    if (hadContent) {
      toast("Reply draft discarded", {
        action: {
          label: "Undo",
          onClick: () => {
            saveDraft(draftKey, savedBody)
            openReply({
              threadId: targetMessage.thread_id,
              messageId: targetMessage.id,
              mode,
              initialBody: savedBody,
            })
          },
        },
      })
    }
  }

  const submit = () => {
    if (!valid || send.isPending) return
    const payloadAttachments =
      attachments.length > 0
        ? attachments.map(({ filename, mime_type, data }) => ({ filename, mime_type, data }))
        : undefined
    const savedBody = body
    const { bodyWithSig, sigHtml } = appendSignature(
      plainBody,
      sigSettings.data?.signature_text,
      sigSettings.data?.signature_enabled,
    )
    const onUndo = () => {
      saveDraft(draftKey, savedBody)
      openReply({ threadId: targetMessage.thread_id, messageId: targetMessage.id, mode, initialBody: savedBody })
    }

    // Zoho Mail's POST /messages/{msgId} natively quotes the original email once;
    // send only the fresh body (+ signature) to prevent double-quoting.
    if (isZoho) {
      send.mutate(
        {
          to,
          cc,
          bcc,
          subject,
          text: bodyWithSig,
          html: htmlBody + sigHtml,
          thread_id: mode === "forward" ? undefined : draft.threadId,
          in_reply_to: mode === "forward" ? undefined : draft.inReplyTo,
          references: mode === "forward" ? undefined : draft.references,
          reply_to_msg_id: includeQuote ? targetMessage.id : undefined,
          action: includeQuote ? (mode === "reply_all" ? "replyall" : mode) : undefined,
          attachments: payloadAttachments,
        },
        {
          targetAccount: account,
          onSuccess: () => clearDraft(draftKey),
          onUndo,
        },
      )
      return
    }

    const qAttr = includeQuote ? draft.quotedAttr : ""
    const qText = includeQuote ? draft.quotedText : ""
    const qHtml = includeQuote ? draft.quotedHtml : ""
    const plain = qText ? `${bodyWithSig}\n\n${qAttr ? `${qAttr}\n` : ""}${qText}` : bodyWithSig
    const baseHtml = includeQuote
      ? buildReplyHtml(plainBody, {
          mode,
          attrName: draft.quotedFromName,
          attrEmail: draft.quotedFromEmail,
          date: draft.quotedDate,
          subject: draft.quotedSubject,
          to: draft.quotedTo,
          bodyHtml: htmlBody,
          quotedHtml: qHtml,
          quotedPlain: qText,
        })
      : htmlBody
    const html = sigHtml
      ? baseHtml.includes(`<br><div class="gmail_quote`)
        ? baseHtml.replace(`<br><div class="gmail_quote`, `${sigHtml}<br><div class="gmail_quote`)
        : baseHtml + sigHtml
      : baseHtml

    send.mutate(
      {
        to,
        cc,
        bcc,
        subject,
        text: plain,
        html,
        thread_id: mode === "forward" ? undefined : draft.threadId,
        in_reply_to: mode === "forward" ? undefined : draft.inReplyTo,
        references: mode === "forward" ? undefined : draft.references,
        attachments: payloadAttachments,
      },
      {
        targetAccount: account,
        onSuccess: () => clearDraft(draftKey),
        onUndo,
      },
    )
  }

  const popOut = () => {
    const qText =
      includeQuote && draft.quotedText
        ? `\n\n${draft.quotedAttr ? `${draft.quotedAttr}\n` : ""}${draft.quotedText
            .split("\n")
            .map((l) => `> ${l}`)
            .join("\n")}`
        : ""
    clearDraft(draftKey)
    openCompose({
      to,
      cc,
      bcc,
      subject,
      body: plainBody + qText,
      threadId: mode === "forward" ? undefined : draft.threadId,
      inReplyTo: mode === "forward" ? undefined : draft.inReplyTo,
      references: mode === "forward" ? undefined : draft.references,
    })
    onClose()
  }

  return (
    <div
      ref={containerRef}
      onKeyDown={(e) => {
        if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
          e.preventDefault()
          submit()
        } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "j") {
          e.preventDefault()
          if (aiEnabled) setShowAI((v) => !v)
          else toast.info("Enable AI in account settings to use AI drafting")
        } else if (e.key === "Escape") {
          e.stopPropagation()
          discard()
        }
      }}
      className="flex gap-3 pt-2"
    >
      <SenderAvatar name={account} email={account} className="mt-1 hidden size-9 shrink-0 text-xs sm:flex" />

      <div
        onDragEnter={(e) => {
          if (!e.dataTransfer.types.includes("Files")) return
          e.preventDefault()
          dragDepth.current++
          setDragging(true)
        }}
        onDragOver={(e) => {
          if (!e.dataTransfer.types.includes("Files")) return
          e.preventDefault()
        }}
        onDragLeave={() => {
          dragDepth.current = Math.max(0, dragDepth.current - 1)
          if (dragDepth.current === 0) setDragging(false)
        }}
        onDrop={(e) => {
          if (!e.dataTransfer.files.length) return
          e.preventDefault()
          dragDepth.current = 0
          setDragging(false)
          void onFilesSelected(e.dataTransfer.files)
        }}
        className="relative min-w-0 flex-1 overflow-hidden rounded-2xl border border-border bg-card shadow-md transition-shadow focus-within:border-primary/40 focus-within:ring-2 focus-within:ring-ring/20 dark:bg-muted/30"
      >
        {dragging && (
          <div className="pointer-events-none absolute inset-0 z-30 flex flex-col items-center justify-center gap-2 rounded-2xl border-2 border-dashed border-primary bg-background/90 backdrop-blur-xs">
            <Upload className="size-6 text-primary" />
            <p className="text-xs font-medium text-primary">Drop files to attach</p>
          </div>
        )}
        {/* Recipient header bar */}
        <div className="flex min-h-11 flex-wrap items-center gap-1.5 border-b border-border/70 px-3 py-1.5">
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <button
                type="button"
                className="inline-flex h-7 shrink-0 items-center gap-1 rounded-full px-2 text-xs font-medium text-muted-foreground transition-colors outline-none hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
              >
                <ModeIcon className="size-3.5" />
                <ChevronDown className="size-3" />
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-48">
              <DropdownMenuItem onSelect={() => setMode("reply")}>
                <CornerUpLeft className="size-4" /> Reply
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => setMode("reply_all")}>
                <ReplyAll className="size-4" /> Reply all
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => setMode("forward")}>
                <Forward className="size-4" /> Forward
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem onSelect={() => setShowSubject((v) => !v)}>
                Edit subject
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={popOut}>
                <ExternalLink className="size-4" /> Pop out reply
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>

          <RecipientInput
            inputRef={toRef}
            value={to}
            onChange={setTo}
            placeholder="Recipients"
            ariaLabel="To"
            className="h-8 border-0 bg-transparent px-1 text-sm shadow-none focus-visible:ring-0 dark:bg-transparent"
          />

          <div className="ml-auto flex items-center gap-1">
            {!showCc && (
              <button
                type="button"
                onClick={() => setShowCc(true)}
                className="rounded-full px-2 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
              >
                Cc/Bcc
              </button>
            )}
            <IconAction icon={ExternalLink} label="Pop out reply" className="size-7 rounded-full" onClick={popOut} />
          </div>
        </div>

        {showCc && (
          <div className="divide-y divide-border/60 border-b border-border/70">
            <label className="flex items-center gap-2 px-4 py-0.5">
              <span className="w-9 shrink-0 text-xs text-muted-foreground">Cc</span>
              <RecipientInput
                value={cc}
                onChange={setCc}
                ariaLabel="Cc"
                className="h-8 border-0 bg-transparent px-0 text-sm shadow-none focus-visible:ring-0 dark:bg-transparent"
              />
            </label>
            <label className="flex items-center gap-2 px-4 py-0.5">
              <span className="w-9 shrink-0 text-xs text-muted-foreground">Bcc</span>
              <RecipientInput
                value={bcc}
                onChange={setBcc}
                ariaLabel="Bcc"
                className="h-8 border-0 bg-transparent px-0 text-sm shadow-none focus-visible:ring-0 dark:bg-transparent"
              />
            </label>
          </div>
        )}

        {showSubject && (
          <label className="flex items-center gap-2 border-b border-border/70 px-4 py-0.5">
            <span className="w-12 shrink-0 text-xs text-muted-foreground">Subject</span>
            <Input
              value={subject}
              onChange={(e) => setSubject(e.target.value)}
              className="h-8 border-0 bg-transparent px-0 text-sm shadow-none focus-visible:ring-0 dark:bg-transparent"
            />
          </label>
        )}

        {showAI && aiEnabled && (
          <AIDraftBar
            email={account}
            subject={subject}
            currentDraft={plainBody}
            threadId={mode === "forward" ? undefined : draft.threadId}
            onApply={(res) => {
              setBody(res.body)
              if (showSubject && res.subject) setSubject(res.subject)
              bodyRef.current?.focus()
            }}
            onClose={() => setShowAI(false)}
          />
        )}

        {/* Clean writing canvas */}
        <RichEditor
          editorRef={bodyRef}
          value={body}
          onChange={(html) => setBody(html)}
          onPasteFiles={(files) => void onFilesSelected(files)}
          placeholder={mode === "forward" ? "Add a note (optional)…" : "Write your reply… (⌘J for AI)"}
          ariaLabel="Reply body"
          minHeight={116}
        />

        {(attachments.length > 0 || (includeQuote && draft.quotedText)) && (
          <div className="space-y-2 border-t border-border/60 px-4 py-2">
            {attachments.length > 0 && (
              <div className="flex flex-wrap gap-1.5">
                {attachments.map((a) => (
                  <span
                    key={a.id}
                    className="inline-flex max-w-60 items-center gap-1.5 rounded-full border border-border bg-muted/60 px-2.5 py-1 text-xs text-foreground"
                  >
                    <Paperclip className="size-3 shrink-0 text-muted-foreground" />
                    <span className="truncate">{a.filename}</span>
                    <span className="shrink-0 text-[10px] text-muted-foreground tabular-nums">{bytes(a.size)}</span>
                    <button
                      type="button"
                      aria-label={`Remove ${a.filename}`}
                      onClick={() => setAttachments((prev) => prev.filter((x) => x.id !== a.id))}
                      className="ml-0.5 rounded-full p-0.5 text-muted-foreground hover:bg-accent hover:text-foreground"
                    >
                      <X className="size-3" />
                    </button>
                  </span>
                ))}
              </div>
            )}

            {includeQuote && draft.quotedText && (
              <div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => setShowQuote((v) => !v)}
                    aria-expanded={showQuote}
                    title={showQuote ? "Hide trimmed content" : "Show trimmed content"}
                    className="inline-flex h-5 items-center justify-center rounded-full border border-border/80 bg-muted/80 px-2 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                  >
                    <MoreHorizontal className="size-3.5" />
                  </button>
                  {showQuote && (
                    <button
                      type="button"
                      onClick={() => setIncludeQuote(false)}
                      className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                    >
                      <X className="size-3" />
                      Remove quote
                    </button>
                  )}
                </div>

                {showQuote && (
                  <div className="mt-2 border-l-2 border-border pl-3 text-[12.5px] leading-relaxed text-muted-foreground">
                    {draft.quotedAttr && <p className="mb-1.5 font-medium">{draft.quotedAttr}</p>}
                    <div className="max-h-48 overflow-y-auto whitespace-pre-wrap break-words">
                      {draft.quotedText}
                    </div>
                  </div>
                )}
              </div>
            )}
          </div>
        )}

        {/* Footer actions */}
        <div className="flex items-center gap-1.5 border-t border-border/60 px-3 py-2.5">
          <Button
            onClick={submit}
            disabled={!valid || send.isPending}
            className="h-9 gap-2 rounded-full bg-primary px-5 text-primary-foreground shadow-xs hover:bg-primary/90"
          >
            {send.isPending ? <Loader2 className="size-4 animate-spin" /> : <Send className="size-4" />}
            Send
            <kbd className="rounded bg-primary-foreground/20 px-1 font-mono text-[10px]">⌘↵</kbd>
          </Button>
          <input
            ref={fileRef}
            type="file"
            multiple
            className="hidden"
            onChange={(e) => void onFilesSelected(e.target.files)}
          />
          <IconAction
            icon={Paperclip}
            label="Attach files"
            className="size-8 rounded-full"
            onClick={() => fileRef.current?.click()}
          />
          {aiEnabled && (
            <IconAction
              icon={Sparkles}
              label="Write with AI (⌘J)"
              className="size-8 rounded-full text-primary"
              onClick={() => setShowAI((v) => !v)}
            />
          )}
          <span className="ml-1 hidden text-xs text-muted-foreground sm:inline">
            Press <kbd className="rounded border bg-muted px-1 py-0.5 font-mono text-[10px]">Esc</kbd> to cancel
          </span>
          <IconAction icon={Trash2} label="Discard draft" className="ml-auto size-8 rounded-full" onClick={discard} />
        </div>
      </div>
    </div>
  )
}
