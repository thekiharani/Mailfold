import { useQueryClient } from "@tanstack/react-query"
import { useEffect } from "react"
import { ALL_ACCOUNTS } from "@/lib/api"
import { useUI } from "@/stores/ui"

/**
 * Subscribes to server-sent sync events (single account or Unified Inbox __all__)
 * so the inbox and unread badges update live without polling.
 */
export function useMailEvents() {
  const account = useUI((s) => s.account)
  const qc = useQueryClient()

  useEffect(() => {
    if (!account) return

    const url = `/api/gmail/events?email=${encodeURIComponent(account)}`
    const es = new EventSource(url)

    const onMessages = () => {
      if (account === ALL_ACCOUNTS) {
        void qc.invalidateQueries({ queryKey: ["threads"] })
        void qc.invalidateQueries({ queryKey: ["thread"] })
      } else {
        void qc.invalidateQueries({ queryKey: ["threads", account] })
        void qc.invalidateQueries({ queryKey: ["thread", account] })
        void qc.invalidateQueries({ queryKey: ["messages", account] })
      }
    }
    const onLabels = () => {
      if (account === ALL_ACCOUNTS) {
        void qc.invalidateQueries({ queryKey: ["labels"] })
      } else {
        void qc.invalidateQueries({ queryKey: ["labels", account] })
      }
    }

    const onCalendar = () => {
      void qc.invalidateQueries({ queryKey: ["calendar"] })
    }
    const onContacts = () => {
      void qc.invalidateQueries({ queryKey: ["contacts"] })
    }

    es.addEventListener("messages_changed", onMessages)
    es.addEventListener("labels_changed", onLabels)
    es.addEventListener("calendar_changed", onCalendar)
    es.addEventListener("contacts_changed", onContacts)

    return () => {
      es.removeEventListener("messages_changed", onMessages)
      es.removeEventListener("labels_changed", onLabels)
      es.removeEventListener("calendar_changed", onCalendar)
      es.removeEventListener("contacts_changed", onContacts)
      es.close()
    }
  }, [account, qc])
}
