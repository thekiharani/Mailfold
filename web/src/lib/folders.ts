import {
  Archive,
  File,
  Inbox,
  Mail,
  OctagonAlert,
  Send,
  Star,
  Trash2,
  type LucideIcon,
} from "lucide-react"

export interface Folder {
  id: string
  /** Gmail label id; empty means "all mail". */
  label: string
  name: string
  icon: LucideIcon
}

export const FOLDERS: Folder[] = [
  { id: "inbox", label: "INBOX", name: "Inbox", icon: Inbox },
  { id: "starred", label: "STARRED", name: "Starred", icon: Star },
  { id: "sent", label: "SENT", name: "Sent", icon: Send },
  { id: "drafts", label: "DRAFT", name: "Drafts", icon: File },
  { id: "all", label: "", name: "All mail", icon: Archive },
  { id: "spam", label: "SPAM", name: "Spam", icon: OctagonAlert },
  { id: "trash", label: "TRASH", name: "Trash", icon: Trash2 },
]

export const folderById = (id: string): Folder =>
  FOLDERS.find((f) => f.id === id) ?? { id, label: id, name: id, icon: Mail }

export const SYSTEM_LABELS = new Set([
  "INBOX", "STARRED", "SENT", "DRAFT", "SPAM", "TRASH", "UNREAD", "IMPORTANT",
  "CHAT", "CATEGORY_PERSONAL", "CATEGORY_SOCIAL", "CATEGORY_PROMOTIONS",
  "CATEGORY_UPDATES", "CATEGORY_FORUMS",
])
