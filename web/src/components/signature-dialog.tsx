import { Loader2, PenLine, X } from "lucide-react"
import { useEffect, useState } from "react"
import { Button } from "@/components/ui/button"
import { useAccountSettings, useActiveThreadAccount, useProviders, useUpdateAccountSettings } from "@/hooks/queries"
import { useUI } from "@/stores/ui"

export function SignatureDialog() {
  const open = useUI((s) => s.signatureOpen)
  const setOpen = useUI((s) => s.setSignatureOpen)
  const email = useActiveThreadAccount()
  const settings = useAccountSettings(open ? email : null)
  const update = useUpdateAccountSettings()
  const provider = useProviders().data
  const [aiEnabled, setAIEnabled] = useState(false)

  const [enabled, setEnabled] = useState(false)
  const [text, setText] = useState("")

  useEffect(() => {
    if (settings.data) {
      setEnabled(settings.data.signature_enabled)
      setText(settings.data.signature_text)
      setAIEnabled(settings.data.ai_enabled)
    }
  }, [settings.data, open])

  if (!open || !email) return null

  const save = () => {
    update.mutate(
      { email, signature_text: text, signature_enabled: enabled, ai_enabled: aiEnabled, ai_consent: provider?.ai_consent },
      { onSuccess: () => setOpen(false) },
    )
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/45 p-4 backdrop-blur-[1px]"
      onMouseDown={() => setOpen(false)}
    >
      <div
        role="dialog"
        aria-label="Account settings"
        onMouseDown={(e) => e.stopPropagation()}
        className="w-full max-w-md overflow-hidden rounded-2xl border border-border bg-card shadow-2xl"
      >
        <div className="flex items-center gap-2 border-b px-5 py-3.5">
          <PenLine className="size-4 text-primary" />
          <div className="min-w-0 flex-1">
            <h2 className="text-sm font-semibold text-foreground">Account settings</h2>
            <p className="truncate text-xs text-muted-foreground">{email}</p>
          </div>
          <button
            type="button"
            aria-label="Close"
            onClick={() => setOpen(false)}
            className="rounded-full p-1.5 text-muted-foreground hover:bg-accent hover:text-foreground"
          >
            <X className="size-4" />
          </button>
        </div>

        <div className="space-y-4 p-5">
          <label className="flex cursor-pointer items-center justify-between gap-3 rounded-xl border border-border/70 bg-muted/35 px-3.5 py-2.5 text-sm">
            <span>Append signature automatically</span>
            <input
              type="checkbox"
              checked={enabled}
              onChange={(e) => setEnabled(e.target.checked)}
              className="size-4 accent-primary"
            />
          </label>

          <div className="space-y-1.5">
            <label htmlFor="sig-textarea" className="text-xs font-medium text-muted-foreground">
              Signature text
            </label>
            <textarea
              id="sig-textarea"
              value={text}
              onChange={(e) => setText(e.target.value)}
              rows={5}
              placeholder={"Kind regards,\nYour Name\nhttps://example.com"}
              className="w-full resize-none rounded-xl border border-border bg-background p-3 text-sm leading-relaxed text-foreground outline-none focus:border-primary/50 focus:ring-2 focus:ring-ring/20"
            />
          </div>
          {provider?.ai && (
            <label className="flex items-start gap-3 rounded-xl border p-3 text-sm">
              <input
                type="checkbox"
                checked={aiEnabled}
                onChange={(e) => setAIEnabled(e.target.checked)}
                className="mt-1 size-4 accent-primary"
              />
              <span>
                Enable AI for this account
                <span className="mt-1 block break-words text-xs text-muted-foreground">
                  Summaries, replies and drafts send message text, recipient details and drafts to
                  {" "}{provider.ai_provider} ({provider.ai_endpoint}) using {provider.ai_model}.
                </span>
              </span>
            </label>
          )}
        </div>

        <div className="flex items-center justify-end gap-2 border-t px-5 py-3">
          <Button variant="ghost" className="rounded-full" onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button className="rounded-full px-5" disabled={!settings.data || update.isPending} onClick={save}>
            {update.isPending && <Loader2 className="size-4 animate-spin" />}
            Save settings
          </Button>
        </div>
      </div>
    </div>
  )
}
