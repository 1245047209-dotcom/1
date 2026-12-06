import { HugeiconsIcon } from '@hugeicons/react'
import { CheckIcon, CopyIcon, RefreshIcon } from '@hugeicons/core-free-icons'
import { useEffect, useMemo, useState } from 'react'

import { GlassTabs } from '@/components/liquid-glass'
import { Switch } from '@/components/liquid-glass/controls/Switch'
import {
  GlassDialog,
  GlassDialogClose,
  GlassDialogContent,
  GlassDialogDescription,
  GlassDialogFooter,
  GlassDialogTitle,
} from '@/components/liquid-glass/glass-dialog'
import { DialogButton } from '@/components/DialogButton'
import { DialogSelect } from '@/components/DialogSelect'
import { computeGlassSurface } from '@/lib/appearance'
import { postAction, resolveAssetUrl, type SearchDeviceItem, type SearchStateMessage } from '@/lib/nexus-bridge'

export function AddDeviceDialog({
  open,
  onOpenChange,
  searchState,
  glass,
  glassLevel,
  theme,
  onNotify,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  searchState: SearchStateMessage | null
  glass: boolean
  glassLevel: number
  theme: 'light' | 'dark'
  onNotify: (text: string) => void
}) {
  const [mode, setMode] = useState<'usb' | 'bluetooth'>('usb')
  const [expandedId, setExpandedId] = useState<string | null>(null)
  const [copiedId, setCopiedId] = useState<string | null>(null)

  const surface = useMemo(
    () => computeGlassSurface({ glass, glassLevel, theme }),
    [glass, glassLevel, theme],
  )

  useEffect(() => {
    if (open) {
      postAction({ action: 'searchScan', mode })
    }
  }, [open, mode])

  const busy = Boolean(searchState?.searchBusy)
  const showOther = Boolean(searchState?.showOther)
  const items = searchState?.searchItems ?? []
  const aulaOptions = (searchState?.aulaModels ?? []).map((m) => ({ value: m, label: m }))

  const copyDetails = async (item: SearchDeviceItem) => {
    try {
      await navigator.clipboard.writeText(item.fullDetails || item.details)
      setCopiedId(item.instanceId)
      onNotify('已复制设备识别信息')
      window.setTimeout(() => setCopiedId((cur) => (cur === item.instanceId ? null : cur)), 1400)
    } catch {
      onNotify('复制失败，请手动查看详情')
    }
  }

  return (
    <GlassDialog open={open} onOpenChange={onOpenChange}>
      <GlassDialogContent
        tint={surface.dialog.tint}
        blur={surface.dialog.blur}
        optics={surface.dialog.optics}
        className="flex max-h-[calc(100dvh-3.5rem)] w-[min(430px,calc(100vw-2rem))] flex-col"
      >
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0 flex-1">
            <GlassDialogTitle>添加设备</GlassDialogTitle>
            <GlassDialogDescription className="mt-1! text-xs opacity-75">
              {searchState?.status || '正在准备扫描外设…'}
            </GlassDialogDescription>
          </div>
          <DialogButton
            size="sm"
            variant="quiet"
            disabled={busy}
            icon={<HugeiconsIcon icon={RefreshIcon} className={busy ? 'animate-spin' : ''} />}
            iconPosition="start"
            onClick={() => postAction({ action: 'searchScan', mode, showOther })}
          >
            重新搜索
          </DialogButton>
        </div>

        <div className="mt-2.5 flex items-center justify-between gap-2">
          <GlassTabs
            aria-label="连接类型"
            size="sm"
            highlightClassName="bg-white shadow-xs dark:bg-slate-700"
            value={mode}
            onValueChange={(next) => setMode(next)}
            options={[
              { value: 'usb', label: '2.4G / USB' },
              { value: 'bluetooth', label: '蓝牙设备' },
            ]}
          />
        </div>

        <div className="mt-2.5 flex min-h-[190px] flex-1 flex-col gap-2.5 overflow-x-hidden overflow-y-auto pr-1">
          {items.length === 0 ? (
            <div className="flex flex-1 flex-col items-center justify-center rounded-2xl bg-black/[0.04] px-5 py-8 text-center dark:bg-white/[0.06]">
              <p className="text-sm font-semibold">{searchState?.placeholderTitle || (busy ? '正在查找设备…' : '暂无可添加设备')}</p>
              {searchState?.placeholderDetail && (
                <p className="mt-1.5 text-xs leading-relaxed opacity-70">{searchState.placeholderDetail}</p>
              )}
            </div>
          ) : (
            items.map((item) => {
              const assetUrl = resolveAssetUrl(item.asset)
              const expanded = expandedId === item.instanceId
              const added = item.action === '已添加'
              return (
                <div
                  key={item.instanceId}
                  className="rounded-2xl bg-black/[0.04] p-3 transition-colors dark:bg-white/[0.06]"
                >
                  <div className="flex items-center gap-3">
                    <button
                      type="button"
                      onClick={() => setExpandedId(expanded ? null : item.instanceId)}
                      className="flex min-w-0 flex-1 cursor-pointer items-center gap-3 text-left outline-none"
                    >
                      <div className="flex size-11 shrink-0 items-center justify-center overflow-hidden rounded-xl bg-white/85 p-1 dark:bg-white/10">
                        {assetUrl ? (
                          <img src={assetUrl} alt={item.model} className="size-full object-contain" />
                        ) : (
                          <span className="text-[10px] font-semibold opacity-60">{item.transport.toUpperCase()}</span>
                        )}
                      </div>
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-sm font-semibold">{item.model}</div>
                        <div className="truncate text-xs opacity-70">{item.subtitle}</div>
                      </div>
                    </button>
                    <DialogButton
                      size="sm"
                      variant={added ? 'success' : 'primary'}
                      disabled={added}
                      onClick={() => postAction({ action: 'searchAdd', instanceId: item.instanceId })}
                    >
                      {added ? '✓ 已添加' : item.action}
                    </DialogButton>
                  </div>

                  {expanded && (
                    <div className="mt-3 flex flex-col gap-2.5 border-t border-black/[0.07] pt-3 dark:border-white/[0.09]">
                      <div className="flex items-start justify-between gap-2 text-xs leading-relaxed opacity-85">
                        <span className="min-w-0 flex-1 whitespace-pre-wrap">{item.fullDetails || item.details}</span>
                        <button
                          type="button"
                          onClick={() => void copyDetails(item)}
                          className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 rounded-full bg-black/[0.07] px-2.5 text-xs font-medium text-slate-900 transition-colors hover:bg-black/[0.12] dark:bg-white/[0.14] dark:text-white dark:hover:bg-white/[0.22]"
                        >
                          <HugeiconsIcon icon={copiedId === item.instanceId ? CheckIcon : CopyIcon} className="size-3.5" />
                          <span>{copiedId === item.instanceId ? '已复制' : '复制'}</span>
                        </button>
                      </div>

                      {item.aulaEligible && aulaOptions.length > 0 && (
                        <DialogSelect
                          label="狼蛛型号"
                          value={item.selectedModel}
                          options={aulaOptions}
                          onValueChange={(next) =>
                            postAction({ action: 'searchSetModel', instanceId: item.instanceId, model: next })
                          }
                        />
                      )}

                      {item.variants.length > 0 && (
                        <div className="flex flex-col gap-1.5">
                          <span className="text-xs font-medium opacity-75">外观配色</span>
                          <div className="flex flex-wrap gap-2">
                            {item.variants.map((variant, idx) => {
                              const active = idx === item.selectedVariant
                              return (
                                <button
                                  key={variant.label}
                                  type="button"
                                  onClick={() =>
                                    postAction({ action: 'searchSetVariant', instanceId: item.instanceId, variant: idx })
                                  }
                                  className={`flex cursor-pointer items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs transition-colors ${
                                    active
                                      ? 'border-[#1677E8] bg-[#1677E8]/14 font-semibold text-slate-900 dark:text-white'
                                      : 'border-black/10 bg-white/70 text-slate-800 hover:bg-white dark:border-white/15 dark:bg-white/10 dark:text-slate-200'
                                  }`}
                                >
                                  <span className="flex -space-x-1">
                                    {variant.colors.slice(0, 2).map((c) => (
                                      <span
                                        key={c}
                                        className="size-3 rounded-full border border-black/15"
                                        style={{ backgroundColor: c }}
                                      />
                                    ))}
                                  </span>
                                  <span>{variant.label}</span>
                                </button>
                              )
                            })}
                          </div>
                        </div>
                      )}
                    </div>
                  )}
                </div>
              )
            })
          )}
        </div>

        {searchState?.feedback && (
          <p
            className={`mt-2 rounded-xl px-3 py-2 text-xs font-medium ${
              searchState.feedbackError
                ? 'bg-red-500/15 text-red-700 dark:text-red-300'
                : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
            }`}
          >
            {searchState.feedback}
          </p>
        )}

        <div className="mt-2.5 flex items-center justify-between gap-3 border-t border-black/[0.06] pt-3 dark:border-white/[0.08]">
          <div className="min-w-0 flex-1">
            {mode === 'usb' ? (
              <Switch
                size="sm"
                label="显示待确认的 USB 设备"
                checked={showOther}
                onChange={(checked) => postAction({ action: 'searchShowOther', enabled: checked })}
              />
            ) : (
              <span className="text-[11px] opacity-65">{searchState?.hint}</span>
            )}
          </div>
          <GlassDialogClose variant="solid" className="h-8! px-4! text-[13px]!">
            完成
          </GlassDialogClose>
        </div>
        {mode === 'usb' && searchState?.hint && (
          <GlassDialogFooter className="mt-1 flex-row! justify-start">
            <span className="text-[11px] leading-relaxed opacity-65">{searchState.hint}</span>
          </GlassDialogFooter>
        )}
      </GlassDialogContent>
    </GlassDialog>
  )
}
