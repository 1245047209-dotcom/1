import { HugeiconsIcon } from '@hugeicons/react'
import { ArrowLeft01Icon, ArrowRight01Icon, Delete02Icon, RefreshIcon } from '@hugeicons/core-free-icons'
import { useEffect, useMemo, useState } from 'react'

import {
  GlassDialog,
  GlassDialogClose,
  GlassDialogContent,
  GlassDialogDescription,
  GlassDialogFooter,
  GlassDialogTitle,
} from '@/components/liquid-glass/glass-dialog'
import { DialogButton } from '@/components/DialogButton'
import { computeGlassSurface } from '@/lib/appearance'
import { postAction, resolveAssetUrl, type DeviceEntry } from '@/lib/nexus-bridge'

function Sparkline({ points, low }: { points: number[]; low: boolean }) {
  if (points.length < 2) return null
  const w = 320
  const h = 56
  const pad = 6
  const min = Math.max(0, Math.min(...points) - 4)
  const max = Math.min(100, Math.max(...points) + 4)
  const span = Math.max(1, max - min)
  const coords = points.map((v, i) => {
    const x = pad + (i / (points.length - 1)) * (w - pad * 2)
    const y = h - pad - ((v - min) / span) * (h - pad * 2)
    return { x, y }
  })
  const line = coords.map((p, i) => `${i === 0 ? 'M' : 'L'}${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' ')
  const area = `${line} L${coords[coords.length - 1].x.toFixed(1)},${h - pad} L${coords[0].x.toFixed(1)},${h - pad} Z`
  const stroke = low ? '#FF3B30' : '#28C84E'
  const fill = low ? 'rgba(255,59,48,0.14)' : 'rgba(40,200,78,0.14)'

  return (
    <svg viewBox={`0 0 ${w} ${h}`} className="h-14 w-full overflow-visible">
      <path d={area} fill={fill} />
      <path d={line} fill="none" stroke={stroke} strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" />
      <circle cx={coords[coords.length - 1].x} cy={coords[coords.length - 1].y} r="3.5" fill={stroke} />
    </svg>
  )
}

export function DeviceDetailDialog({
  device,
  devices,
  refreshing,
  open,
  glass,
  glassLevel,
  theme,
  onOpenChange,
  onSelectDevice,
  onRemoved,
}: {
  device: DeviceEntry | null
  devices: DeviceEntry[]
  refreshing: boolean
  open: boolean
  glass: boolean
  glassLevel: number
  theme: 'light' | 'dark'
  onOpenChange: (open: boolean) => void
  onSelectDevice: (id: string) => void
  onRemoved: (name: string) => void
}) {
  const [confirmOpen, setConfirmOpen] = useState(false)

  const surface = useMemo(
    () => computeGlassSurface({ glass, glassLevel, theme }),
    [glass, glassLevel, theme],
  )

  const currentIdx = device ? devices.findIndex((item) => item.id === device.id) : -1
  const canSwitch = devices.length > 1 && currentIdx >= 0

  useEffect(() => {
    if (!open || !canSwitch || confirmOpen) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'ArrowLeft') {
        e.preventDefault()
        const prevIdx = (currentIdx - 1 + devices.length) % devices.length
        onSelectDevice(devices[prevIdx].id)
      } else if (e.key === 'ArrowRight') {
        e.preventDefault()
        const nextIdx = (currentIdx + 1) % devices.length
        onSelectDevice(devices[nextIdx].id)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open, canSwitch, confirmOpen, currentIdx, devices, onSelectDevice])

  if (!device) return null
  const assetUrl = resolveAssetUrl(device.asset)
  const d = device.details

  return (
    <>
      <GlassDialog
        open={open && !confirmOpen}
        onOpenChange={(next) => {
          if (!next && !confirmOpen) onOpenChange(false)
        }}
      >
        <GlassDialogContent
          tint={surface.dialog.tint}
          blur={surface.dialog.blur}
          optics={surface.dialog.optics}
          className="flex max-h-[calc(100dvh-3.5rem)] w-[min(410px,calc(100vw-2rem))] flex-col"
        >
          <div className="flex items-start justify-between gap-2">
            <div className="min-w-0 flex-1">
              <GlassDialogTitle className="truncate">{device.name}</GlassDialogTitle>
              <GlassDialogDescription className="mt-1! text-xs opacity-75">
                {d.status || device.connection}
              </GlassDialogDescription>
            </div>
            {canSwitch && (
              <div className="flex shrink-0 items-center gap-1">
                <button
                  type="button"
                  aria-label="上一台设备"
                  onClick={() => onSelectDevice(devices[(currentIdx - 1 + devices.length) % devices.length].id)}
                  className="flex size-7 cursor-pointer items-center justify-center rounded-full bg-black/[0.06] text-slate-700 transition-colors hover:bg-black/[0.12] dark:bg-white/[0.1] dark:text-slate-200 dark:hover:bg-white/[0.18]"
                >
                  <HugeiconsIcon icon={ArrowLeft01Icon} className="size-3.5" />
                </button>
                <span className="px-1 text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
                  {currentIdx + 1}/{devices.length}
                </span>
                <button
                  type="button"
                  aria-label="下一台设备"
                  onClick={() => onSelectDevice(devices[(currentIdx + 1) % devices.length].id)}
                  className="flex size-7 cursor-pointer items-center justify-center rounded-full bg-black/[0.06] text-slate-700 transition-colors hover:bg-black/[0.12] dark:bg-white/[0.1] dark:text-slate-200 dark:hover:bg-white/[0.18]"
                >
                  <HugeiconsIcon icon={ArrowRight01Icon} className="size-3.5" />
                </button>
              </div>
            )}
          </div>

          <div className="mt-3 flex min-h-0 flex-1 flex-col gap-3 overflow-x-hidden overflow-y-auto pr-1">
            <div className="flex items-center gap-3.5 rounded-2xl bg-black/[0.04] p-3 dark:bg-white/[0.06]">
              <div className="flex size-14 shrink-0 items-center justify-center overflow-hidden rounded-xl bg-white/85 p-1.5 shadow-xs dark:bg-white/10">
                {assetUrl ? (
                  <img src={assetUrl} alt={device.name} className="size-full object-contain" />
                ) : (
                  <span className="text-xs font-semibold opacity-60">{device.kind.toUpperCase()}</span>
                )}
              </div>
              <div className="min-w-0 flex-1">
                <div className={`text-3xl font-bold tracking-tight tabular-nums ${d.low ? 'text-[#D92D20] dark:text-[#FF6961]' : ''}`}>
                  {d.level}
                </div>
                <p className="mt-0.5 text-xs opacity-75">{d.caption}</p>
              </div>
            </div>

            {d.components.length > 0 && (
              <div className="grid grid-cols-3 gap-2">
                {d.components.map((part) => (
                  <div key={part.label} className="rounded-xl bg-black/[0.04] p-2.5 text-center dark:bg-white/[0.06]">
                    <div className="text-[11px] opacity-70">{part.label}</div>
                    <div className="mt-0.5 text-base font-semibold tabular-nums">{part.level}</div>
                    <div className="mt-0.5 truncate text-[10px] opacity-60">{part.charging ? '充电中' : part.time}</div>
                  </div>
                ))}
              </div>
            )}

            {d.history.length >= 2 && (
              <div className="rounded-2xl bg-black/[0.04] p-3 dark:bg-white/[0.06]">
                <div className="mb-1 flex items-center justify-between text-[11px] opacity-70">
                  <span>近期电量趋势</span>
                  <span>{d.historySpan}</span>
                </div>
                <Sparkline points={d.history} low={d.low} />
              </div>
            )}

            <div className="divide-y divide-black/[0.06] rounded-2xl bg-black/[0.04] px-3.5 dark:divide-white/[0.08] dark:bg-white/[0.06]">
              {d.rows.map((row) => (
                <div key={row.label} className="flex items-center justify-between gap-4 py-2 text-[13px]">
                  <span className="shrink-0 opacity-70">{row.label}</span>
                  <span className="truncate text-right font-medium">{row.value}</span>
                </div>
              ))}
            </div>

            {d.detail && <p className="px-1 text-xs leading-relaxed opacity-70">{d.detail}</p>}
          </div>

          <GlassDialogFooter className="mt-3 flex-row! items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <DialogButton
                size="sm"
                variant="quiet"
                disabled={refreshing}
                icon={<HugeiconsIcon icon={RefreshIcon} className={refreshing ? 'animate-spin' : ''} />}
                iconPosition="start"
                onClick={() => postAction({ action: 'refresh' })}
              >
                立即读取
              </DialogButton>
              <DialogButton
                size="sm"
                variant="danger"
                icon={<HugeiconsIcon icon={Delete02Icon} />}
                iconPosition="start"
                onClick={() => setConfirmOpen(true)}
              >
                移除
              </DialogButton>
            </div>
            <GlassDialogClose variant="solid" className="h-8! px-4! text-[13px]!">
              完成
            </GlassDialogClose>
          </GlassDialogFooter>
        </GlassDialogContent>
      </GlassDialog>

      <GlassDialog alert open={confirmOpen} onOpenChange={setConfirmOpen}>
        <GlassDialogContent
          tint={surface.dialog.tint}
          blur={surface.dialog.blur}
          optics={surface.dialog.optics}
          className="w-[min(360px,calc(100vw-2rem))]"
        >
          <GlassDialogTitle>移除「{device.name}」？</GlassDialogTitle>
          <GlassDialogDescription className="mt-1!">
            移除后将不再在电量中心显示该设备，你随时可以通过「添加设备」重新加入。
          </GlassDialogDescription>
          <GlassDialogFooter className="flex-row! justify-end gap-2">
            <GlassDialogClose>取消</GlassDialogClose>
            <GlassDialogClose
              variant="destructive"
              onClick={() => {
                postAction({ action: 'remove', id: device.id })
                setConfirmOpen(false)
                onOpenChange(false)
                onRemoved(device.name)
              }}
            >
              确认移除
            </GlassDialogClose>
          </GlassDialogFooter>
        </GlassDialogContent>
      </GlassDialog>
    </>
  )
}
