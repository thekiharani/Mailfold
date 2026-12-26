import type { SendAttachment } from "@/lib/api"

export const MAX_TOTAL_ATTACHMENT_BYTES = 10 * 1024 * 1024 // 10 MiB raw

export interface PendingAttachment extends SendAttachment {
  id: string
  size: number
}

function fileToBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      const result = typeof reader.result === "string" ? reader.result : ""
      const comma = result.indexOf(",")
      resolve(comma >= 0 ? result.slice(comma + 1) : result)
    }
    reader.onerror = () => reject(reader.error ?? new Error(`Failed to read ${file.name}`))
    reader.readAsDataURL(file)
  })
}

export async function readAttachments(
  files: FileList | File[],
  existing: PendingAttachment[],
): Promise<{ added: PendingAttachment[]; error?: string }> {
  const list = Array.from(files)
  let total = existing.reduce((sum, a) => sum + a.size, 0)
  const added: PendingAttachment[] = []

  for (const file of list) {
    if (total + file.size > MAX_TOTAL_ATTACHMENT_BYTES) {
      return { added, error: `Attachments exceed the 10 MB limit (${file.name})` }
    }
    const data = await fileToBase64(file)
    total += file.size
    added.push({
      id: `${file.name}-${file.size}-${file.lastModified}-${Math.random().toString(36).slice(2, 8)}`,
      filename: file.name,
      mime_type: file.type || "application/octet-stream",
      data,
      size: file.size,
    })
  }
  return { added }
}
