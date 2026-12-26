import { Building2, Check, ChevronDown, Loader2, Mail, Phone, Plus, RefreshCw, Search, Trash2, Users, X } from "lucide-react"
import { useMemo, useState } from "react"
import { ConfirmDialog } from "@/components/confirm-dialog"
import { GoogleGLogo, isZohoProvider, ZohoLogo } from "@/components/google-brand"
import { IconAction } from "@/components/icon-action"
import { SenderAvatar } from "@/components/sender-avatar"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import {
  useAccounts,
  useContacts,
  useCreateContact,
  useDeleteContact,
  useSyncContacts,
} from "@/hooks/queries"
import { ALL_ACCOUNTS, type ContactItem } from "@/lib/api"
import { useUI } from "@/stores/ui"

export function ContactsPanel({ onClose }: { onClose: () => void }) {
  const activeAccount = useUI((s) => s.account)
  const openCompose = useUI((s) => s.openCompose)
  const accounts = useAccounts()
  const allAccounts = useMemo(() => accounts.data ?? [], [accounts.data])
  const defaultScope =
    activeAccount && allAccounts.some((a) => a.email === activeAccount) ? activeAccount : ALL_ACCOUNTS
  const [scope, setScope] = useState(defaultScope)
  const [query, setQuery] = useState("")
  const [creating, setCreating] = useState(false)
  const [pendingDelete, setPendingDelete] = useState<ContactItem | null>(null)

  const [name, setName] = useState("")
  const [email, setEmail] = useState("")
  const [phone, setPhone] = useState("")
  const [organization, setOrganization] = useState("")
  const [targetEmail, setTargetEmail] = useState(allAccounts[0]?.email ?? "")

  const contacts = useContacts(allAccounts.length > 0 ? scope : "", query)
  const sync = useSyncContacts()
  const createContact = useCreateContact()
  const deleteContact = useDeleteContact()

  const targetAcct = allAccounts.find((a) => a.email === targetEmail) ?? allAccounts[0]

  const submitCreate = () => {
    const target = targetEmail || allAccounts[0]?.email
    if (!target || (!name.trim() && !email.trim() && !phone.trim()) || createContact.isPending) return
    createContact.mutate(
      {
        email: target,
        payload: {
          name: name.trim() || undefined,
          email: email.trim() || undefined,
          phone: phone.trim() || undefined,
          organization: organization.trim() || undefined,
        },
      },
      {
        onSuccess: () => {
          setCreating(false)
          setName("")
          setEmail("")
          setPhone("")
          setOrganization("")
        },
      },
    )
  }

  return (
    <aside className="flex h-full w-full shrink-0 flex-col border-l bg-card lg:w-80 xl:w-96" aria-label="Contacts">
      <header className="flex h-12 shrink-0 items-center gap-1.5 border-b px-3">
        <Users className="size-4 text-primary" />
        <h2 className="text-sm font-semibold text-foreground">Contacts</h2>
        {contacts.data && contacts.data.length > 0 && (
          <span className="text-xs text-muted-foreground tabular-nums">{contacts.data.length}</span>
        )}
        <div className="ml-auto flex items-center gap-0.5">
          {allAccounts.length > 0 && (
            <>
              <IconAction
                icon={Plus}
                label="New contact"
                className="size-7 rounded-full"
                onClick={() => {
                  setTargetEmail(scope !== ALL_ACCOUNTS ? scope : (allAccounts[0]?.email ?? ""))
                  setCreating((v) => !v)
                }}
              />
              <IconAction
                icon={RefreshCw}
                label="Sync contacts"
                className="size-7 rounded-full"
                iconClassName={sync.isPending || contacts.isFetching ? "animate-spin" : ""}
                onClick={() => sync.mutate(scope)}
              />
            </>
          )}
          <IconAction icon={X} label="Close contacts" className="size-7 rounded-full" onClick={onClose} />
        </div>
      </header>

      <div className="space-y-2 border-b p-3">
        <div className="relative flex items-center">
          <Search className="pointer-events-none absolute left-2.5 size-3.5 text-muted-foreground" />
          <Input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search contacts"
            aria-label="Search contacts"
            className="h-8 rounded-full pl-8 text-xs"
          />
        </div>
        {allAccounts.length > 1 && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <button
                type="button"
                aria-label="Filter contacts account"
                className="flex h-8 w-full items-center gap-2 rounded-lg border border-border bg-background px-2.5 text-left text-xs text-foreground outline-none hover:bg-accent/60"
              >
                <span className="flex-1 truncate">
                  {scope === ALL_ACCOUNTS ? `All contacts (${allAccounts.length})` : scope}
                </span>
                <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" />
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-72">
              <DropdownMenuItem onSelect={() => setScope(ALL_ACCOUNTS)}>
                <span className="flex-1">All contacts ({allAccounts.length})</span>
                {scope === ALL_ACCOUNTS && <Check className="size-4 text-primary" />}
              </DropdownMenuItem>
              {allAccounts.map((a) => (
                <DropdownMenuItem key={a.email} onSelect={() => setScope(a.email)}>
                  {isZohoProvider(a.provider) ? (
                    <ZohoLogo className="h-3 w-6 shrink-0" />
                  ) : (
                    <GoogleGLogo className="size-3.5 shrink-0" />
                  )}
                  <span className="flex-1 truncate">{a.email}</span>
                  {scope === a.email && <Check className="size-4 text-primary" />}
                </DropdownMenuItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </div>

      {creating && allAccounts.length > 0 && (
        <div className="space-y-2 border-b bg-muted/25 p-3">
          {allAccounts.length > 1 && (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <button
                  type="button"
                  className="flex h-8 w-full items-center gap-2 rounded-md border border-border bg-background px-2.5 text-left text-xs text-foreground outline-none hover:bg-accent/60"
                >
                  {targetAcct && isZohoProvider(targetAcct.provider) ? (
                    <ZohoLogo className="h-2.5 w-5 shrink-0" />
                  ) : (
                    <GoogleGLogo className="size-3 shrink-0" />
                  )}
                  <span className="flex-1 truncate">{targetAcct?.email}</span>
                  <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" />
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="start" className="w-72">
                {allAccounts.map((a) => (
                  <DropdownMenuItem key={a.email} onSelect={() => setTargetEmail(a.email)}>
                    {isZohoProvider(a.provider) ? (
                      <ZohoLogo className="h-2.5 w-5 shrink-0" />
                    ) : (
                      <GoogleGLogo className="size-3 shrink-0" />
                    )}
                    <span className="flex-1 truncate">{a.email}</span>
                    {targetAcct?.email === a.email && <Check className="size-4 text-primary" />}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          )}
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Full name" className="h-8 text-xs" autoFocus />
          <Input value={email} onChange={(e) => setEmail(e.target.value)} placeholder="Email address" className="h-8 text-xs" />
          <Input value={phone} onChange={(e) => setPhone(e.target.value)} placeholder="Phone (optional)" className="h-8 text-xs" />
          <Input value={organization} onChange={(e) => setOrganization(e.target.value)} placeholder="Company (optional)" className="h-8 text-xs" />
          <div className="flex justify-end gap-1.5 pt-1">
            <Button variant="ghost" size="sm" className="h-7 rounded-full text-xs" onClick={() => setCreating(false)}>
              Cancel
            </Button>
            <Button
              size="sm"
              className="h-7 rounded-full px-3.5 text-xs"
              disabled={(!name.trim() && !email.trim() && !phone.trim()) || createContact.isPending}
              onClick={submitCreate}
            >
              {createContact.isPending && <Loader2 className="size-3 animate-spin" />}
              Save
            </Button>
          </div>
        </div>
      )}

      <div className="min-h-0 flex-1 overflow-y-auto p-2">
        {allAccounts.length === 0 ? (
          <div className="p-6 text-center text-xs text-muted-foreground">
            Connect a Google or Zoho account to sync Contacts.
          </div>
        ) : contacts.isLoading ? (
          <div className="space-y-2 p-1">
            {Array.from({ length: 7 }, (_, i) => (
              <Skeleton key={i} className="h-14 w-full rounded-xl" />
            ))}
          </div>
        ) : (contacts.data?.length ?? 0) === 0 ? (
          <div className="p-6 text-center text-xs text-muted-foreground">
            {query ? "No matching contacts." : "No synced contacts yet."}
          </div>
        ) : (
          <div className="space-y-1">
            {contacts.data?.map((c) => (
              <div
                key={`${c.account ?? ""}:${c.id ?? c.email}`}
                className="group flex items-start gap-2.5 rounded-xl px-2.5 py-2 transition-colors hover:bg-accent/55"
              >
                <SenderAvatar
                  name={c.name || c.email || "?"}
                  email={c.email || c.name || ""}
                  className="mt-0.5 size-8 shrink-0 text-[11px]"
                />
                <div className="min-w-0 flex-1">
                  <p className="truncate text-[13px] font-medium text-foreground">
                    {c.name || c.email || c.phone}
                  </p>
                  {c.email && <p className="truncate text-[11px] text-muted-foreground">{c.email}</p>}
                  {c.phone && (
                    <p className="mt-0.5 flex items-center gap-1 truncate text-[11px] text-muted-foreground">
                      <Phone className="size-2.5 shrink-0" />
                      <span className="truncate">{c.phone}</span>
                    </p>
                  )}
                  {c.organization && (
                    <p className="mt-0.5 flex items-center gap-1 truncate text-[11px] text-muted-foreground">
                      <Building2 className="size-2.5 shrink-0" />
                      <span className="truncate">{c.organization}</span>
                    </p>
                  )}
                </div>
                <div className="flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity group-hover:opacity-100">
                  {c.email && (
                    <button
                      type="button"
                      aria-label={`Email ${c.name || c.email}`}
                      onClick={() => openCompose({ to: c.email })}
                      className="rounded-full p-1 text-muted-foreground hover:bg-accent hover:text-primary"
                    >
                      <Mail className="size-3.5" />
                    </button>
                  )}
                  {c.id && c.account && (
                    <button
                      type="button"
                      aria-label="Delete contact"
                      onClick={() => setPendingDelete(c)}
                      className="rounded-full p-1 text-muted-foreground hover:bg-accent hover:text-destructive"
                    >
                      <Trash2 className="size-3.5" />
                    </button>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(o) => !o && setPendingDelete(null)}
        title="Delete contact?"
        description={`"${pendingDelete?.name || pendingDelete?.email || pendingDelete?.phone || "This contact"}" will be permanently removed.`}
        confirmLabel="Delete"
        destructive
        onConfirm={() => {
          if (pendingDelete?.id && pendingDelete.account) {
            deleteContact.mutate({ email: pendingDelete.account, resourceName: pendingDelete.id })
          }
          setPendingDelete(null)
        }}
      />
    </aside>
  )
}
