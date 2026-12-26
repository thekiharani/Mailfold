import {
  type InfiniteData,
  keepPreviousData,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import { useState } from "react"
import { toast } from "sonner"
import {
  ALL_ACCOUNTS,
  api,
  type AIDraftRequest,
  type AccountSettings,
  type CreateContactPayload,
  type CreateEventPayload,
  type FullMessage,
  type MessagePage,
  type SendPayload,
  type ThreadDetail,
  type ThreadPage,
} from "@/lib/api"
import { folderById } from "@/lib/folders"
import { useUI } from "@/stores/ui"

type MessagePages = InfiniteData<MessagePage, string>
type ThreadPages = InfiniteData<ThreadPage, string>

export function folderLabel(folder: string): string {
  return folder.startsWith("label:") ? folder.slice(6) : folderById(folder).label
}

export const useProviders = () =>
  useQuery({ queryKey: ["providers"], queryFn: api.providers, staleTime: 5 * 60_000 })

export const useAccounts = () =>
  useQuery({ queryKey: ["accounts"], queryFn: api.accounts, staleTime: 5 * 60_000 })

export function useCurrentAccount() {
  const email = useUI((s) => s.account)
  const { data } = useAccounts()
  if (email === ALL_ACCOUNTS) return null
  return data?.find((a) => a.email === email) ?? (email ? { email, provider: "gmail" as const } : null)
}

/** Returns the real mailbox owning the currently selected thread (works in Unified Inbox too). */
export function useActiveThreadAccount(): string | null {
  const account = useUI((s) => s.account)
  const selectedAccount = useUI((s) => s.selectedAccount)
  const { data } = useAccounts()
  if (selectedAccount) return selectedAccount
  if (account && account !== ALL_ACCOUNTS) return account
  return data?.[0]?.email ?? null
}

export function useLabels() {
  const account = useUI((s) => s.account)
  return useQuery({
    queryKey: ["labels", account],
    queryFn: () => api.labels(account!),
    enabled: !!account,
    staleTime: 5 * 60_000,
    gcTime: 30 * 60_000,
  })
}

export function useThreads() {
  const account = useUI((s) => s.account)
  const folder = useUI((s) => s.folder)
  const query = useUI((s) => s.query)
  const unreadOnly = useUI((s) => s.unreadOnly)
  const label = query ? "" : folderLabel(folder)
  return useInfiniteQuery({
    queryKey: ["threads", account, label, query, unreadOnly],
    queryFn: ({ pageParam }) =>
      api.threads({ email: account!, label, q: query, pageToken: pageParam, unread: unreadOnly }),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_page_token || undefined,
    enabled: !!account,
    staleTime: 5 * 60_000,
    gcTime: 30 * 60_000,
    placeholderData: keepPreviousData,
  })
}

/** Flattened, de-duplicated conversation thread list for the current view. */
export function useFlatThreads() {
  const q = useThreads()
  const seen = new Set<string>()
  const threads = (q.data?.pages ?? [])
    .flatMap((p) => p.threads)
    .filter((t) => {
      const k = `${t.account ?? ""}:${t.id}`
      if (seen.has(k)) return false
      seen.add(k)
      return true
    })
  return { ...q, threads }
}

export function useThread(threadId: string | null) {
  const targetAccount = useActiveThreadAccount()
  return useQuery({
    queryKey: ["thread", targetAccount, threadId],
    queryFn: () => api.thread(targetAccount!, threadId!),
    enabled: !!targetAccount && !!threadId,
    staleTime: 30 * 60_000,
    gcTime: 60 * 60_000,
  })
}

export function usePrefetchThread() {
  const qc = useQueryClient()
  const fallback = useUI((s) => s.account)
  return (threadId: string, ownerAccount?: string) => {
    const acc = ownerAccount || (fallback !== ALL_ACCOUNTS ? fallback : null)
    if (!acc) return
    void qc.prefetchQuery({
      queryKey: ["thread", acc, threadId],
      queryFn: () => api.thread(acc, threadId),
      staleTime: 30 * 60_000,
    })
  }
}

export function useMessages() {
  const account = useUI((s) => s.account)
  const folder = useUI((s) => s.folder)
  const query = useUI((s) => s.query)
  const label = query ? "" : folderLabel(folder)
  return useInfiniteQuery({
    queryKey: ["messages", account, label, query],
    queryFn: ({ pageParam }) => api.messages({ email: account!, label, q: query, pageToken: pageParam }),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_page_token || undefined,
    enabled: !!account && account !== ALL_ACCOUNTS,
    staleTime: 5 * 60_000,
    gcTime: 30 * 60_000,
    placeholderData: keepPreviousData,
  })
}

export function useMessage(id: string | null) {
  const targetAccount = useActiveThreadAccount()
  return useQuery({
    queryKey: ["message", targetAccount, id],
    queryFn: () => api.message(targetAccount!, id!),
    enabled: !!targetAccount && !!id,
    staleTime: 30 * 60_000,
    gcTime: 60 * 60_000,
  })
}

export function useSync() {
  const qc = useQueryClient()
  const account = useUI((s) => s.account)
  return useMutation({
    mutationFn: () => api.sync(account!),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["threads"] })
      void qc.invalidateQueries({ queryKey: ["thread"] })
      void qc.invalidateQueries({ queryKey: ["labels"] })
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : "Sync failed"),
  })
}

const applyLabels = (labels: string[], add: string[], remove: string[]) => [
  ...new Set([...labels.filter((l) => !remove.includes(l)), ...add]),
]

export interface ModifyThreadsVars {
  threadIds: string[]
  targetAccount?: string
  add?: string[]
  remove?: string[]
  toastMessage?: string
}

/** Optimistically modifies one or more conversation threads, with optional Undo toast. */
export function useModifyThreads() {
  const qc = useQueryClient()
  const account = useUI((s) => s.account)
  const activeThreadAccount = useActiveThreadAccount()

  const mutation = useMutation({
    mutationFn: async (v: ModifyThreadsVars) => {
      const target = v.targetAccount || activeThreadAccount
      if (!target) throw new Error("No account selected")
      await Promise.all(
        v.threadIds.map((tid) => api.modifyThread(target, tid, v.add ?? [], v.remove ?? [])),
      )
    },
    onMutate: async (v) => {
      const target = v.targetAccount || activeThreadAccount
      const add = v.add ?? []
      const remove = v.remove ?? []
      await qc.cancelQueries({ queryKey: ["threads"] })
      const lists = qc.getQueriesData<ThreadPages>({ queryKey: ["threads"] })
      const details = v.threadIds.map(
        (tid) => [tid, qc.getQueryData<ThreadDetail>(["thread", target, tid])] as const,
      )

      for (const [key, data] of lists) {
        if (!data) continue
        const [, listAcc, label, search, unreadOnly] = key as [string, string, string, string, boolean]
        if (listAcc !== ALL_ACCOUNTS && listAcc !== target) continue
        qc.setQueryData<ThreadPages>(key, {
          ...data,
          pages: data.pages.map((p) => ({
            ...p,
            threads: p.threads.flatMap((t) => {
              if (!v.threadIds.includes(t.id)) return [t]
              if (t.account && target && t.account !== target) return [t]
              const nextLabels = applyLabels(t.label_ids, add, remove)
              if (label && !search && !nextLabels.includes(label)) return []
              if (!label && !search && (add.includes("TRASH") || add.includes("SPAM"))) return []
              if (unreadOnly && remove.includes("UNREAD")) return []
              return [
                {
                  ...t,
                  label_ids: nextLabels,
                  has_unread: nextLabels.includes("UNREAD"),
                  has_starred: nextLabels.includes("STARRED"),
                },
              ]
            }),
          })),
        })
      }

      for (const [tid, detail] of details) {
        if (!detail) continue
        const nextThreadLabels = applyLabels(detail.label_ids, add, remove)
        qc.setQueryData<ThreadDetail>(["thread", target, tid], {
          ...detail,
          label_ids: nextThreadLabels,
          messages: detail.messages.map((m) => ({
            ...m,
            label_ids: applyLabels(m.label_ids, add, remove),
          })),
        })
      }

      const ui = useUI.getState()
      if (ui.selectedId && v.threadIds.includes(ui.selectedId)) {
        const label = ui.query ? "" : folderLabel(ui.folder)
        const removedFromFolder =
          (label && !ui.query && remove.includes(label)) ||
          add.includes("TRASH") ||
          add.includes("SPAM") ||
          (ui.unreadOnly && remove.includes("UNREAD"))
        if (removedFromFolder) {
          const activeEntry = lists.find(
            ([key]) => {
              const [, listAcc, listLabel, listQuery, listUnread] = key as [
                string,
                string | null,
                string,
                string,
                boolean,
              ]
              return (
                listAcc === ui.account &&
                listLabel === label &&
                listQuery === ui.query &&
                listUnread === ui.unreadOnly
              )
            },
          )
          const flat = (activeEntry?.[1]?.pages ?? []).flatMap((p) => p.threads)
          const idx = flat.findIndex((t) => t.id === ui.selectedId)
          const surviving = flat.filter((t) => !v.threadIds.includes(t.id))
          if (surviving.length > 0 && idx !== -1) {
            const next = surviving[Math.min(idx, surviving.length - 1)]
            ui.select(next.id, next.account)
          } else {
            ui.select(null)
          }
        }
      }
      ui.setChecked(ui.checked.filter((c) => !v.threadIds.includes(c)))
      return { lists, details, target }
    },
    onError: (err, _v, ctx) => {
      ctx?.lists.forEach(([key, data]) => qc.setQueryData(key, data))
      ctx?.details.forEach(([tid, d]) => qc.setQueryData(["thread", ctx.target, tid], d))
      toast.error(err instanceof Error ? err.message : "Action failed")
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["labels"] })
    },
  })

  return (v: ModifyThreadsVars) => {
    const resolved = { ...v, targetAccount: v.targetAccount || activeThreadAccount || account || undefined }
    mutation.mutate(resolved, {
      onSuccess: () => {
        if (!v.toastMessage) return
        toast(v.toastMessage, {
          action: {
            label: "Undo",
            onClick: () => {
              mutation.mutate({
                threadIds: resolved.threadIds,
                targetAccount: resolved.targetAccount,
                add: v.remove,
                remove: v.add,
              })
              void qc.invalidateQueries({ queryKey: ["threads"] })
              void qc.invalidateQueries({ queryKey: ["thread"] })
            },
          },
        })
      },
    })
  }
}

export interface ModifyVars {
  ids: string[]
  threadId?: string
  targetAccount?: string
  add?: string[]
  remove?: string[]
  toastMessage?: string
}

/** Optimistically modifies specific message IDs (used for per-message star/read inside a thread). */
export function useModify() {
  const qc = useQueryClient()
  const activeThreadAccount = useActiveThreadAccount()

  const mutation = useMutation({
    mutationFn: (v: ModifyVars) => {
      const target = v.targetAccount || activeThreadAccount
      if (!target) throw new Error("No account selected")
      return api.modify(target, v.ids, v.add ?? [], v.remove ?? [])
    },
    onMutate: async (v) => {
      const target = v.targetAccount || activeThreadAccount
      const add = v.add ?? []
      const remove = v.remove ?? []
      const threadLists = qc.getQueriesData<ThreadPages>({ queryKey: ["threads"] })
      const msgLists = qc.getQueriesData<MessagePages>({ queryKey: ["messages", target] })
      const prevThread = v.threadId
        ? qc.getQueryData<ThreadDetail>(["thread", target, v.threadId])
        : undefined
      const prevMsgs = v.ids.map(
        (id) => [id, qc.getQueryData<FullMessage>(["message", target, id])] as const,
      )

      if (v.threadId && prevThread) {
        const updatedMessages = prevThread.messages.map((m) =>
          v.ids.includes(m.id) ? { ...m, label_ids: applyLabels(m.label_ids, add, remove) } : m,
        )
        const union = [...new Set(updatedMessages.flatMap((m) => m.label_ids))]
        qc.setQueryData<ThreadDetail>(["thread", target, v.threadId], {
          ...prevThread,
          label_ids: union,
          messages: updatedMessages,
        })

        for (const [key, data] of threadLists) {
          if (!data) continue
          const [, listAcc] = key as [string, string]
          if (listAcc !== ALL_ACCOUNTS && listAcc !== target) continue
          qc.setQueryData<ThreadPages>(key, {
            ...data,
            pages: data.pages.map((p) => ({
              ...p,
              threads: p.threads.map((t) =>
                t.id === v.threadId && (!t.account || t.account === target)
                  ? {
                      ...t,
                      label_ids: union,
                      has_unread: union.includes("UNREAD"),
                      has_starred: union.includes("STARRED"),
                    }
                  : t,
              ),
            })),
          })
        }
      }

      for (const [key, data] of msgLists) {
        if (!data) continue
        qc.setQueryData<MessagePages>(key, {
          ...data,
          pages: data.pages.map((p) => ({
            ...p,
            messages: p.messages.map((m) =>
              v.ids.includes(m.id) ? { ...m, label_ids: applyLabels(m.label_ids, add, remove) } : m,
            ),
          })),
        })
      }
      return { threadLists, msgLists, prevThread, prevMsgs, target }
    },
    onError: (err, v, ctx) => {
      ctx?.threadLists.forEach(([key, data]) => qc.setQueryData(key, data))
      ctx?.msgLists.forEach(([key, data]) => qc.setQueryData(key, data))
      if (v.threadId && ctx?.prevThread) {
        qc.setQueryData(["thread", ctx.target, v.threadId], ctx.prevThread)
      }
      ctx?.prevMsgs.forEach(([id, d]) => qc.setQueryData(["message", ctx.target, id], d))
      toast.error(err instanceof Error ? err.message : "Action failed")
    },
    onSettled: () => void qc.invalidateQueries({ queryKey: ["labels"] }),
  })

  return (v: ModifyVars) => {
    const resolved = { ...v, targetAccount: v.targetAccount || activeThreadAccount || undefined }
    mutation.mutate(resolved, {
      onSuccess: () => {
        if (!v.toastMessage) return
        toast(v.toastMessage, {
          action: {
            label: "Undo",
            onClick: () => {
              mutation.mutate({
                ids: resolved.ids,
                threadId: resolved.threadId,
                targetAccount: resolved.targetAccount,
                add: v.remove,
                remove: v.add,
              })
              void qc.invalidateQueries({ queryKey: ["threads"] })
            },
          },
        })
      },
    })
  }
}

export function useDisconnectAccount() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (email: string) => api.disconnectAccount(email),
    onSuccess: async (_res, email) => {
      toast.success(`Disconnected ${email}`)
      useUI.getState().clearPrivateData()
      qc.removeQueries({ queryKey: ["account-settings", email] })
      qc.removeQueries({ queryKey: ["labels", email] })
      qc.removeQueries({ queryKey: ["threads", email] })
      qc.removeQueries({ queryKey: ["thread", email] })
      qc.removeQueries({ queryKey: ["messages", email] })
      qc.removeQueries({ queryKey: ["message", email] })
      await qc.invalidateQueries({ queryKey: ["accounts"] })
      const remaining = qc.getQueryData<{ email: string }[]>(["accounts"]) ?? []
      const next = remaining.find((a) => a.email !== email)?.email ?? ""
      useUI.getState().setAccount(next)
      if (!next) {
        location.assign("/")
      }
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : "Failed to disconnect account"),
  })
}

export interface SendOptions {
  targetAccount?: string
  onSuccess?: () => void
  onUndo?: () => void
}

const UNDO_SEND_DELAY_MS = 5000

/**
 * Sends a message with a 5-second Undo Send window.
 * Closes the composer immediately and commits the API call after 5s unless cancelled.
 */
export function useSend() {
  const qc = useQueryClient()
  const activeAccount = useActiveThreadAccount()
  const [isPending, setIsPending] = useState(false)

  const mutate = (p: SendPayload, opts?: SendOptions) => {
    const target = opts?.targetAccount || activeAccount
    if (!target) {
      toast.error("No account selected")
      return
    }
    setIsPending(true)
    const ui = useUI.getState()
    ui.closeCompose()
    ui.closeReply()
    opts?.onSuccess?.()

    let cancelled = false
    let toastId: string | number = ""

    const timer = window.setTimeout(async () => {
      if (cancelled) return
      try {
        const res = await api.send(target, p)
        const tid = res.thread_id || p.thread_id
        if (tid) void qc.invalidateQueries({ queryKey: ["thread", target, tid] })
        void qc.invalidateQueries({ queryKey: ["threads"] })
        void qc.invalidateQueries({ queryKey: ["labels"] })
        toast.success("Message sent", { id: toastId })
      } catch (e) {
        toast.error(e instanceof Error ? e.message : "Failed to send", { id: toastId })
        opts?.onUndo?.()
      } finally {
        setIsPending(false)
      }
    }, UNDO_SEND_DELAY_MS)

    toastId = toast("Sending message…", {
      duration: UNDO_SEND_DELAY_MS + 500,
      action: {
        label: "Undo",
        onClick: () => {
          cancelled = true
          window.clearTimeout(timer)
          setIsPending(false)
          toast.info("Send cancelled", { id: toastId })
          opts?.onUndo?.()
        },
      },
    })
  }

  return { mutate, isPending }
}

export function useAccountSettings(email: string | null) {
  return useQuery({
    queryKey: ["account-settings", email],
    queryFn: () => api.accountSettings(email!),
    enabled: !!email && email !== ALL_ACCOUNTS,
    staleTime: 5 * 60_000,
  })
}

export function useUpdateAccountSettings() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ email, ...settings }: AccountSettings & { ai_consent?: string }) =>
      api.updateAccountSettings(email, settings),
    onSuccess: (res) => {
      qc.setQueryData(["account-settings", res.email], res)
      toast.success("Account settings saved")
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : "Failed to save settings"),
  })
}

export function useAISummarize() {
  return useMutation({
    mutationFn: (v: { email: string; threadId: string; force?: boolean }) =>
      api.aiSummarize(v.email, v.threadId, v.force),
    onError: (e) => toast.error(e instanceof Error ? e.message : "Failed to summarize thread"),
  })
}

export function useAIReplies() {
  return useMutation({
    mutationFn: (v: { email: string; threadId: string; force?: boolean }) =>
      api.aiReplies(v.email, v.threadId, v.force),
    onError: (e) => toast.error(e instanceof Error ? e.message : "Failed to generate replies"),
  })
}

export function useAIDraft() {
  return useMutation({
    mutationFn: (v: { email: string; req: AIDraftRequest }) => api.aiDraft(v.email, v.req),
    onError: (e) => toast.error(e instanceof Error ? e.message : "Failed to draft email"),
  })
}

export function useCalendarEvents(email: string) {
  return useQuery({
    queryKey: ["calendar", email],
    queryFn: () => api.calendarEvents(email),
    enabled: !!email,
    staleTime: 2 * 60_000,
  })
}

export function useCreateCalendarEvent() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { email: string; payload: CreateEventPayload }) =>
      api.createCalendarEvent(v.email, v.payload),
    onSuccess: () => {
      toast.success("Event added to Calendar")
      void qc.invalidateQueries({ queryKey: ["calendar"] })
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : "Failed to create event"),
  })
}

export function useDeleteCalendarEvent() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { email: string; eventId: string }) => api.deleteCalendarEvent(v.email, v.eventId),
    onSuccess: () => {
      toast.success("Event deleted")
      void qc.invalidateQueries({ queryKey: ["calendar"] })
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : "Failed to delete event"),
  })
}

export function useSyncCalendar() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (email: string) => api.syncCalendar(email),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["calendar"] }),
    onError: (e) => toast.error(e instanceof Error ? e.message : "Calendar sync failed"),
  })
}

export function useContacts(email: string, query: string) {
  return useQuery({
    queryKey: ["contacts", email, query],
    queryFn: () => api.contacts(email, query),
    enabled: !!email,
    staleTime: 2 * 60_000,
  })
}

export function useCreateContact() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { email: string; payload: CreateContactPayload }) =>
      api.createContact(v.email, v.payload),
    onSuccess: () => {
      toast.success("Contact saved")
      void qc.invalidateQueries({ queryKey: ["contacts"] })
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : "Failed to create contact"),
  })
}

export function useDeleteContact() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { email: string; resourceName: string }) => api.deleteContact(v.email, v.resourceName),
    onSuccess: () => {
      toast.success("Contact deleted")
      void qc.invalidateQueries({ queryKey: ["contacts"] })
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : "Failed to delete contact"),
  })
}

export function useSyncContacts() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (email: string) => api.syncContacts(email),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["contacts"] }),
    onError: (e) => toast.error(e instanceof Error ? e.message : "Contacts sync failed"),
  })
}
