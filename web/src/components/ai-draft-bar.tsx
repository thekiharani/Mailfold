import { Loader2, Sparkles, X } from "lucide-react"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useAIDraft } from "@/hooks/queries"

const QUICK_PROMPTS = [
  "Polish & tighten",
  "Make warmer",
  "Decline politely",
  "Follow up",
]

export function AIDraftBar({
  email,
  subject,
  currentDraft,
  threadId,
  onApply,
  onClose,
}: {
  email: string
  subject?: string
  currentDraft?: string
  threadId?: string
  onApply: (draft: { subject: string; body: string }) => void
  onClose: () => void
}) {
  const [instruction, setInstruction] = useState("")
  const draft = useAIDraft()

  const run = (prompt: string) => {
    const clean = prompt.trim()
    if (!clean || draft.isPending) return
    draft.mutate(
      {
        email,
        req: {
          instruction: clean,
          subject,
          current_draft: currentDraft,
          thread_id: threadId,
        },
      },
      {
        onSuccess: (res) => {
          onApply({ subject: res.subject, body: res.body })
          onClose()
        },
      },
    )
  }

  return (
    <div className="space-y-2 border-b border-border/70 bg-primary/[0.04] px-3 py-2.5">
      <div className="flex items-center gap-2">
        <Sparkles className="size-3.5 shrink-0 text-primary" />
        <Input
          autoFocus
          value={instruction}
          onChange={(e) => setInstruction(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault()
              run(instruction)
            } else if (e.key === "Escape") {
              e.stopPropagation()
              onClose()
            }
          }}
          placeholder="Tell AI what to write or rewrite… (e.g. confirm Tuesday 10am)"
          className="h-8 flex-1 rounded-full bg-background px-3 text-xs"
        />
        <Button
          size="sm"
          className="h-8 rounded-full px-3.5 text-xs"
          disabled={!instruction.trim() || draft.isPending}
          onClick={() => run(instruction)}
        >
          {draft.isPending ? <Loader2 className="size-3.5 animate-spin" /> : "Draft"}
        </Button>
        <button
          type="button"
          aria-label="Close AI assistant"
          onClick={onClose}
          className="rounded-full p-1 text-muted-foreground hover:bg-accent hover:text-foreground"
        >
          <X className="size-3.5" />
        </button>
      </div>
      <div className="flex flex-wrap gap-1.5 pl-5">
        {QUICK_PROMPTS.map((q) => (
          <button
            key={q}
            type="button"
            disabled={draft.isPending}
            onClick={() => run(q)}
            className="rounded-full border border-border/80 bg-background px-2.5 py-0.5 text-[11px] font-medium text-muted-foreground transition-colors hover:border-primary/40 hover:text-foreground disabled:opacity-50"
          >
            {q}
          </button>
        ))}
      </div>
    </div>
  )
}
