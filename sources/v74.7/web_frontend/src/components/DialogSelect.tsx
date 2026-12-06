import { ArrowDown01Icon, CheckIcon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectItemIndicator,
  SelectLabel,
  SelectList,
  SelectTrigger,
  SelectValue,
} from '@ui-sdk/react/select'
import type { CSSProperties } from 'react'

import { GlassPopupAnchor, GlassPopupSurface, useGlassPopup } from '@/components/liquid-glass/glass-popup'

export type DialogSelectOption = {
  value: string
  label: string
  disabled?: boolean
  fontFamily?: string
}

export function DialogSelect({
  label,
  value,
  options,
  disabled = false,
  onValueChange,
}: {
  label: string
  value: string
  options: readonly DialogSelectOption[]
  disabled?: boolean
  onValueChange: (value: string) => void
}) {
  const popup = useGlassPopup({ matchWidth: true })
  const selected = options.find((opt) => opt.value === value) ?? options[0]

  return (
    <Select
      value={value}
      disabled={disabled}
      onValueChange={(next: unknown) => {
        if (typeof next === 'string') onValueChange(next)
      }}
    >
      <div className="flex flex-col gap-1.5">
        <SelectLabel className="text-xs font-medium text-slate-700 dark:text-slate-200">{label}</SelectLabel>
        <SelectTrigger
          data-glass-host=""
          data-glass-fill=""
          className="group/select flex h-10 w-full cursor-pointer items-center justify-between gap-2 rounded-full border border-black/10 bg-[#eef2f7] px-4 text-sm font-medium text-slate-900 outline-none select-none focus-visible:ring-2 focus-visible:ring-[#3291FF] disabled:cursor-not-allowed disabled:opacity-45 dark:border-white/15 dark:bg-[#253041] dark:text-slate-100 data-[glass-tone=light]:text-slate-900 data-[glass-tone=dark]:text-slate-100"
        >
          <GlassPopupAnchor popup={popup} />
          <SelectValue
            className="truncate"
            style={selected?.fontFamily ? { fontFamily: selected.fontFamily } : undefined}
          >
            {selected?.label ?? ''}
          </SelectValue>
          <HugeiconsIcon
            icon={ArrowDown01Icon}
            aria-hidden="true"
            className="size-4 shrink-0 opacity-65 transition-transform duration-200 group-data-[open]/select:rotate-180"
          />
        </SelectTrigger>
      </div>
      <SelectContent
        data-glass-popup=""
        data-glass-skip=""
        sideOffset={10}
        collisionPadding={12}
        className="z-80 rounded-3xl p-1.5 text-sm text-slate-900 outline-none data-[glass-tone=light]:text-slate-900 data-[glass-tone=dark]:text-slate-100"
      >
        <GlassPopupSurface popup={popup} />
        <SelectList className="max-h-56 overflow-y-auto rounded-[18px] outline-none">
          {options.map((opt, i) => (
            <SelectItem
              key={opt.value}
              value={opt.value}
              disabled={opt.disabled}
              style={{
                '--glass-i': i,
                ...(opt.fontFamily ? { fontFamily: opt.fontFamily } : {}),
              } as CSSProperties}
              className="relative flex h-9 cursor-pointer items-center justify-between gap-2 rounded-2xl px-3 font-medium outline-none select-none data-[disabled]:cursor-not-allowed data-[disabled]:opacity-40 data-[highlighted]:bg-black/8 data-[selected]:font-semibold data-[selected]:text-[#1677E8] dark:data-[highlighted]:bg-white/12 dark:data-[selected]:text-blue-300"
            >
              <span className="truncate">{opt.label}</span>
              <SelectItemIndicator className="shrink-0">
                <HugeiconsIcon icon={CheckIcon} className="size-4" />
              </SelectItemIndicator>
            </SelectItem>
          ))}
        </SelectList>
      </SelectContent>
    </Select>
  )
}
