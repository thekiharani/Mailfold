import { useQueryClient } from "@tanstack/react-query"
import { CalendarDays, Check, Command, Layers, LogOut, Menu, PenLine, Search, SlidersHorizontal, Unplug, Users, X } from "lucide-react"
import { useEffect, useState } from "react"
import { toast } from "sonner"
import { ConfirmDialog } from "@/components/confirm-dialog"
import { BrandWordmark, GoogleGLogo, ProviderBadge, ZohoLogo, isZohoProvider } from "@/components/google-brand"
import { IconAction } from "@/components/icon-action"
import { SenderAvatar } from "@/components/sender-avatar"
import { ThemeSwitcher } from "@/components/theme-switcher"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { useAccounts, useCurrentAccount, useDisconnectAccount, useProviders } from "@/hooks/queries"
import { ALL_ACCOUNTS } from "@/lib/api"
import { useUI } from "@/stores/ui"

export const searchInputId = "mail-search"

const QUICK_FILTERS = [
  { label: "Unread messages", query: "is:unread" },
  { label: "Starred messages", query: "is:starred" },
  { label: "Has attachment", query: "has:attachment" },
  { label: "Sent by me", query: "in:sent" },
]

function SearchBar() {
  const query = useUI((s) => s.query)
  const setQuery = useUI((s) => s.setQuery)
  const [draft, setDraft] = useState(query)

  useEffect(() => {
    setDraft(query)
  }, [query])

  const applyFilter = (q: string) => {
    setDraft(q)
    setQuery(q)
  }

  return (
    <form
      className="relative flex h-11 w-full max-w-2xl items-center rounded-full border border-transparent bg-search px-2 transition-all focus-within:border-border focus-within:bg-search-focus focus-within:shadow-md dark:focus-within:shadow-black/30"
      onSubmit={(e) => {
        e.preventDefault()
        setQuery(draft.trim())
      }}
    >
      <Search className="ml-2 size-4 shrink-0 text-muted-foreground" />
      <input
        id={searchInputId}
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            setDraft("")
            setQuery("")
            e.currentTarget.blur()
          }
        }}
        placeholder="Search mail"
        aria-label="Search mail"
        className="h-full min-w-0 flex-1 bg-transparent px-3 text-sm text-foreground outline-none placeholder:text-muted-foreground"
      />

      {draft ? (
        <button
          type="button"
          aria-label="Clear search"
          onClick={() => applyFilter("")}
          className="flex size-8 shrink-0 items-center justify-center rounded-full text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
        >
          <X className="size-4" />
        </button>
      ) : (
        <kbd className="mr-1 hidden rounded-md border bg-card/80 px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground sm:inline-block">
          /
        </kbd>
      )}

      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            aria-label="Search filters"
            className="flex size-8 shrink-0 items-center justify-center rounded-full text-muted-foreground transition-colors outline-none hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
          >
            <SlidersHorizontal className="size-4" />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-52">
          <DropdownMenuLabel>Quick filters</DropdownMenuLabel>
          {QUICK_FILTERS.map((f) => (
            <DropdownMenuItem key={f.query} onSelect={() => applyFilter(f.query)}>
              <span className="flex-1">{f.label}</span>
              <kbd className="rounded bg-muted px-1 py-0.5 font-mono text-[10px] text-muted-foreground">
                {f.query}
              </kbd>
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    </form>
  )
}

export function TopBar() {
  const {
    account,
    setAccount,
    setFolder,
    setPalette,
    setSidebar,
    sidebarCollapsed,
    setSidebarCollapsed,
    setSignatureOpen,
    rightPanel,
    setRightPanel,
  } = useUI()
  const accounts = useAccounts()
  const current = useCurrentAccount()
  const providers = useProviders()
  const disconnect = useDisconnectAccount()
  const qc = useQueryClient()
  const [confirmDisconnect, setConfirmDisconnect] = useState(false)
  const isAll = account === ALL_ACCOUNTS
  const activeProvider = current?.provider ?? "gmail"

  return (
    <header className="flex h-16 shrink-0 items-center gap-2 bg-background px-3 sm:gap-3 sm:px-4">
      <div className="flex shrink-0 items-center gap-1 lg:w-[14rem]">
        <IconAction
          icon={Menu}
          label="Toggle menu"
          className="rounded-full"
          onClick={() => {
            if (window.matchMedia("(min-width: 1024px)").matches) {
              setSidebarCollapsed(!sidebarCollapsed)
            } else {
              setSidebar(true)
            }
          }}
        />
        <button
          type="button"
          onClick={() => setFolder("inbox")}
          aria-label="Go to Inbox"
          className="hidden items-center rounded-full px-2 py-1.5 outline-none transition-colors hover:bg-accent/70 focus-visible:ring-2 focus-visible:ring-ring sm:inline-flex"
        >
          {isAll ? (
            <span className="inline-flex items-center gap-2 text-[17px] font-medium tracking-[-0.02em] text-foreground/90">
              <Layers className="size-4 text-primary" />
              All inboxes
            </span>
          ) : (
            <BrandWordmark />
          )}
        </button>
      </div>

      <div className="flex min-w-0 flex-1 items-center">
        <SearchBar />
      </div>

      <div className="ml-auto flex shrink-0 items-center gap-1.5 sm:gap-2">
        <Tooltip>
          <TooltipTrigger asChild>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => setPalette(true)}
              aria-label="Open command palette"
              className="hidden h-8 gap-1.5 rounded-full border border-border/70 bg-muted/50 px-2.5 text-xs text-muted-foreground hover:bg-accent hover:text-foreground md:inline-flex"
            >
              <Command className="size-3.5" />
              <span className="font-mono text-[11px]">K</span>
            </Button>
          </TooltipTrigger>
          <TooltipContent side="bottom">Commands (⌘K)</TooltipContent>
        </Tooltip>

        <div className="flex items-center gap-1 lg:hidden">
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                onClick={() => setRightPanel(rightPanel === "calendar" ? null : "calendar")}
                aria-label="Toggle Calendar"
                aria-pressed={rightPanel === "calendar"}
                className={
                  rightPanel === "calendar"
                    ? "size-8 rounded-full bg-nav-active text-nav-active-foreground"
                    : "size-8 rounded-full text-muted-foreground hover:bg-accent hover:text-foreground"
                }
              >
                <CalendarDays className="size-4" />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom">Calendar</TooltipContent>
          </Tooltip>

          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                onClick={() => setRightPanel(rightPanel === "contacts" ? null : "contacts")}
                aria-label="Toggle Contacts"
                aria-pressed={rightPanel === "contacts"}
                className={
                  rightPanel === "contacts"
                    ? "size-8 rounded-full bg-nav-active text-nav-active-foreground"
                    : "size-8 rounded-full text-muted-foreground hover:bg-accent hover:text-foreground"
                }
              >
                <Users className="size-4" />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom">Contacts</TooltipContent>
          </Tooltip>
        </div>

        <ThemeSwitcher size="compact" />

        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <button
              type="button"
              aria-label="Account menu"
              className="google-ring flex size-9 shrink-0 items-center justify-center rounded-full p-[2px] outline-none transition-transform hover:scale-[1.03] focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background"
            >
              <div className="flex size-full items-center justify-center rounded-full bg-background p-[1px]">
                {isAll ? (
                  <span className="flex size-full items-center justify-center rounded-full bg-primary/10 text-primary">
                    <Layers className="size-4" />
                  </span>
                ) : (
                  account && <SenderAvatar name={account} email={account} className="size-full text-[11px]" />
                )}
              </div>
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-72 rounded-2xl p-2">
            <div className="flex items-center gap-3 rounded-xl bg-muted/60 p-3">
              <div className="google-ring flex size-11 shrink-0 items-center justify-center rounded-full p-[2px]">
                <div className="flex size-full items-center justify-center rounded-full bg-card p-[1px]">
                  {account && <SenderAvatar name={account} email={account} className="size-full text-xs" />}
                </div>
              </div>
              <div className="min-w-0 flex-1">
                {isAll ? (
                  <>
                    <span className="text-[10px] font-medium tracking-wider text-muted-foreground uppercase">
                      Unified inbox
                    </span>
                    <p className="mt-0.5 truncate text-sm font-semibold text-foreground">
                      All inboxes ({accounts.data?.length ?? 0})
                    </p>
                  </>
                ) : (
                  <>
                    <div className="flex items-center gap-1.5">
                      <ProviderBadge provider={activeProvider} />
                    </div>
                    <p className="mt-1 truncate text-sm font-semibold text-foreground">{account}</p>
                  </>
                )}
              </div>
            </div>

            {(accounts.data?.length ?? 0) > 1 && (
              <>
                <DropdownMenuLabel className="px-2 pt-3 pb-1 text-[11px] font-medium text-muted-foreground">
                  Switch account
                </DropdownMenuLabel>
                <DropdownMenuItem onSelect={() => setAccount(ALL_ACCOUNTS)} className="rounded-xl py-2">
                  <span className="flex size-6 items-center justify-center rounded-full bg-primary/10 text-primary">
                    <Layers className="size-3.5" />
                  </span>
                  <div className="min-w-0 flex-1">
                    <span className="block truncate text-sm font-medium">All inboxes</span>
                    <span className="block text-[10px] text-muted-foreground">
                      Merge Gmail &amp; Zoho Mail
                    </span>
                  </div>
                  {isAll && <Check className="size-4 text-primary" />}
                </DropdownMenuItem>
                {accounts.data?.map((a) => (
                  <DropdownMenuItem key={a.email} onSelect={() => setAccount(a.email)} className="rounded-xl py-2">
                    <SenderAvatar name={a.email} email={a.email} className="size-6 text-[10px]" />
                    <div className="min-w-0 flex-1">
                      <span className="block truncate text-sm">{a.email}</span>
                      <span className="block text-[10px] text-muted-foreground">
                        {isZohoProvider(a.provider) ? "Zoho Mail" : "Google Gmail"}
                      </span>
                    </div>
                    {a.email === account && <Check className="size-4 text-primary" />}
                  </DropdownMenuItem>
                ))}
              </>
            )}

            <DropdownMenuSeparator className="my-2" />

            {(providers.data?.google ?? true) && (
              <DropdownMenuItem asChild className="rounded-xl py-2">
                <a href="/auth/google/login" className="flex items-center gap-2.5">
                  <GoogleGLogo className="size-4" />
                  <span>Add Google account</span>
                </a>
              </DropdownMenuItem>
            )}
            {providers.data?.zoho ? (
              <DropdownMenuItem asChild className="rounded-xl py-2">
                <a href="/auth/zoho/login" className="flex items-center gap-2.5">
                  <ZohoLogo className="h-3.5 w-7" />
                  <span>Add Zoho Mail account</span>
                </a>
              </DropdownMenuItem>
            ) : (
              <DropdownMenuItem disabled className="rounded-xl py-2 opacity-65">
                <ZohoLogo className="h-3.5 w-7" />
                <div className="min-w-0">
                  <span className="block text-xs">Zoho Mail</span>
                  <span className="block text-[10px] text-muted-foreground">Set ZOHO_CLIENT_ID in .env</span>
                </div>
              </DropdownMenuItem>
            )}
            {!isAll && account && (
              <DropdownMenuItem onSelect={() => setSignatureOpen(true)} className="rounded-xl py-2">
                <PenLine className="size-4" />
                <span>Account settings</span>
              </DropdownMenuItem>
            )}
            {!isAll && account && (
              <DropdownMenuItem
                disabled={disconnect.isPending}
                onSelect={() => setConfirmDisconnect(true)}
                className="rounded-xl py-2 text-destructive focus:text-destructive"
              >
                <Unplug className="size-4" />
                <span>Disconnect account</span>
              </DropdownMenuItem>
            )}
            <DropdownMenuItem
              onSelect={() => {
                void fetch("/auth/logout", { method: "POST" }).then((res) => {
                  if (!res.ok) throw new Error("Sign-out failed")
                  useUI.getState().clearPrivateData()
                  qc.clear()
                  location.replace("/")
                }).catch(() => toast.error("Sign-out failed. Please try again."))
              }}
              className="rounded-xl py-2 text-destructive focus:text-destructive"
            >
              <LogOut className="size-4" />
              <span>Sign out</span>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>

      <ConfirmDialog
        open={confirmDisconnect}
        onOpenChange={setConfirmDisconnect}
        title="Disconnect account?"
        description={`Disconnect ${account ?? "this account"}? Its OAuth token and cached mail will be deleted from this server.`}
        confirmLabel="Disconnect"
        destructive
        onConfirm={() => {
          if (account) disconnect.mutate(account)
        }}
      />
    </header>
  )
}
