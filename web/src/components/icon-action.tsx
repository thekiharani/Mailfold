import type { LucideIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { cn } from "@/lib/utils"

interface Props extends Omit<React.ComponentProps<typeof Button>, "children"> {
  icon: LucideIcon
  label: string
  shortcut?: string
  iconClassName?: string
}

export function IconAction({ icon: Icon, label, shortcut, iconClassName, className, ...props }: Props) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button variant="ghost" size="icon" aria-label={label} className={cn("size-8", className)} {...props}>
          <Icon className={cn("size-4", iconClassName)} />
        </Button>
      </TooltipTrigger>
      <TooltipContent>
        {label}
        {shortcut && <kbd className="ml-2 rounded bg-background/20 px-1 font-mono text-[10px]">{shortcut}</kbd>}
      </TooltipContent>
    </Tooltip>
  )
}
