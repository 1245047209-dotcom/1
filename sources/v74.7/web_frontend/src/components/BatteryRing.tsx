import NumberFlow from '@number-flow/react'
import { HugeiconsIcon } from '@hugeicons/react'
import { ComputerIcon, FlashIcon, HeadphonesIcon, KeyboardIcon, Mouse01Icon } from '@hugeicons/core-free-icons'

import type { RingEntry } from '@/lib/nexus-bridge'

function DeviceGlyph({ kind }: { kind: string }) {
  const icon =
    kind === 'keyboard'
      ? KeyboardIcon
      : kind === 'mouse'
        ? Mouse01Icon
        : kind === 'audio' || kind === 'case'
          ? HeadphonesIcon
          : ComputerIcon
  return <HugeiconsIcon icon={icon} className="size-[22px] text-slate-800 dark:text-slate-100" />
}

export function BatteryRing({ ring, onClick }: { ring?: RingEntry; onClick?: () => void }) {
  if (!ring) {
    return (
      <div className="flex flex-col items-center gap-1.5" aria-hidden="true">
        <svg viewBox="0 0 64 64" className="size-16">
          <circle
            cx="32"
            cy="32"
            r="26"
            fill="none"
            stroke="currentColor"
            strokeWidth="5.5"
            className="text-slate-900/[0.06] dark:text-white/[0.07]"
          />
        </svg>
      </div>
    )
  }

  const level = ring.level
  const hasLevel = typeof level === 'number' && level >= 0 && level <= 100
  const clamped = hasLevel ? Math.max(0, Math.min(100, level)) : 0
  const r = 26
  const c = 2 * Math.PI * r
  const offset = c * (1 - clamped / 100)
  const low = hasLevel && clamped <= 20
  const ringColor = !hasLevel ? '#94a3b8' : low ? '#FF3B30' : '#28C84E'

  return (
    <button
      type="button"
      onClick={onClick}
      className="group flex cursor-pointer flex-col items-center gap-1 rounded-2xl p-1 outline-none transition-transform duration-150 active:scale-[0.97] focus-visible:ring-2 focus-visible:ring-[#3291FF]"
    >
      <div className="relative flex size-16 items-center justify-center">
        <svg viewBox="0 0 64 64" className="size-16 -rotate-90">
          <circle
            cx="32"
            cy="32"
            r={r}
            fill="none"
            stroke="currentColor"
            strokeWidth="5.5"
            className="text-slate-900/[0.09] dark:text-white/[0.12]"
          />
          {hasLevel && clamped > 0 && (
            <circle
              cx="32"
              cy="32"
              r={r}
              fill="none"
              stroke={ringColor}
              strokeWidth="5.5"
              strokeLinecap="round"
              strokeDasharray={c}
              strokeDashoffset={offset}
              style={{ transition: 'stroke-dashoffset 450ms cubic-bezier(0.22, 1, 0.36, 1), stroke 250ms ease' }}
            />
          )}
        </svg>
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
          <DeviceGlyph kind={ring.kind} />
        </div>
        {ring.charging && (
          <span
            title="正在充电"
            className="absolute -top-0.5 -right-0.5 flex size-5 items-center justify-center rounded-full border-2 border-white bg-[#28C84E] text-white shadow-xs dark:border-slate-900"
          >
            <HugeiconsIcon icon={FlashIcon} className="size-2.5" />
          </span>
        )}
      </div>
      <div className="flex flex-col items-center leading-tight">
        <span className={`text-[15px] font-semibold tabular-nums ${low ? 'text-[#D92D20] dark:text-[#FF6961]' : 'text-slate-900 dark:text-white'}`}>
          {hasLevel ? <NumberFlow value={clamped} suffix="%" locales="zh-CN" /> : '—'}
        </span>
        <span className="max-w-[78px] truncate text-[11px] text-slate-600 dark:text-slate-300">{ring.label}</span>
      </div>
    </button>
  )
}
