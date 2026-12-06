import { HugeiconsIcon } from '@hugeicons/react'
import {
  Add01Icon,
  ArrowRight01Icon,
  CheckIcon,
  MoreVerticalIcon,
  RefreshIcon,
  Settings02Icon,
} from '@hugeicons/core-free-icons'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'

import {
  GlassBadge,
  GlassButton,
  GlassCard,
} from '@/components/liquid-glass'
import {
  GlassDropdownMenu,
  GlassDropdownMenuContent,
  GlassDropdownMenuItem,
  GlassDropdownMenuSeparator,
  GlassDropdownMenuTrigger,
} from '@/components/liquid-glass/glass-dropdown-menu'
import { GlassToaster, toast } from '@/components/liquid-glass/glass-toast'
import { AddDeviceDialog } from '@/components/AddDeviceDialog'
import { BatteryRing } from '@/components/BatteryRing'
import { DeviceDetailDialog } from '@/components/DeviceDetailDialog'
import { SettingsDialog } from '@/components/SettingsDialog'
import { TitleBar } from '@/components/TitleBar'
import { computeGlassSurface } from '@/lib/appearance'
import {
  isWebView,
  postAction,
  resolveAssetUrl,
  subscribeMessages,
  type DeviceEntry,
  type SearchStateMessage,
  type SettingsMessage,
  type SnapshotMessage,
  type UpdateStateMessage,
} from '@/lib/nexus-bridge'

type RefreshPhase = 'idle' | 'spinning' | 'done'

function RefreshIconGlyph({ phase }: { phase: RefreshPhase }) {
  if (phase === 'spinning') {
    return (
      <svg
        viewBox="0 0 24 24"
        fill="none"
        aria-hidden="true"
        className="size-4 animate-spin [animation-duration:650ms]"
      >
        <circle cx="12" cy="12" r="8.5" stroke="currentColor" strokeWidth="2.6" strokeOpacity="0.3" />
        <path
          d="M12 3.5a8.5 8.5 0 1 1-6.01 2.49"
          stroke="currentColor"
          strokeWidth="2.6"
          strokeLinecap="round"
        />
      </svg>
    )
  }
  if (phase === 'done') {
    return <HugeiconsIcon icon={CheckIcon} className="size-4" />
  }
  return <HugeiconsIcon icon={RefreshIcon} className="size-4" />
}

const INITIAL_SNAPSHOT: SnapshotMessage = {
  type: 'snapshot',
  theme: 'light',
  font: 'system',
  glass: true,
  glassLevel: 0.48,
  gpu: true,
  summary: '正在连接设备…',
  summaryLow: false,
  updated: '',
  refreshing: false,
  rings: [],
  devices: [],
  earbudNote: '',
}

function readInitialQuery(): { theme: 'light' | 'dark'; glass: boolean; font: string } {
  const params = new URLSearchParams(window.location.search)
  const t = params.get('theme') === 'dark' ? 'dark' : 'light'
  const g = params.get('glass') !== '0'
  const f = params.get('font') || 'system'
  return { theme: t, glass: g, font: f }
}

export function App() {
  const init = useMemo(readInitialQuery, [])
  const [snapshot, setSnapshot] = useState<SnapshotMessage>(() => ({
    ...INITIAL_SNAPSHOT,
    theme: init.theme,
    glass: init.glass,
    font: init.font,
  }))
  const [settings, setSettings] = useState<SettingsMessage | null>(null)
  const [updateState, setUpdateState] = useState<UpdateStateMessage | null>(null)
  const [searchState, setSearchState] = useState<SearchStateMessage | null>(null)

  const [selectedDeviceId, setSelectedDeviceId] = useState<string | null>(null)
  const [detailOpen, setDetailOpen] = useState(false)
  const [addOpen, setAddOpen] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [settingsTab, setSettingsTab] = useState<'settings' | 'updates'>('settings')

  const [previewOverride, setPreviewOverride] = useState<{
    theme?: 'light' | 'dark'
    glass?: boolean
    glassLevel?: number
    font?: string
  } | null>(null)

  const dragIdRef = useRef<string | null>(null)
  const [dragOverId, setDragOverId] = useState<string | null>(null)
  const [refreshPhase, setRefreshPhase] = useState<RefreshPhase>('idle')
  const minSpinTimerRef = useRef<number | null>(null)
  const doneTimerRef = useRef<number | null>(null)
  const spinMinDoneRef = useRef(false)
  const refreshingRef = useRef(snapshot.refreshing)
  refreshingRef.current = snapshot.refreshing

  const finishRefresh = useCallback(() => {
    setRefreshPhase('done')
    if (doneTimerRef.current !== null) {
      window.clearTimeout(doneTimerRef.current)
    }
    doneTimerRef.current = window.setTimeout(() => {
      doneTimerRef.current = null
      setRefreshPhase('idle')
    }, 950)
  }, [])

  const triggerRefresh = useCallback(() => {
    if (refreshPhase === 'spinning') return
    if (minSpinTimerRef.current !== null) {
      window.clearTimeout(minSpinTimerRef.current)
      minSpinTimerRef.current = null
    }
    if (doneTimerRef.current !== null) {
      window.clearTimeout(doneTimerRef.current)
      doneTimerRef.current = null
    }
    spinMinDoneRef.current = false
    setRefreshPhase('spinning')
    postAction({ action: 'refresh' })
    minSpinTimerRef.current = window.setTimeout(() => {
      minSpinTimerRef.current = null
      spinMinDoneRef.current = true
      if (!refreshingRef.current) {
        finishRefresh()
      }
    }, 800)
  }, [finishRefresh, refreshPhase])

  useEffect(() => {
    if (refreshPhase === 'spinning' && !snapshot.refreshing && spinMinDoneRef.current) {
      finishRefresh()
    }
  }, [finishRefresh, refreshPhase, snapshot.refreshing])

  useEffect(() => {
    return () => {
      if (minSpinTimerRef.current !== null) window.clearTimeout(minSpinTimerRef.current)
      if (doneTimerRef.current !== null) window.clearTimeout(doneTimerRef.current)
    }
  }, [])

  const activeTheme = previewOverride?.theme ?? snapshot.theme
  const activeGlass = previewOverride?.glass ?? snapshot.glass
  const activeGlassLevel = previewOverride?.glassLevel ?? snapshot.glassLevel
  const activeFont = previewOverride?.font ?? snapshot.font

  useLayoutEffect(() => {
    document.documentElement.setAttribute('data-theme', activeTheme)
    document.documentElement.style.colorScheme = activeTheme
    document.documentElement.setAttribute('data-font', activeFont)
    if (isWebView()) {
      postAction({ action: 'themeSync', dark: activeTheme === 'dark' })
    }
  }, [activeTheme, activeFont])

  useEffect(() => {
    return subscribeMessages((msg) => {
      switch (msg.type) {
        case 'snapshot':
          setSnapshot(msg)
          break
        case 'settings':
          setSettings(msg)
          break
        case 'updateState':
          setUpdateState(msg)
          break
        case 'searchState':
          setSearchState(msg)
          break
        case 'openSettings':
          setSettingsTab(msg.page === 'updates' ? 'updates' : 'settings')
          setSettingsOpen(true)
          break
        case 'settingsSaved':
          if (msg.ok) {
            setPreviewOverride(null)
            toast.success('设置已保存')
          } else {
            toast.error(msg.error || '设置保存失败')
          }
          break
        case 'toolFeedback':
          toast.info(msg.feedback)
          break
        default:
          break
      }
    })
  }, [])

  // Keyboard shortcuts aligned with native Nexus window (F5 / Ctrl+R refresh, Ctrl+, settings, Ctrl+Q quit)
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null
      const inInput = target?.tagName === 'INPUT' || target?.tagName === 'TEXTAREA' || target?.tagName === 'SELECT'
      if (e.key === 'F5' || ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'r' && !inInput)) {
        e.preventDefault()
        triggerRefresh()
      } else if ((e.ctrlKey || e.metaKey) && e.key === ',') {
        e.preventDefault()
        setDetailOpen(false)
        setAddOpen(false)
        setSettingsTab('settings')
        setSettingsOpen(true)
      } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'q') {
        e.preventDefault()
        postAction({ action: 'windowQuit' })
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [triggerRefresh])

  const selectedDevice: DeviceEntry | null = useMemo(() => {
    if (!selectedDeviceId) return null
    return snapshot.devices.find((d) => d.id === selectedDeviceId) ?? null
  }, [selectedDeviceId, snapshot.devices])

  const openDetail = useCallback((id: string) => {
    setSelectedDeviceId(id)
    setDetailOpen(true)
  }, [])

  const handlePreviewAppearance = useCallback(
    (patch: { themeMode?: 'system' | 'light' | 'dark'; glass?: boolean; glassLevel?: number; font?: string }) => {
      setPreviewOverride((prev) => {
        const next = { ...(prev ?? {}) }
        if (patch.themeMode !== undefined) {
          next.theme =
            patch.themeMode === 'dark'
              ? 'dark'
              : patch.themeMode === 'light'
                ? 'light'
                : window.matchMedia('(prefers-color-scheme: dark)').matches
                  ? 'dark'
                  : 'light'
        }
        if (patch.glass !== undefined) next.glass = patch.glass
        if (patch.glassLevel !== undefined) next.glassLevel = patch.glassLevel
        if (patch.font !== undefined) next.font = patch.font
        return next
      })
    },
    [],
  )

  const handleRevertAppearance = useCallback(() => {
    setPreviewOverride(null)
  }, [])

  const handleDropReorder = (targetId: string) => {
    const sourceId = dragIdRef.current
    dragIdRef.current = null
    setDragOverId(null)
    if (!sourceId || sourceId === targetId) return
    const ids = snapshot.devices.map((d) => d.id)
    const fromIdx = ids.indexOf(sourceId)
    const toIdx = ids.indexOf(targetId)
    if (fromIdx < 0 || toIdx < 0) return
    const next = [...ids]
    const [moved] = next.splice(fromIdx, 1)
    next.splice(toIdx, 0, moved)
    setSnapshot((prev) => {
      const map = new Map(prev.devices.map((d) => [d.id, d]))
      return { ...prev, devices: next.map((id) => map.get(id)!).filter(Boolean) }
    })
    postAction({ action: 'reorder', ids: next })
  }

  // 4-slot ring grid like iOS Battery widget
  const ringSlots = useMemo(() => {
    const minSlots = Math.max(4, Math.ceil(snapshot.rings.length / 4) * 4)
    return Array.from({ length: minSlots }, (_, i) => snapshot.rings[i])
  }, [snapshot.rings])

  // Modulate GlassCard, dialogs, button group, rows, and ambient field by user glass settings
  const surface = useMemo(
    () => computeGlassSurface({ glass: activeGlass, glassLevel: activeGlassLevel, theme: activeTheme }),
    [activeGlass, activeGlassLevel, activeTheme],
  )

  return (
    <div className="relative grid h-dvh grid-rows-[auto_minmax(0,1fr)] overflow-hidden bg-[var(--nexus-bg)] text-[var(--nexus-text)]">
      {/* Subtle color field behind glass so WebGL2 refraction has rich tones to bend (no CSS filter blur) */}
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 transition-opacity duration-300"
        style={{
          opacity: surface.ambientOpacity,
          background:
            activeTheme === 'dark'
              ? 'radial-gradient(65% 48% at 18% 22%, rgba(37, 99, 235, 0.22), transparent 72%), radial-gradient(58% 45% at 86% 24%, rgba(16, 185, 129, 0.16), transparent 70%), radial-gradient(68% 52% at 50% 90%, rgba(56, 189, 248, 0.14), transparent 75%)'
              : 'radial-gradient(62% 46% at 16% 24%, rgba(59, 130, 246, 0.16), transparent 72%), radial-gradient(56% 42% at 86% 20%, rgba(52, 211, 153, 0.16), transparent 70%), radial-gradient(70% 50% at 52% 92%, rgba(99, 102, 241, 0.11), transparent 74%)',
        }}
      />

      <TitleBar />

      <main className="relative z-10 flex min-h-0 flex-col gap-4 overflow-y-auto px-4 pt-1 pb-5">
        {/* Header bar: Row 1 = title + controls; Row 2 = full-width summary & timestamp */}
        <section className="flex flex-col gap-1">
          <div className="flex items-center justify-between gap-3">
            <h1 className="text-[28px] leading-tight font-bold tracking-tight">设备</h1>
            <div className="flex shrink-0 items-center gap-2">
              <GlassButton
                size="sm"
                material="tinted"
                tempo="quick"
                aria-busy={refreshPhase === 'spinning'}
                className={`h-9! min-w-[84px] px-3.5! text-[13px]! text-white ${
                  refreshPhase === 'spinning'
                    ? 'bg-[#0f62d6]'
                    : refreshPhase === 'done'
                      ? 'bg-[#16A34A]'
                      : 'bg-[#1677E8]'
                }`}
                icon={<RefreshIconGlyph phase={refreshPhase} />}
                iconPosition="start"
                onClick={triggerRefresh}
              >
                {refreshPhase === 'spinning' ? '刷新中' : refreshPhase === 'done' ? '已刷新' : '刷新'}
              </GlassButton>
              <GlassButton
                size="sm"
                material="tinted"
                tempo="quick"
                aria-label="添加设备"
                title="添加设备"
                className="h-9! px-3.5! text-[13px]! bg-[#e4ebf5] text-slate-900 dark:bg-[#243247] dark:text-slate-100"
                icon={<HugeiconsIcon icon={Add01Icon} />}
                iconPosition="start"
                onClick={() => setAddOpen(true)}
              >
                添加
              </GlassButton>
              <GlassButton
                size="sm"
                material="tinted"
                tempo="quick"
                aria-label="设置"
                title="设置"
                className="h-9! px-3.5! text-[13px]! bg-[#e4ebf5] text-slate-900 dark:bg-[#243247] dark:text-slate-100"
                icon={<HugeiconsIcon icon={Settings02Icon} />}
                iconPosition="start"
                onClick={() => {
                  setSettingsTab('settings')
                  setSettingsOpen(true)
                }}
              >
                设置
              </GlassButton>
            </div>
          </div>
          {refreshPhase === 'spinning' ? (
            <p className="flex items-center gap-1.5 text-[13px] text-[#1677E8] dark:text-[#60A5FA]">
              <span className="size-1.5 animate-pulse rounded-full bg-current" />
              <span>正在读取外设电量…</span>
            </p>
          ) : (
            <p className={`text-[13px] ${snapshot.summaryLow ? 'text-[#D92D20] dark:text-[#FF6961]' : 'text-[var(--nexus-muted)]'}`}>
              {snapshot.summary}
              {snapshot.updated ? ` · ${snapshot.updated}` : ''}
            </p>
          )}
        </section>

        {/* Top iOS Battery-style GlassCard widget */}
        <GlassCard
          tint={surface.card.tint}
          blur={surface.card.blur}
          optics={surface.card.optics}
          className="rounded-[24px] p-4"
        >
          <div className="grid grid-cols-4 gap-2">
            {ringSlots.map((ring, idx) => (
              <BatteryRing
                key={ring ? `${ring.id}-${idx}` : `ghost-${idx}`}
                ring={ring}
                onClick={ring ? () => openDetail(ring.id) : undefined}
              />
            ))}
          </div>
        </GlassCard>

        {/* My Devices list */}
        <section className="flex flex-col gap-2">
          <div className="flex items-center justify-between px-1">
            <h2 className="text-[13px] font-semibold text-[var(--nexus-muted)]">我的设备</h2>
            {snapshot.devices.length > 1 && <span className="text-[11px] text-[var(--nexus-caption)]">可拖动调整顺序</span>}
          </div>

          {snapshot.devices.length === 0 ? (
            <GlassCard
              tint={surface.card.tint}
              blur={surface.card.blur}
              optics={surface.card.optics}
              className="rounded-[22px] p-6 text-center"
            >
              <p className="text-sm font-medium text-[var(--nexus-muted)]">暂无已添加设备</p>
              <div className="mt-3 flex justify-center">
                <GlassButton
                  size="sm"
                  material="tinted"
                  className="bg-[#1677E8] text-white"
                  icon={<HugeiconsIcon icon={Add01Icon} />}
                  iconPosition="start"
                  onClick={() => setAddOpen(true)}
                >
                  添加设备
                </GlassButton>
              </div>
            </GlassCard>
          ) : (
            <div className="flex flex-col gap-2.5">
              {snapshot.devices.map((device) => {
                const assetUrl = resolveAssetUrl(device.asset)
                const isCharging = device.power.includes('充电')
                const isDragOver = dragOverId === device.id
                return (
                  <div
                    key={device.id}
                    draggable={snapshot.devices.length > 1}
                    onDragStart={() => {
                      dragIdRef.current = device.id
                    }}
                    onDragOver={(e) => {
                      e.preventDefault()
                      if (dragOverId !== device.id) setDragOverId(device.id)
                    }}
                    onDragLeave={() => {
                      if (dragOverId === device.id) setDragOverId(null)
                    }}
                    onDrop={() => handleDropReorder(device.id)}
                    onDragEnd={() => {
                      dragIdRef.current = null
                      setDragOverId(null)
                    }}
                    style={isDragOver ? undefined : surface.rowStyle}
                    className={`group relative flex items-center gap-2.5 rounded-[20px] border px-3.5 py-3 shadow-xs transition-[transform,border-color,background-color] duration-150 ${
                      isDragOver
                        ? 'border-[#1677E8] bg-white/95 dark:bg-slate-800/95'
                        : 'border-[var(--nexus-border)] hover:bg-[var(--nexus-surface)]'
                    }`}
                  >
                    <button
                      type="button"
                      onClick={() => openDetail(device.id)}
                      className="flex min-w-0 flex-1 cursor-pointer items-center gap-3 text-left outline-none focus-visible:ring-2 focus-visible:ring-[#3291FF]"
                    >
                      <div className="flex size-11 shrink-0 items-center justify-center overflow-hidden rounded-xl border border-black/[0.06] bg-white/90 p-1 dark:border-white/10 dark:bg-white/10">
                        {assetUrl ? (
                          <img src={assetUrl} alt={device.name} className="size-full object-contain" />
                        ) : (
                          <span className="text-[10px] font-semibold opacity-60">{device.kind.toUpperCase()}</span>
                        )}
                      </div>

                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2">
                          <span className="truncate text-[15px] font-semibold">{device.name}</span>
                          {isCharging ? (
                            <GlassBadge className="bg-emerald-500 text-[10px] text-white">充电</GlassBadge>
                          ) : device.low ? (
                            <GlassBadge className="bg-red-500 text-[10px] text-white">低电</GlassBadge>
                          ) : null}
                        </div>
                        <p className="mt-0.5 truncate text-xs text-[var(--nexus-muted)]">{device.status}</p>
                      </div>

                      <div className="shrink-0 text-right">
                        <div className="text-[13px] font-semibold">{device.connection}</div>
                        <div className={`mt-0.5 text-xs font-medium tabular-nums ${device.low ? 'text-[#D92D20] dark:text-[#FF6961]' : 'text-[var(--nexus-muted)]'}`}>
                          {device.details.level}
                        </div>
                      </div>

                      <HugeiconsIcon
                        icon={ArrowRight01Icon}
                        className="size-4 shrink-0 text-[var(--nexus-caption)] transition-transform duration-150 group-hover:translate-x-0.5"
                      />
                    </button>

                    <GlassDropdownMenu over="edge">
                      <GlassDropdownMenuTrigger
                        aria-label={`${device.name} 操作菜单`}
                        className="size-8! h-8! border-0! bg-transparent! px-0! shadow-none! dark:bg-transparent!"
                      >
                        <HugeiconsIcon icon={MoreVerticalIcon} className="size-4 text-[var(--nexus-caption)]" />
                      </GlassDropdownMenuTrigger>
                      <GlassDropdownMenuContent align="end">
                        <GlassDropdownMenuItem onSelect={() => openDetail(device.id)}>查看设备信息</GlassDropdownMenuItem>
                        <GlassDropdownMenuItem onSelect={triggerRefresh}>立即读取</GlassDropdownMenuItem>
                        <GlassDropdownMenuSeparator />
                        <GlassDropdownMenuItem
                          destructive
                          onSelect={() => {
                            postAction({ action: 'remove', id: device.id })
                            toast.info(`已移除 ${device.name}`)
                          }}
                        >
                          移除设备
                        </GlassDropdownMenuItem>
                      </GlassDropdownMenuContent>
                    </GlassDropdownMenu>
                  </div>
                )
              })}
            </div>
          )}

          {snapshot.earbudNote && <p className="px-1 pt-0.5 text-[11px] text-[var(--nexus-caption)]">{snapshot.earbudNote}</p>}
        </section>
      </main>

      <DeviceDetailDialog
        device={selectedDevice}
        devices={snapshot.devices}
        refreshing={snapshot.refreshing}
        open={detailOpen && Boolean(selectedDevice)}
        glass={activeGlass}
        glassLevel={activeGlassLevel}
        theme={activeTheme}
        onOpenChange={setDetailOpen}
        onSelectDevice={setSelectedDeviceId}
        onRemoved={(name) => toast.info(`已移除 ${name}`)}
      />

      <AddDeviceDialog
        open={addOpen}
        onOpenChange={setAddOpen}
        searchState={searchState}
        glass={activeGlass}
        glassLevel={activeGlassLevel}
        theme={activeTheme}
        onNotify={(msg) => toast.success(msg)}
      />

      <SettingsDialog
        open={settingsOpen}
        initialTab={settingsTab}
        onOpenChange={setSettingsOpen}
        settings={settings}
        updateState={updateState}
        savedFont={snapshot.font}
        glass={activeGlass}
        glassLevel={activeGlassLevel}
        theme={activeTheme}
        onPreviewAppearance={handlePreviewAppearance}
        onRevertAppearance={handleRevertAppearance}
      />

      <GlassToaster side="bottom" align="center" gather={false} labels={{ less: '收起', clear: '清除' }} />
    </div>
  )
}

export default App
