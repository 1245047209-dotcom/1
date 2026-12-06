import { HugeiconsIcon } from '@hugeicons/react'
import { Cancel01Icon, MinusSignIcon, SquareIcon } from '@hugeicons/core-free-icons'

import { postAction } from '@/lib/nexus-bridge'

export function TitleBar() {
  return (
    <header
      onDoubleClick={() => postAction({ action: 'windowMaximize' })}
      className="relative z-30 flex h-9 shrink-0 items-center justify-between px-3 text-xs select-none"
    >
      <div
        onMouseDown={(e) => {
          if (e.button === 0) postAction({ action: 'windowDrag' })
        }}
        className="flex h-full min-w-0 flex-1 cursor-default items-center gap-2 pr-2"
      >
        <span className="flex size-5 shrink-0 items-center justify-center rounded-md bg-slate-900/90 text-[10px] font-bold text-white shadow-xs dark:bg-white/15">
          N
        </span>
        <span className="truncate font-medium text-slate-700 dark:text-slate-200">Nexus 外设电量中心</span>
      </div>
      <div className="flex shrink-0 items-center gap-0.5">
        <button
          type="button"
          aria-label="最小化"
          onClick={() => postAction({ action: 'windowMinimize' })}
          className="flex h-7 w-9 cursor-pointer items-center justify-center rounded-md text-slate-600 transition-colors hover:bg-black/6 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-white/10 dark:hover:text-white"
        >
          <HugeiconsIcon icon={MinusSignIcon} className="size-3.5" />
        </button>
        <button
          type="button"
          aria-label="最大化"
          onClick={() => postAction({ action: 'windowMaximize' })}
          className="flex h-7 w-9 cursor-pointer items-center justify-center rounded-md text-slate-600 transition-colors hover:bg-black/6 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-white/10 dark:hover:text-white"
        >
          <HugeiconsIcon icon={SquareIcon} className="size-3" />
        </button>
        <button
          type="button"
          aria-label="关闭"
          onClick={() => postAction({ action: 'windowClose' })}
          className="flex h-7 w-9 cursor-pointer items-center justify-center rounded-md text-slate-600 transition-colors hover:bg-red-500 hover:text-white dark:text-slate-300 dark:hover:bg-red-500 dark:hover:text-white"
        >
          <HugeiconsIcon icon={Cancel01Icon} className="size-3.5" />
        </button>
      </div>
    </header>
  )
}
