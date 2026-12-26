import { Download, ExternalLink } from "lucide-react"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { api, type Attachment } from "@/lib/api"
import { bytes } from "@/lib/format"

const PREVIEW_IMAGE_RE = /^image\/(png|jpe?g|gif|webp)$/i
const PREVIEW_EXT_IMAGE_RE = /\.(png|jpe?g|gif|webp)$/i
const PREVIEW_PDF_RE = /^application\/pdf$/i
const PREVIEW_EXT_PDF_RE = /\.pdf$/i

export function isPreviewableAttachment(att: Attachment): "image" | "pdf" | null {
  const mime = (att.mime_type || "").split(";")[0].trim()
  if (PREVIEW_IMAGE_RE.test(mime) || (!mime && PREVIEW_EXT_IMAGE_RE.test(att.filename))) return "image"
  if (PREVIEW_PDF_RE.test(mime) || (!mime && PREVIEW_EXT_PDF_RE.test(att.filename))) return "pdf"
  return null
}

export function AttachmentPreview({
  account,
  messageId,
  attachment,
  onClose,
}: {
  account: string
  messageId: string
  attachment: Attachment | null
  onClose: () => void
}) {
  if (!attachment) return null
  const kind = isPreviewableAttachment(attachment)
  const inlineUrl = api.attachmentUrl(account, messageId, attachment, true)
  const downloadUrl = api.attachmentUrl(account, messageId, attachment, false)

  return (
    <Dialog open={true} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="flex max-h-[90dvh] flex-col gap-3 sm:max-w-4xl">
        <DialogHeader className="flex-row items-center justify-between gap-3 space-y-0 pr-8">
          <div className="min-w-0">
            <DialogTitle className="truncate text-sm">{attachment.filename}</DialogTitle>
            <DialogDescription className="text-xs tabular-nums">
              {attachment.mime_type || "File"} · {bytes(attachment.size)}
            </DialogDescription>
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            <Button variant="outline" size="sm" className="h-8 gap-1.5 rounded-full text-xs" asChild>
              <a href={inlineUrl} target="_blank" rel="noopener noreferrer">
                <ExternalLink className="size-3.5" />
                Open
              </a>
            </Button>
            <Button size="sm" className="h-8 gap-1.5 rounded-full text-xs" asChild>
              <a href={downloadUrl} download={attachment.filename}>
                <Download className="size-3.5" />
                Download
              </a>
            </Button>
          </div>
        </DialogHeader>

        <div className="flex min-h-[24rem] flex-1 items-center justify-center overflow-auto rounded-xl border bg-muted/35 p-2">
          {kind === "image" ? (
            <img
              src={inlineUrl}
              alt={attachment.filename}
              className="max-h-[70dvh] max-w-full rounded-lg object-contain"
            />
          ) : kind === "pdf" ? (
            <iframe
              src={inlineUrl}
              title={attachment.filename}
              className="h-[72dvh] w-full rounded-lg border-0 bg-white"
            />
          ) : (
            <p className="text-sm text-muted-foreground">Preview unavailable for this file type.</p>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
