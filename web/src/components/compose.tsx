import { Check, ChevronDown, Loader2, Minus, Paperclip, Send, Sparkles, Trash2, Upload, X } from "lucide-react"
import { useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { AIDraftBar } from "@/components/ai-draft-bar"
import { GoogleGLogo, isZohoProvider, ZohoLogo } from "@/components/google-brand"
import { IconAction } from "@/components/icon-action"
import { RecipientInput } from "@/components/recipient-input"
import { RichEditor, richContentToPayload } from "@/components/rich-editor"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { useAccounts, useAccountSettings, useProviders, useSend } from "@/hooks/queries"
import { ALL_ACCOUNTS } from "@/lib/api"
import { type PendingAttachment, readAttachments } from "@/lib/attachments"
import { appendSignature, bytes } from "@/lib/format"
import { cn } from "@/lib/utils"
import { type ComposeDraft, useUI } from "@/stores/ui"

const EMAIL = /\S+@\S+\.\S+/

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex min-h-10 items-center gap-2 border-b border-border/80 px-4">
      <span className="w-12 shrink-0 text-xs font-medium text-muted-foreground">{label}</span>
      {children}
    </div>
  )
}

const bare =
  "h-10 border-0 bg-transparent px-0 text-sm shadow-none focus-visible:ring-0 dark:bg-transparent"

function ComposeForm({ draft }: { draft: ComposeDraft }) {
  const close = useUI((s) => s.closeCompose)
  const openCompose = useUI((s) => s.openCompose)
  const uiAccount = useUI((s) => s.account)
  const accounts = useAccounts()
  const providers = useProviders()
  const saveDraft = useUI((s) => s.saveDraft)
  const clearDraft = useUI((s) => s.clearDraft)

  const defaultFrom =
    uiAccount && uiAccount !== ALL_ACCOUNTS ? uiAccount : (accounts.data?.[0]?.email ?? "")
  const [fromEmail, setFromEmail] = useState(defaultFrom)
  const fromAcct = accounts.data?.find((a) => a.email === fromEmail)
  const sigSettings = useAccountSettings(fromEmail)
  const aiEnabled = !!providers.data?.ai && !!sigSettings.data?.ai_enabled

  const draftKey = `compose:${fromEmail}`
  const isPopout = !!(draft.to || draft.subject || draft.body || draft.threadId)
  const send = useSend()
  const [to, setTo] = useState(draft.to)
  const [cc, setCc] = useState(draft.cc)
  const [bcc, setBcc] = useState(draft.bcc)
  const [subject, setSubject] = useState(draft.subject)
  const [body, setBody] = useState(() => (isPopout ? draft.body : useUI.getState().drafts[draftKey] ?? ""))
  const [attachments, setAttachments] = useState<PendingAttachment[]>([])
  const [showCc, setShowCc] = useState(!!draft.cc || !!draft.bcc)
  const [minimized, setMinimized] = useState(false)
  const [showAI, setShowAI] = useState(false)
  const [dragging, setDragging] = useState(false)
  const dragDepth = useRef(0)
  const toRef = useRef<HTMLInputElement>(null)
  const bodyRef = useRef<HTMLDivElement>(null)
  const fileRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (draft.to) bodyRef.current?.focus()
    else toRef.current?.focus()
  }, [draft.to])

  useEffect(() => {
    if (isPopout) return
    const t = setTimeout(() => saveDraft(draftKey, body), 250)
    return () => clearTimeout(t)
  }, [draftKey, body, isPopout, saveDraft])

  const { text: plainBody, html: htmlBody } = richContentToPayload(body)
  const dirty = !!(to || subject || plainBody.trim() || attachments.length > 0) && body !== draft.body
  const valid = EMAIL.test(to) && !!fromEmail

  const onFilesSelected = async (files: FileList | null) => {
    if (!files || files.length === 0) return
    const { added, error } = await readAttachments(files, attachments)
    if (error) toast.error(error)
    if (added.length > 0) setAttachments((prev) => [...prev, ...added])
    if (fileRef.current) fileRef.current.value = ""
  }

  const discard = () => {
    const restore = {
      to,
      cc,
      bcc,
      subject,
      body,
      threadId: draft.threadId,
      inReplyTo: draft.inReplyTo,
      references: draft.references,
    }
    if (!isPopout) clearDraft(draftKey)
    close()
    if (dirty) {
      toast("Draft discarded", {
        action: {
          label: "Undo",
          onClick: () => {
            if (!isPopout) saveDraft(draftKey, restore.body)
            openCompose(restore)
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
    const { bodyWithSig, sigHtml } = appendSignature(
      plainBody,
      sigSettings.data?.signature_text,
      sigSettings.data?.signature_enabled,
    )
    const restore = { to, cc, bcc, subject, body, threadId: draft.threadId, inReplyTo: draft.inReplyTo, references: draft.references }
    send.mutate(
      {
        to,
        cc,
        bcc,
        subject,
        text: bodyWithSig,
        html: htmlBody + sigHtml,
        thread_id: draft.threadId,
        in_reply_to: draft.inReplyTo,
        references: draft.references,
        attachments: payloadAttachments,
      },
      {
        targetAccount: fromEmail,
        onSuccess: () => {
          if (!isPopout) clearDraft(draftKey)
        },
        onUndo: () => openCompose(restore),
      },
    )
  }

  return (
    <div
      role="dialog"
      aria-label="New message"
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
      onKeyDown={(e) => {
        if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
          e.preventDefault()
          submit()
        } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "j") {
          e.preventDefault()
          if (aiEnabled) setShowAI((v) => !v)
          else toast.info("Enable AI in account settings to use AI drafting")
        } else if (e.key === "Escape") discard()
      }}
      className={cn(
        "fixed z-50 flex flex-col overflow-hidden border bg-popover shadow-2xl shadow-black/15 dark:shadow-black/50",
        "inset-0 sm:inset-auto sm:right-6 sm:bottom-0 sm:w-[38rem] sm:rounded-t-2xl",
        minimized ? "sm:h-11" : "sm:h-[36rem] sm:max-h-[calc(100dvh-2rem)]",
      )}
    >
      {dragging && (
        <div className="pointer-events-none absolute inset-0 z-30 flex flex-col items-center justify-center gap-2 rounded-t-2xl border-2 border-dashed border-primary bg-background/90 backdrop-blur-xs">
          <Upload className="size-7 text-primary" />
          <p className="text-sm font-medium text-primary">Drop files to attach</p>
        </div>
      )}

      <div className="flex h-11 shrink-0 items-center gap-1 border-b bg-secondary pr-2 pl-4">
        <button
          type="button"
          className="min-w-0 flex-1 truncate text-left text-sm font-semibold text-foreground"
          onClick={() => setMinimized((v) => !v)}
        >
          {subject || "New message"}
        </button>
        <IconAction
          icon={Minus}
          label="Minimize"
          className="hidden size-8 rounded-full sm:inline-flex"
          onClick={() => setMinimized((v) => !v)}
        />
        <IconAction icon={X} label="Close" className="size-8 rounded-full" onClick={discard} />
      </div>

      {!minimized && (
        <>
          {(accounts.data?.length ?? 0) > 1 && (
            <Field label="From">
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <button
                    type="button"
                    aria-label="From account"
                    className="flex h-10 flex-1 items-center gap-2 text-left text-sm text-foreground outline-none"
                  >
                    {fromAcct && isZohoProvider(fromAcct.provider) ? (
                      <ZohoLogo className="h-3 w-6 shrink-0" />
                    ) : (
                      <GoogleGLogo className="size-3.5 shrink-0" />
                    )}
                    <span className="truncate">{fromEmail}</span>
                    <ChevronDown className="ml-auto size-3.5 text-muted-foreground" />
                  </button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="start" className="w-72">
                  {accounts.data?.map((a) => (
                    <DropdownMenuItem key={a.email} onSelect={() => setFromEmail(a.email)}>
                      {isZohoProvider(a.provider) ? (
                        <ZohoLogo className="h-3 w-6 shrink-0" />
                      ) : (
                        <GoogleGLogo className="size-3.5 shrink-0" />
                      )}
                      <span className="flex-1 truncate">{a.email}</span>
                      {a.email === fromEmail && <Check className="size-4 text-primary" />}
                    </DropdownMenuItem>
                  ))}
                </DropdownMenuContent>
              </DropdownMenu>
            </Field>
          )}
          <Field label="To">
            <RecipientInput
              inputRef={toRef}
              value={to}
              onChange={setTo}
              ariaLabel="To"
              placeholder="name@example.com"
            />
            {!showCc && (
              <button
                type="button"
                className="shrink-0 rounded-full px-2 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                onClick={() => setShowCc(true)}
              >
                Cc/Bcc
              </button>
            )}
          </Field>
          {showCc && (
            <>
              <Field label="Cc">
                <RecipientInput value={cc} onChange={setCc} ariaLabel="Cc" />
              </Field>
              <Field label="Bcc">
                <RecipientInput value={bcc} onChange={setBcc} ariaLabel="Bcc" />
              </Field>
            </>
          )}
          <Field label="Subject">
            <Input value={subject} onChange={(e) => setSubject(e.target.value)} className={bare} placeholder="Subject" />
          </Field>
          {showAI && aiEnabled && (
            <AIDraftBar
              email={fromEmail}
              subject={subject}
              currentDraft={plainBody}
              threadId={draft.threadId}
              onApply={(res) => {
                setBody(res.body)
                if (res.subject) setSubject(res.subject)
                bodyRef.current?.focus()
              }}
              onClose={() => setShowAI(false)}
            />
          )}

          <RichEditor
            editorRef={bodyRef}
            value={body}
            onChange={(html) => setBody(html)}
            onPasteFiles={(files) => void onFilesSelected(files)}
            placeholder="Write your message… (⌘J for AI, drop files to attach)"
            ariaLabel="Message body"
            minHeight={180}
          />

          {attachments.length > 0 && (
            <div className="flex flex-wrap gap-1.5 border-t border-border/60 px-4 py-2">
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
          <div className="flex items-center gap-1.5 border-t px-4 py-3">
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
            <IconAction icon={Trash2} label="Discard" className="ml-auto size-8 rounded-full" onClick={discard} />
          </div>
        </>
      )}
    </div>
  )
}

export function Compose() {
  const draft = useUI((s) => s.compose)
  return draft ? <ComposeForm key={draft.key} draft={draft} /> : null
}
