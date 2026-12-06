import { HugeiconsIcon } from '@hugeicons/react'
import { ArrowUpRight01Icon, Notification02Icon, RefreshIcon } from '@hugeicons/core-free-icons'
import { useEffect, useMemo, useState } from 'react'

import { GlassTabs } from '@/components/liquid-glass'
import { RangeSlider } from '@/components/liquid-glass/controls/RangeSlider'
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
import { computeGlassSurface, getFontOptions } from '@/lib/appearance'
import { postAction, type SettingsMessage, type UpdateStateMessage } from '@/lib/nexus-bridge'

const INTERVAL_OPTIONS = [
  { value: '30', label: '30 秒' },
  { value: '60', label: '1 分钟' },
  { value: '120', label: '2 分钟' },
  { value: '300', label: '5 分钟' },
  { value: '600', label: '10 分钟' },
  { value: '1800', label: '30 分钟' },
]

export function SettingsDialog({
  open,
  initialTab,
  onOpenChange,
  settings,
  updateState,
  savedFont,
  glass,
  glassLevel: activeGlassLevel,
  theme,
  onPreviewAppearance,
  onRevertAppearance,
}: {
  open: boolean
  initialTab: 'settings' | 'updates'
  onOpenChange: (open: boolean) => void
  settings: SettingsMessage | null
  updateState: UpdateStateMessage | null
  savedFont: string
  glass: boolean
  glassLevel: number
  theme: 'light' | 'dark'
  onPreviewAppearance: (patch: { themeMode?: 'system' | 'light' | 'dark'; glass?: boolean; glassLevel?: number; font?: string }) => void
  onRevertAppearance: () => void
}) {
  const [tab, setTab] = useState<'settings' | 'updates'>(initialTab)
  const [themeMode, setThemeMode] = useState<'system' | 'light' | 'dark'>('system')
  const [glassBackdrop, setGlassBackdrop] = useState(true)
  const [glassLevel, setGlassLevel] = useState(48)
  const [fontChoice, setFontChoice] = useState('system')
  const [autoRefresh, setAutoRefresh] = useState(true)
  const [interval, setInterval] = useState('60')
  const [lowBatteryAlert, setLowBatteryAlert] = useState(true)
  const [autostart, setAutostart] = useState(true)
  const [gpuAnimation, setGpuAnimation] = useState(true)
  const [autoCheckUpdate, setAutoCheckUpdate] = useState(true)
  const [dirty, setDirty] = useState(false)

  useEffect(() => {
    setTab(initialTab)
  }, [initialTab])

  useEffect(() => {
    if (open) {
      setDirty(false)
      postAction({ action: 'querySettings' })
    }
  }, [open])

  useEffect(() => {
    if (!open || !settings) return
    setThemeMode(settings.themeMode)
    setGlassBackdrop(settings.glassBackdrop)
    setGlassLevel(Math.round(settings.glassLevel * 100))
    setAutoRefresh(settings.autoRefresh)
    setInterval(String(settings.interval))
    setLowBatteryAlert(settings.lowBatteryAlert)
    setAutostart(settings.autostart)
    setGpuAnimation(settings.gpuAnimation)
    setAutoCheckUpdate(settings.updateAutoCheck)
    setFontChoice(settings.uiFont || savedFont || 'system')
  }, [open, settings, savedFont])

  const fontOptions = useMemo(() => getFontOptions(fontChoice), [fontChoice])
  const surface = useMemo(
    () => computeGlassSurface({ glass, glassLevel: activeGlassLevel, theme }),
    [glass, activeGlassLevel, theme],
  )

  const effectiveUpdate = updateState ?? {
    version: settings?.version ?? 'v74.7',
    hasUpdate: Boolean(settings?.hasUpdate),
    updateStatus: settings?.updateStatus ?? '点击“检查更新”获取最新正式版本。',
    updateNotes: settings?.updateNotes ?? '',
    updateProgress: settings?.updateProgress ?? 0,
    updatePrimaryLabel: settings?.updatePrimaryLabel ?? '检查更新',
    updatePrimaryEnabled: settings?.updatePrimaryEnabled ?? true,
    canIgnoreUpdate: Boolean(settings?.canIgnoreUpdate),
    updateAction: settings?.updateAction ?? 'check',
  }

  const handleCancel = () => {
    setDirty(false)
    onRevertAppearance()
    onOpenChange(false)
  }

  const handleSave = () => {
    setDirty(false)
    postAction({
      action: 'saveSettings',
      themeMode,
      glassBackdrop,
      glassLevel: Math.max(0, Math.min(1, glassLevel / 100)),
      uiFont: fontChoice,
      autoRefresh,
      interval: Number(interval) || 60,
      lowBatteryAlert,
      autostart,
      gpuAnimation,
    })
    onOpenChange(false)
  }

  return (
    <GlassDialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          setDirty(false)
          onRevertAppearance()
        }
        onOpenChange(next)
      }}
    >
      <GlassDialogContent
        tint={surface.dialog.tint}
        blur={surface.dialog.blur}
        optics={surface.dialog.optics}
        className="flex max-h-[calc(100dvh-3.5rem)] w-[min(430px,calc(100vw-2rem))] flex-col"
      >
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <GlassDialogTitle>设置</GlassDialogTitle>
            <GlassDialogDescription className="mt-1! text-xs opacity-75">外观、刷新频率与软件更新</GlassDialogDescription>
          </div>
          <GlassTabs
            aria-label="设置分页"
            size="sm"
            highlightClassName="bg-white shadow-xs dark:bg-slate-700"
            value={tab}
            onValueChange={(next) => setTab(next)}
            options={[
              { value: 'settings', label: '常规' },
              { value: 'updates', label: '更新' },
            ]}
          />
        </div>

        {tab === 'settings' ? (
          <div className="mt-3 flex min-h-0 flex-1 flex-col gap-3.5 overflow-x-hidden overflow-y-auto pr-1">
            <section className="flex flex-col gap-3 rounded-2xl bg-black/[0.04] p-3.5 dark:bg-white/[0.06]">
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-semibold opacity-75">外观主题</span>
                <GlassTabs
                  aria-label="外观主题"
                  size="sm"
                  highlightClassName="bg-white shadow-xs dark:bg-slate-700"
                  value={themeMode}
                  onValueChange={(next) => {
                    setThemeMode(next)
                    setDirty(true)
                    onPreviewAppearance({ themeMode: next })
                  }}
                  options={[
                    { value: 'system', label: '自动' },
                    { value: 'light', label: '浅色' },
                    { value: 'dark', label: '深色' },
                  ]}
                />
              </div>

              <Switch
                size="sm"
                label="液态玻璃材质"
                description="关闭后采用更克制的纯色玻璃质感"
                checked={glassBackdrop}
                onChange={(checked) => {
                  setGlassBackdrop(checked)
                  setDirty(true)
                  onPreviewAppearance({ glass: checked })
                }}
              />

              <div
                aria-disabled={!glassBackdrop}
                className={`px-0.5 transition-opacity duration-200 ${
                  glassBackdrop ? 'opacity-100' : 'pointer-events-none opacity-40'
                }`}
              >
                <RangeSlider
                  size="sm"
                  label="玻璃折射与通透强度"
                  min={0}
                  max={100}
                  step={2}
                  value={glassLevel}
                  onChange={(val) => {
                    setGlassLevel(val)
                    setDirty(true)
                    onPreviewAppearance({ glassLevel: val / 100 })
                  }}
                />
              </div>

              <DialogSelect
                label="界面字体"
                value={fontChoice}
                options={fontOptions}
                onValueChange={(next) => {
                  setFontChoice(next)
                  setDirty(true)
                  onPreviewAppearance({ font: next })
                }}
              />
            </section>

            <section className="flex flex-col gap-3 rounded-2xl bg-black/[0.04] p-3.5 dark:bg-white/[0.06]">
              <Switch
                size="sm"
                label="定时自动刷新"
                checked={autoRefresh}
                onChange={(checked) => {
                  setAutoRefresh(checked)
                  setDirty(true)
                }}
              />
              <DialogSelect
                label="刷新间隔"
                value={interval}
                disabled={!autoRefresh}
                options={INTERVAL_OPTIONS}
                onValueChange={(next) => {
                  setInterval(next)
                  setDirty(true)
                }}
              />
            </section>

            <section className="flex flex-col gap-3 rounded-2xl bg-black/[0.04] p-3.5 dark:bg-white/[0.06]">
              <Switch
                size="sm"
                label="低电量系统提醒"
                checked={lowBatteryAlert}
                onChange={(checked) => {
                  setLowBatteryAlert(checked)
                  setDirty(true)
                }}
              />
              <Switch
                size="sm"
                label="开机自动启动"
                checked={autostart}
                onChange={(checked) => {
                  setAutostart(checked)
                  setDirty(true)
                }}
              />
              <Switch
                size="sm"
                label="WebGL 弹簧与折射动画"
                checked={gpuAnimation}
                onChange={(checked) => {
                  setGpuAnimation(checked)
                  setDirty(true)
                }}
              />
            </section>

            <section className="flex flex-wrap items-center gap-2">
              <DialogButton
                size="sm"
                variant="quiet"
                icon={<HugeiconsIcon icon={Notification02Icon} />}
                iconPosition="start"
                onClick={() => postAction({ action: 'testAlert' })}
              >
                测试提醒
              </DialogButton>
              <DialogButton
                size="sm"
                variant="quiet"
                onClick={() => postAction({ action: 'rebuildLinks' })}
              >
                重建桌面入口
              </DialogButton>
            </section>
          </div>
        ) : (
          <div className="mt-3 flex flex-col gap-3.5 overflow-visible">
            <div className="rounded-2xl bg-black/[0.04] p-3.5 dark:bg-white/[0.06]">
              <div className="flex items-center justify-between">
                <span className="text-xs opacity-70">当前版本</span>
                <span className="rounded-full bg-black/8 px-2.5 py-0.5 font-mono text-xs font-semibold dark:bg-white/15">
                  {effectiveUpdate.version}
                </span>
              </div>
              <p className="mt-2.5 text-sm font-medium">{effectiveUpdate.updateStatus}</p>
              {effectiveUpdate.updateProgress > 0 && effectiveUpdate.updateProgress < 100 && (
                <div className="mt-2.5 h-1.5 overflow-hidden rounded-full bg-black/10 dark:bg-white/15">
                  <div
                    className="h-full rounded-full bg-[#1677E8] transition-[width] duration-200"
                    style={{ width: `${Math.min(100, effectiveUpdate.updateProgress)}%` }}
                  />
                </div>
              )}
              {effectiveUpdate.updateNotes && (
                <pre className="mt-3 max-h-40 overflow-y-auto rounded-xl bg-black/[0.04] p-2.5 font-sans text-xs leading-relaxed whitespace-pre-wrap opacity-85 dark:bg-white/[0.06]">
                  {effectiveUpdate.updateNotes}
                </pre>
              )}
            </div>

            <div className="rounded-2xl bg-black/[0.04] p-3.5 dark:bg-white/[0.06]">
              <Switch
                size="sm"
                label="启动时自动检查更新"
                checked={autoCheckUpdate}
                onChange={(checked) => {
                  setAutoCheckUpdate(checked)
                  postAction({ action: 'updateAuto', enabled: checked })
                }}
              />
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <DialogButton
                size="sm"
                variant="primary"
                disabled={!effectiveUpdate.updatePrimaryEnabled}
                icon={<HugeiconsIcon icon={RefreshIcon} />}
                iconPosition="start"
                onClick={() =>
                  postAction(
                    effectiveUpdate.updateAction === 'check'
                      ? { action: 'updateCheck', manual: true }
                      : { action: 'updatePrimary' },
                  )
                }
              >
                {effectiveUpdate.updatePrimaryLabel}
              </DialogButton>
              {effectiveUpdate.canIgnoreUpdate && (
                <DialogButton
                  size="sm"
                  variant="quiet"
                  onClick={() => postAction({ action: 'updateIgnore' })}
                >
                  忽略此版
                </DialogButton>
              )}
              <DialogButton
                size="sm"
                variant="quiet"
                icon={<HugeiconsIcon icon={ArrowUpRight01Icon} />}
                iconPosition="end"
                onClick={() => postAction({ action: 'openReleases' })}
              >
                发布页
              </DialogButton>
            </div>
          </div>
        )}

        <GlassDialogFooter className="mt-3 flex-row! justify-end gap-2">
          {tab === 'settings' || dirty ? (
            <>
              <GlassDialogClose className="h-9! px-4! text-[13px]!" onClick={handleCancel}>
                取消
              </GlassDialogClose>
              <DialogButton
                variant="primary"
                size="md"
                onClick={handleSave}
              >
                保存设置
              </DialogButton>
            </>
          ) : (
            <GlassDialogClose variant="solid" className="h-9! px-4! text-[13px]!">
              完成
            </GlassDialogClose>
          )}
        </GlassDialogFooter>
      </GlassDialogContent>
    </GlassDialog>
  )
}
