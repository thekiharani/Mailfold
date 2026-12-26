import { hue, initials } from "@/lib/format"
import { cn } from "@/lib/utils"

export function SenderAvatar({ name, email, className }: { name: string; email: string; className?: string }) {
  return (
    <div
      aria-hidden
      style={{ "--h": hue(email.toLowerCase()) } as React.CSSProperties}
      className={cn(
        "flex size-9 shrink-0 items-center justify-center rounded-full text-xs font-semibold select-none",
        "bg-[oklch(0.92_0.05_var(--h))] text-[oklch(0.38_0.1_var(--h))]",
        "dark:bg-[oklch(0.34_0.07_var(--h))] dark:text-[oklch(0.9_0.06_var(--h))]",
        className,
      )}
    >
      {initials(name)}
    </div>
  )
}
