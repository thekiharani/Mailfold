export interface Message {
  id: string
  thread_id: string
  from?: string
  to?: string
  subject?: string
  date?: string
  snippet?: string
  label_ids: string[]
  internal_date?: number
}

export interface Attachment {
  id: string
  filename: string
  mime_type: string
  size: number
}

export interface FullMessage extends Message {
  cc?: string
  bcc?: string
  reply_to?: string
  message_id?: string
  references?: string
  html?: string
  text?: string
  attachments: Attachment[]
}

export interface MessagePage {
  email: string
  next_page_token: string
  result_size_estimate: number
  messages: Message[]
}

export interface ThreadSummary {
  id: string
  latest_msg_id: string
  message_ids: string[]
  message_count: number
  participants: string[]
  to?: string
  subject?: string
  snippet?: string
  internal_date: number
  label_ids: string[]
  has_unread: boolean
  has_starred: boolean
  account?: string
  provider?: Provider
}

export interface ThreadPage {
  email: string
  next_page_token: string
  result_size_estimate: number
  threads: ThreadSummary[]
}

export interface ThreadDetail {
  id: string
  subject: string
  label_ids: string[]
  messages: FullMessage[]
}

export interface Label {
  id: string
  name: string
  type: string
  messages_total: number
  messages_unread: number
  threads_unread: number
}

export const ALL_ACCOUNTS = "__all__"

export type Provider = "gmail" | "zoho"

export interface AccountItem {
  email: string
  provider: Provider
}

export interface ProvidersInfo {
  google: boolean
  zoho: boolean
  ai: boolean
  ai_provider?: string
  ai_model?: string
  ai_endpoint?: string
  ai_consent?: string
}

export interface AccountSettings {
  email: string
  signature_text: string
  signature_enabled: boolean
  ai_enabled: boolean
}

export interface ContactSuggestion {
  name: string
  email: string
}

export interface AISummary {
  summary: string
  key_points: string[]
  action_items: string[]
  cached: boolean
  model: string
}

export interface AIReplies {
  replies: string[]
  cached: boolean
  model: string
}

export interface AIDraftRequest {
  instruction: string
  subject?: string
  current_draft?: string
  thread_id?: string
}

export interface AIDraftResponse {
  subject: string
  body: string
  model: string
}

export interface CalendarAttendee {
  email: string
  name?: string
  response_status?: string
}

export interface CalendarEvent {
  id: string
  account?: string
  summary?: string
  description?: string
  location?: string
  start?: string
  end?: string
  all_day?: boolean
  status?: string
  html_link?: string
  hangout_link?: string
  attendees?: CalendarAttendee[]
}

export interface CreateEventPayload {
  summary: string
  description?: string
  location?: string
  start: string
  end?: string
  all_day?: boolean
  attendees?: string[]
}

export interface ContactItem {
  id?: string
  account?: string
  name?: string
  email?: string
  phone?: string
  organization?: string
  photo_url?: string
}

export interface CreateContactPayload {
  name?: string
  email?: string
  phone?: string
  organization?: string
}

export interface SendAttachment {
  filename: string
  mime_type: string
  data: string // base64-encoded file bytes
}

export interface SendPayload {
  to: string
  cc?: string
  bcc?: string
  subject: string
  text: string
  html: string
  thread_id?: string
  in_reply_to?: string
  references?: string
  reply_to_msg_id?: string
  action?: "reply" | "replyall" | "forward"
  attachments?: SendAttachment[]
}

export class ApiError extends Error {
  constructor(
    message: string,
    public status: number,
  ) {
    super(message)
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: { "Content-Type": "application/json", ...init?.headers },
  })
  if (!res.ok) {
    let msg = res.statusText
    try {
      msg = ((await res.json()) as { error?: string }).error ?? msg
    } catch {
      /* non-JSON error body */
    }
    throw new ApiError(msg, res.status)
  }
  return (await res.json()) as T
}

const q = (params: Record<string, string | string[] | number | undefined>) => {
  const sp = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === "") continue
    if (Array.isArray(v)) v.forEach((x) => sp.append(k, x))
    else sp.set(k, String(v))
  }
  return sp.toString()
}

export const api = {
  providers: () => request<ProvidersInfo>("/api/providers"),

  accounts: () =>
    request<{ accounts: string[]; items?: AccountItem[] }>("/api/accounts").then((r) =>
      r.items && r.items.length > 0
        ? r.items
        : r.accounts.map((email): AccountItem => ({ email, provider: "gmail" })),
    ),

  disconnectAccount: (email: string) =>
    request<{ status: string }>(`/api/accounts?${q({ email })}`, { method: "DELETE" }),

  accountSettings: (email: string) =>
    request<AccountSettings>(`/api/accounts/settings?${q({ email })}`),

  updateAccountSettings: (email: string, s: Omit<AccountSettings, "email"> & { ai_consent?: string }) =>
    request<AccountSettings>(`/api/accounts/settings?${q({ email })}`, {
      method: "PUT",
      body: JSON.stringify(s),
    }),

  suggestContacts: (query: string, email?: string, limit = 8) =>
    request<{ contacts: ContactSuggestion[] }>(
      `/api/contacts/suggest?${q({ q: query, email, limit })}`,
    ).then((r) => r.contacts),

  aiSummarize: (email: string, threadId: string, force = false) =>
    request<AISummary>(`/api/ai/summarize?${q({ email })}`, {
      method: "POST",
      body: JSON.stringify({ thread_id: threadId, force }),
    }),

  aiReplies: (email: string, threadId: string, force = false) =>
    request<AIReplies>(`/api/ai/replies?${q({ email })}`, {
      method: "POST",
      body: JSON.stringify({ thread_id: threadId, force }),
    }),

  aiDraft: (email: string, body: AIDraftRequest) =>
    request<AIDraftResponse>(`/api/ai/draft?${q({ email })}`, {
      method: "POST",
      body: JSON.stringify(body),
    }),

  labels: (email: string) =>
    request<{ labels: Label[] }>(`/api/gmail/labels?${q({ email })}`).then((r) => r.labels),

  threads: (p: { email: string; label?: string; q?: string; pageToken?: string; limit?: number; unread?: boolean }) =>
    request<ThreadPage>(
      `/api/gmail/threads?${q({
        email: p.email,
        label: p.label ? [p.label] : undefined,
        q: p.q,
        page_token: p.pageToken,
        limit: p.limit ?? 30,
        unread: p.unread ? "true" : undefined,
      })}`,
    ),

  thread: (email: string, threadId: string) =>
    request<ThreadDetail>(`/api/gmail/threads/${encodeURIComponent(threadId)}?${q({ email })}`),

  modifyThread: (email: string, threadId: string, add: string[], remove: string[]) =>
    request<{ status: string }>(`/api/gmail/threads/${encodeURIComponent(threadId)}/modify?${q({ email })}`, {
      method: "POST",
      body: JSON.stringify({ add_label_ids: add, remove_label_ids: remove }),
    }),

  trashThread: (email: string, threadId: string, restore = false) =>
    request<{ status: string }>(
      `/api/gmail/threads/${encodeURIComponent(threadId)}/trash?${q({ email, restore: restore ? "true" : undefined })}`,
      { method: "POST" },
    ),

  messages: (p: { email: string; label?: string; q?: string; pageToken?: string; limit?: number }) =>
    request<MessagePage>(
      `/api/gmail?${q({
        email: p.email,
        label: p.label ? [p.label] : undefined,
        q: p.q,
        page_token: p.pageToken,
        limit: p.limit ?? 30,
      })}`,
    ),

  message: (email: string, id: string) =>
    request<FullMessage>(`/api/gmail/messages/${encodeURIComponent(id)}?${q({ email })}`),

  modify: (email: string, ids: string[], add: string[], remove: string[]) =>
    request<{ status: string }>(`/api/gmail/messages/modify?${q({ email })}`, {
      method: "POST",
      body: JSON.stringify({ ids, add_label_ids: add, remove_label_ids: remove }),
    }),

  send: (email: string, payload: SendPayload) =>
    request<{ status: string; id: string; thread_id: string }>(`/api/gmail/send?${q({ email })}`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),

  sync: (email: string) =>
    request<{ status: string }>(`/api/gmail/sync?${q({ email })}`, {
      method: "POST",
    }),

  attachmentUrl: (email: string, msgId: string, att: Attachment, inline = false) =>
    `/api/gmail/messages/${encodeURIComponent(msgId)}/attachments/${encodeURIComponent(att.id)}?${q({
      email,
      filename: att.filename,
      inline: inline ? "true" : undefined,
    })}`,

  calendarEvents: (email: string, limit = 100) =>
    request<{ email: string; events: CalendarEvent[] }>(`/api/calendar?${q({ email, limit })}`).then(
      (r) => r.events ?? [],
    ),

  createCalendarEvent: (email: string, payload: CreateEventPayload) =>
    request<CalendarEvent>(`/api/calendar?${q({ email })}`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),

  deleteCalendarEvent: (email: string, eventId: string) =>
    request<{ status: string }>(`/api/calendar/${encodeURIComponent(eventId)}?${q({ email })}`, {
      method: "DELETE",
    }),

  syncCalendar: (email: string) =>
    request<{ status: string }>(`/api/calendar/sync?${q({ email })}`, { method: "POST" }),

  contacts: (email: string, query = "", limit = 200) =>
    request<{ email: string; contacts: ContactItem[] }>(
      `/api/contacts?${q({ email, q: query || undefined, limit })}`,
    ).then((r) => r.contacts ?? []),

  createContact: (email: string, payload: CreateContactPayload) =>
    request<ContactItem>(`/api/contacts?${q({ email })}`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),

  deleteContact: (email: string, resourceName: string) =>
    request<{ status: string }>(`/api/contacts?${q({ email, id: resourceName })}`, {
      method: "DELETE",
    }),

  syncContacts: (email: string) =>
    request<{ status: string }>(`/api/contacts/sync?${q({ email })}`, { method: "POST" }),
}
