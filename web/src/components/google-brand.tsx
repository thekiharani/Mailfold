import type { SVGProps } from "react"
import type { Provider } from "@/lib/api"
import { cn } from "@/lib/utils"

export function GoogleGLogo({ className, ...props }: SVGProps<SVGSVGElement>) {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true" className={cn("size-5 shrink-0", className)} {...props}>
      <path
        fill="#4285F4"
        d="M23.49 12.27c0-.79-.07-1.54-.19-2.27H12v4.51h6.47c-.29 1.48-1.14 2.73-2.4 3.58v3h3.86c2.26-2.09 3.56-5.17 3.56-8.82Z"
      />
      <path
        fill="#34A853"
        d="M12 24c3.24 0 5.95-1.08 7.93-2.91l-3.86-3c-1.08.72-2.45 1.16-4.07 1.16-3.13 0-5.78-2.11-6.73-4.96H1.29v3.09C3.26 21.3 7.31 24 12 24Z"
      />
      <path
        fill="#FBBC05"
        d="M5.27 14.29c-.25-.72-.38-1.49-.38-2.29s.14-1.57.38-2.29V6.62H1.29C.47 8.24 0 10.06 0 12s.47 3.76 1.29 5.38l3.98-3.09Z"
      />
      <path
        fill="#EA4335"
        d="M12 4.75c1.77 0 3.35.61 4.6 1.8l3.42-3.42C17.95 1.19 15.24 0 12 0 7.31 0 3.26 2.7 1.29 6.62l3.98 3.09c.95-2.85 3.6-4.96 6.73-4.96Z"
      />
    </svg>
  )
}

export function GmailLogo({ className, ...props }: SVGProps<SVGSVGElement>) {
  return (
    <svg viewBox="0 0 48 36" fill="none" aria-hidden="true" className={cn("h-6 w-8 shrink-0", className)} {...props}>
      <path fill="#4285F4" d="M3.27 36h7.64V17.45L0 9.27v23.46A3.27 3.27 0 0 0 3.27 36Z" />
      <path fill="#34A853" d="M37.09 36h7.64A3.27 3.27 0 0 0 48 32.73V9.27l-10.91 8.18V36Z" />
      <path fill="#FBBC04" d="M37.09 3.27v14.18L48 9.27V4.91A4.91 4.91 0 0 0 40.15.98l-3.06 2.29Z" />
      <path fill="#EA4335" d="M10.91 17.45V3.27L24 13.09 37.09 3.27v14.18L24 27.27 10.91 17.45Z" />
      <path fill="#C5221F" d="M0 4.91v4.36l10.91 8.18V3.27L7.85.98A4.91 4.91 0 0 0 0 4.91Z" />
    </svg>
  )
}

/** Authentic 4-square Zoho brand mark. */
export function ZohoLogo({ className, ...props }: SVGProps<SVGSVGElement>) {
  return (
    <svg viewBox="0 0 48 24" fill="none" aria-hidden="true" className={cn("h-5 w-10 shrink-0", className)} {...props}>
      <rect x="0.5" y="4.5" width="11.5" height="14" rx="2.5" transform="rotate(-10 0.5 4.5)" fill="#E42527" />
      <rect x="12.5" y="6" width="11.5" height="14" rx="2.5" transform="rotate(8 12.5 6)" fill="#089949" />
      <rect x="24" y="4.5" width="11.5" height="14" rx="2.5" transform="rotate(-7 24 4.5)" fill="#226DB4" />
      <rect x="35.5" y="5.5" width="11.5" height="14" rx="2.5" transform="rotate(6 35.5 5.5)" fill="#F9B21D" />
      <text x="5.5" y="15.5" fill="#fff" fontSize="8.5" fontWeight="700" fontFamily="ui-sans-serif,system-ui,sans-serif">Z</text>
      <text x="15.5" y="16.5" fill="#fff" fontSize="8.5" fontWeight="700" fontFamily="ui-sans-serif,system-ui,sans-serif">O</text>
      <text x="27" y="15.5" fill="#fff" fontSize="8.5" fontWeight="700" fontFamily="ui-sans-serif,system-ui,sans-serif">H</text>
      <text x="38.5" y="16" fill="#fff" fontSize="8.5" fontWeight="700" fontFamily="ui-sans-serif,system-ui,sans-serif">O</text>
    </svg>
  )
}

export function BrandWordmark({ className }: { className?: string }) {
  return (
    <span className={cn("inline-flex items-center gap-2.5 select-none", className)}>
      <img src="/favicon.svg" alt="" className="size-7 shrink-0" />
      <span className="text-xl leading-none font-semibold tracking-tight text-foreground">Mailfold</span>
    </span>
  )
}

export function isZohoProvider(provider: Provider): boolean {
  return provider === "zoho"
}

export function ProviderBadge({ provider, className }: { provider: Provider; className?: string }) {
  return isZohoProvider(provider) ? (
    <span className={cn("inline-flex items-center gap-1 rounded-full bg-secondary px-1.5 py-0.5 text-[10px] font-medium text-foreground/80", className)}>
      <ZohoLogo className="h-2.5 w-5" />
      Zoho Mail
    </span>
  ) : (
    <span className={cn("inline-flex items-center gap-1 rounded-full bg-secondary px-1.5 py-0.5 text-[10px] font-medium text-foreground/80", className)}>
      <GoogleGLogo className="size-2.5" />
      Gmail
    </span>
  )
}

export function GoogleSignInButton({
  href = "/auth/google/login",
  label = "Continue with Google",
  className,
}: {
  href?: string
  label?: string
  className?: string
}) {
  return (
    <a
      href={href}
      className={cn(
        "inline-flex h-12 w-full items-center justify-center gap-3 rounded-full border px-6 text-[15px] font-medium transition-all outline-none",
        "border-[#747775]/45 bg-white text-[#1f1f1f] shadow-xs hover:border-[#4285f4]/55 hover:bg-[#f8faff] hover:shadow-sm active:scale-[0.99]",
        "dark:border-[#8e918f]/50 dark:bg-[#131314] dark:text-[#e3e3e3] dark:hover:border-[#a8c7fa]/60 dark:hover:bg-[#1f2023]",
        "focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-card",
        className,
      )}
    >
      <GoogleGLogo className="size-5" />
      <span>{label}</span>
    </a>
  )
}

export function ZohoSignInButton({
  href = "/auth/zoho/login",
  label = "Continue with Zoho Mail",
  className,
}: {
  href?: string
  label?: string
  className?: string
}) {
  return (
    <a
      href={href}
      className={cn(
        "inline-flex h-12 w-full items-center justify-center gap-3 rounded-full border px-6 text-[15px] font-medium transition-all outline-none",
        "border-[#747775]/45 bg-white text-[#1f1f1f] shadow-xs hover:border-[#226db4]/55 hover:bg-[#f5f9ff] hover:shadow-sm active:scale-[0.99]",
        "dark:border-[#8e918f]/50 dark:bg-[#131314] dark:text-[#e3e3e3] dark:hover:border-[#8ab4f8]/60 dark:hover:bg-[#1f2023]",
        "focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-card",
        className,
      )}
    >
      <ZohoLogo className="h-4 w-8" />
      <span>{label}</span>
    </a>
  )
}
