import { Monitor, Moon, Sun, type LucideIcon } from "lucide-react"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { cn } from "@/lib/utils"
import { type ThemePref, useUI } from "@/stores/ui"

const OPTIONS: ReadonlyArray<{ value: ThemePref; label: string; icon: LucideIcon }> = [
  { value: "light", label: "Light", icon: Sun },
  { value: "dark", label: "Dark", icon: Moon },
  { value: "system", label: "System", icon: Monitor },
]

export function ThemeSwitcher({
  size = "default",
  className,
}: {
  size?: "default" | "compact"
  className?: string
}) {
  const themePref = useUI((s) => s.themePref)
  const setThemePref = useUI((s) => s.setThemePref)
  const compact = size === "compact"

  return (
    <div
      role="radiogroup"
      aria-label="Theme"
      className={cn(
        "inline-flex shrink-0 items-center rounded-full border border-border/80 bg-muted/75 p-0.5 backdrop-blur-xs",
        className,
      )}
    >
      {OPTIONS.map(({ value, label, icon: Icon }) => {
        const active = themePref === value
        const button = (
          <button
            key={value}
            type="button"
            role="radio"
            aria-checked={active}
            aria-label={`${label} theme`}
            onClick={() => setThemePref(value)}
            className={cn(
              "inline-flex items-center justify-center rounded-full font-medium transition-all outline-none",
              "focus-visible:ring-2 focus-visible:ring-ring",
              compact ? "h-7 gap-1.5 px-2 text-xs xl:px-2.5" : "h-8 gap-1.5 px-3 text-xs",
              active
                ? "bg-card text-foreground shadow-xs"
                : "text-muted-foreground hover:text-foreground",
            )}
          >
            <Icon className="size-3.5 shrink-0" />
            <span className={cn(compact && "hidden xl:inline")}>{label}</span>
          </button>
        )

        if (!compact) return button

        return (
          <Tooltip key={value}>
            <TooltipTrigger asChild>{button}</TooltipTrigger>
            <TooltipContent side="bottom">{label} theme</TooltipContent>
          </Tooltip>
        )
      })}
    </div>
  )
}
