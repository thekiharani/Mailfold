import { AlertCircle, Lock, RefreshCw, ShieldCheck, Zap } from "lucide-react"
import {
  GmailLogo,
  BrandWordmark,
  GoogleSignInButton,
  ZohoLogo,
  ZohoSignInButton,
} from "@/components/google-brand"
import { ThemeSwitcher } from "@/components/theme-switcher"
import { Button } from "@/components/ui/button"
import { useProviders } from "@/hooks/queries"

const FEATURES = [
  { icon: ShieldCheck, label: "OAuth 2.0 + PKCE authentication" },
  { icon: Lock, label: "Encrypted local token storage" },
  { icon: Zap, label: "Unified Gmail & Zoho Mail conversations" },
]

export function ConnectScreen({ error }: { error?: string }) {
  const { data: providers } = useProviders()
  const googleEnabled = providers?.google ?? true
  const zohoEnabled = providers?.zoho ?? false

  return (
    <div className="auth-ambient relative flex min-h-dvh flex-col bg-background">
      <header className="flex items-center justify-between gap-4 px-5 py-4 sm:px-8">
        <BrandWordmark />
        <ThemeSwitcher />
      </header>

      <main className="flex flex-1 items-center justify-center px-5 py-10">
        <div className="w-full max-w-[430px] overflow-hidden rounded-3xl border border-border/80 bg-card shadow-xl shadow-black/[0.04] dark:shadow-black/35">
          <div className="google-accent-bar h-[3px] w-full" aria-hidden="true" />

          <div className="space-y-7 p-8 sm:p-10">
            <div className="space-y-4 text-center">
              <div className="mx-auto flex w-fit items-center justify-center gap-3 rounded-2xl border border-border/70 bg-background px-4 py-3 shadow-xs">
                <GmailLogo className="h-7 w-9" />
                <span className="h-5 w-px bg-border" aria-hidden="true" />
                <ZohoLogo className="h-4 w-9" />
              </div>

              <div className="space-y-2">
                <h1 className="text-[26px] leading-tight font-semibold tracking-[-0.025em] text-foreground">
                  {error ? "Can’t reach the server" : "Sign in to Mailfold"}
                </h1>
                <p className="text-sm leading-relaxed text-muted-foreground">
                  {error
                    ? "Check that the mail server is running and try again."
                    : "Connect your Google or Zoho Mail accounts for one fast, local-first conversation inbox."}
                </p>
              </div>
            </div>

            {error ? (
              <div className="space-y-4">
                <div
                  role="alert"
                  className="flex items-start gap-2.5 rounded-2xl border border-destructive/25 bg-destructive/10 px-4 py-3 text-left text-xs leading-relaxed text-destructive"
                >
                  <AlertCircle className="mt-0.5 size-4 shrink-0" />
                  <span className="break-words">{error}</span>
                </div>
                <Button
                  size="lg"
                  className="h-11 w-full gap-2 rounded-full"
                  onClick={() => location.reload()}
                >
                  <RefreshCw className="size-4" />
                  Retry connection
                </Button>
              </div>
            ) : (
              <div className="space-y-3">
                {googleEnabled && <GoogleSignInButton />}
                {zohoEnabled ? (
                  <ZohoSignInButton />
                ) : (
                  <div className="rounded-2xl border border-dashed border-border bg-muted/40 px-4 py-2.5 text-center text-[11px] leading-relaxed text-muted-foreground">
                    Zoho Mail (.com): add <code className="rounded bg-card px-1 py-0.5 font-mono text-[10px]">ZOHO_CLIENT_ID</code> &amp;{" "}
                    <code className="rounded bg-card px-1 py-0.5 font-mono text-[10px]">ZOHO_CLIENT_SECRET</code> to <code className="font-mono">.env</code> to enable.
                  </div>
                )}
              </div>
            )}

            <div className="border-t pt-6">
              <ul className="space-y-3">
                {FEATURES.map(({ icon: Icon, label }) => (
                  <li key={label} className="flex items-center gap-3 text-xs text-muted-foreground">
                    <span className="flex size-7 shrink-0 items-center justify-center rounded-full bg-secondary text-primary">
                      <Icon className="size-3.5" />
                    </span>
                    <span>{label}</span>
                  </li>
                ))}
              </ul>
            </div>
          </div>
        </div>
      </main>

      <footer className="px-6 py-4 text-center text-xs text-muted-foreground/80">
        Protected by Google &amp; Zoho OAuth 2.0
      </footer>
    </div>
  )
}
