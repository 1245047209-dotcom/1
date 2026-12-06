export type RingEntry = {
  id: string
  kind: string
  label: string
  level: number | null
  charging: boolean
}

export type DeviceComponentReading = {
  label: string
  level: string
  time: string
  charging: boolean
}

export type DeviceDetailRow = {
  label: string
  value: string
}

export type DeviceDetail = {
  level: string
  caption: string
  timestamp: string
  detail: string
  source: string
  status: string
  low: boolean
  history: number[]
  historySpan: string
  rows: DeviceDetailRow[]
  components: DeviceComponentReading[]
}

export type DeviceEntry = {
  id: string
  name: string
  kind: string
  status: string
  connection: string
  power: string
  low: boolean
  connected: boolean
  asset: string | null
  details: DeviceDetail
}

export type SnapshotMessage = {
  type: 'snapshot'
  theme: 'light' | 'dark'
  font: string
  glass: boolean
  glassLevel: number
  gpu: boolean
  summary: string
  summaryLow: boolean
  updated: string
  refreshing: boolean
  rings: RingEntry[]
  devices: DeviceEntry[]
  earbudNote: string
}

export type SettingsMessage = {
  type: 'settings'
  themeMode: 'system' | 'light' | 'dark'
  glassBackdrop: boolean
  glassLevel: number
  uiFont?: string
  interval: number
  autoRefresh: boolean
  autostart: boolean
  lowBatteryAlert: boolean
  gpuAnimation: boolean
  version: string
  updateAutoCheck: boolean
  hasUpdate?: boolean
  updateStatus?: string
  updateNotes?: string
  updateProgress?: number
  updatePrimaryLabel?: string
  updatePrimaryEnabled?: boolean
  canIgnoreUpdate?: boolean
  updateAction?: 'check' | 'download' | 'install'
}

export type UpdateStateMessage = {
  type: 'updateState'
  version: string
  hasUpdate: boolean
  updateStatus: string
  updateNotes: string
  updateProgress: number
  updatePrimaryLabel: string
  updatePrimaryEnabled: boolean
  canIgnoreUpdate: boolean
  updateAction: 'check' | 'download' | 'install'
}

export type SearchVariant = {
  label: string
  colors: string[]
}

export type SearchDeviceItem = {
  instanceId: string
  model: string
  subtitle: string
  action: string
  transport: string
  asset: string | null
  aulaEligible: boolean
  selectedModel: string
  selectedVariant: number
  variants: SearchVariant[]
  details: string
  fullDetails: string
}

export type SearchStateMessage = {
  type: 'searchState'
  searchMode: 'usb' | 'bluetooth'
  searchBusy: boolean
  showOther: boolean
  status: string
  placeholderTitle: string
  placeholderDetail: string
  hint: string
  aulaModels: string[]
  searchItems: SearchDeviceItem[]
  feedback?: string
  feedbackError?: boolean
}

export type IncomingMessage =
  | SnapshotMessage
  | SettingsMessage
  | UpdateStateMessage
  | SearchStateMessage
  | { type: 'settingsSaved'; ok: boolean; error?: string }
  | { type: 'toolFeedback'; feedback: string }
  | { type: 'openSettings'; page?: 'settings' | 'updates' }
  | { type: 'close' }

export type OutgoingAction =
  | { action: 'webReady' }
  | { action: 'windowDrag' }
  | { action: 'windowMinimize' }
  | { action: 'windowMaximize' }
  | { action: 'windowClose' }
  | { action: 'windowQuit' }
  | { action: 'themeSync'; dark: boolean }
  | { action: 'refresh' }
  | { action: 'settings' }
  | { action: 'updates' }
  | { action: 'add' }
  | { action: 'remove'; id: string }
  | { action: 'reorder'; ids: string[] }
  | { action: 'querySettings' }
  | {
      action: 'saveSettings'
      interval: number
      autoRefresh: boolean
      autostart: boolean
      lowBatteryAlert: boolean
      gpuAnimation: boolean
      themeMode: 'system' | 'light' | 'dark'
      glassBackdrop: boolean
      glassLevel: number
      uiFont: string
    }
  | { action: 'testAlert' }
  | { action: 'rebuildLinks' }
  | { action: 'openReleases' }
  | { action: 'searchScan'; mode: 'usb' | 'bluetooth'; showOther?: boolean }
  | { action: 'searchShowOther'; enabled: boolean }
  | { action: 'searchSetModel'; instanceId: string; model: string }
  | { action: 'searchSetVariant'; instanceId: string; variant: number }
  | { action: 'searchAdd'; instanceId: string }
  | { action: 'updateCheck'; manual: boolean }
  | { action: 'updatePrimary' }
  | { action: 'updateIgnore' }
  | { action: 'updateInstall' }
  | { action: 'updateAuto'; enabled: boolean }

type WebViewHost = {
  postMessage: (message: string) => void
  addEventListener: (type: 'message', listener: (event: MessageEvent) => void) => void
  removeEventListener: (type: 'message', listener: (event: MessageEvent) => void) => void
}

function getWebView(): WebViewHost | undefined {
  return (window as unknown as { chrome?: { webview?: WebViewHost } }).chrome?.webview
}

export function isWebView(): boolean {
  return Boolean(getWebView())
}

export function resolveAssetUrl(asset?: string | null): string | null {
  if (!asset) return null
  const clean = asset.replace(/^\/+/, '')
  if (isWebView()) {
    if (clean.startsWith('assets/')) {
      return `https://assets.nexus.local/${clean.slice('assets/'.length)}`
    }
    return `https://assets.nexus.local/${clean}`
  }
  if (clean.startsWith('assets/')) {
    return `/nexus-assets/${clean.slice('assets/'.length)}`
  }
  return `/nexus-assets/${clean}`
}

// ── Browser preview mock state (only used outside WebView2) ──

const mockListeners = new Set<(msg: IncomingMessage) => void>()
let mockSettings: SettingsMessage = {
  type: 'settings',
  themeMode: 'light',
  glassBackdrop: true,
  glassLevel: 0.48,
  uiFont: 'system',
  interval: 60,
  autoRefresh: true,
  autostart: true,
  lowBatteryAlert: true,
  gpuAnimation: true,
  version: 'v74.7',
  updateAutoCheck: true,
  hasUpdate: false,
  updateStatus: '当前已是最新版本（预览模式）。',
  updateNotes: '',
  updateProgress: 0,
  updatePrimaryLabel: '检查更新',
  updatePrimaryEnabled: true,
  canIgnoreUpdate: false,
  updateAction: 'check',
}

let mockSnapshot: SnapshotMessage = {
  type: 'snapshot',
  theme: 'light',
  font: 'system',
  glass: true,
  glassLevel: 0.48,
  gpu: true,
  summary: '1 台设备 · 1 台已连接',
  summaryLow: false,
  updated: '更新于 11:30:57',
  refreshing: false,
  earbudNote: '',
  rings: [{ id: 'f87pro', kind: 'keyboard', label: '狼蛛 F87 Pro', level: 87, charging: false }],
  devices: [
    {
      id: 'f87pro',
      name: '狼蛛 F87 Pro',
      kind: 'keyboard',
      status: '电池供电 · 刚刚',
      connection: '2.4G 无线',
      power: '电池供电',
      low: false,
      connected: true,
      asset: 'assets/optimized/keyboard-small.png',
      details: {
        level: '87%',
        caption: '电池供电',
        timestamp: '11:30:57',
        detail: '已通过 2.4G 接收器直接读取硬件电量。',
        source: '2.4G HID 直接读取',
        status: '2.4G 无线',
        low: false,
        history: [92, 91, 90, 89, 88, 87],
        historySpan: '最近耗电记录',
        rows: [
          { label: '连接方式', value: '2.4G 无线' },
          { label: '供电状态', value: '电池供电' },
          { label: '续航', value: '约 42 小时' },
          { label: '读数来源', value: '2.4G HID 直接读取' },
          { label: '读取时间', value: '11:30:57' },
        ],
        components: [],
      },
    },
  ],
}

function emitMock(msg: IncomingMessage) {
  mockListeners.forEach((fn) => fn(msg))
}

function handleMockAction(action: OutgoingAction) {
  switch (action.action) {
    case 'refresh': {
      mockSnapshot = { ...mockSnapshot, refreshing: true }
      emitMock(mockSnapshot)
      setTimeout(() => {
        const now = new Date()
        const hh = String(now.getHours()).padStart(2, '0')
        const mm = String(now.getMinutes()).padStart(2, '0')
        const ss = String(now.getSeconds()).padStart(2, '0')
        const stamp = `${hh}:${mm}:${ss}`
        mockSnapshot = {
          ...mockSnapshot,
          refreshing: false,
          updated: `更新于 ${stamp}`,
          devices: mockSnapshot.devices.map((d) => ({
            ...d,
            status: `${d.power} · 刚刚`,
            details: {
              ...d.details,
              timestamp: stamp,
              rows: d.details.rows.map((r) => (r.label === '读取时间' ? { ...r, value: stamp } : r)),
            },
          })),
        }
        emitMock(mockSnapshot)
      }, 450)
      break
    }
    case 'querySettings':
      emitMock(mockSettings)
      break
    case 'saveSettings':
      mockSettings = {
        ...mockSettings,
        interval: action.interval,
        autoRefresh: action.autoRefresh,
        autostart: action.autostart,
        lowBatteryAlert: action.lowBatteryAlert,
        gpuAnimation: action.gpuAnimation,
        themeMode: action.themeMode,
        glassBackdrop: action.glassBackdrop,
        glassLevel: action.glassLevel,
        uiFont: action.uiFont,
      }
      mockSnapshot = {
        ...mockSnapshot,
        theme:
          action.themeMode === 'dark'
            ? 'dark'
            : action.themeMode === 'light'
              ? 'light'
              : window.matchMedia('(prefers-color-scheme: dark)').matches
                ? 'dark'
                : 'light',
        glass: action.glassBackdrop,
        glassLevel: action.glassLevel,
        font: action.uiFont,
      }
      emitMock(mockSnapshot)
      emitMock({ type: 'settingsSaved', ok: true })
      break
    case 'testAlert':
      emitMock({ type: 'toolFeedback', feedback: '已发送测试提醒（浏览器预览）' })
      break
    case 'rebuildLinks':
      emitMock({ type: 'toolFeedback', feedback: '桌面入口已更新（浏览器预览）' })
      break
    case 'searchScan':
      emitMock({
        type: 'searchState',
        searchMode: action.mode,
        searchBusy: false,
        showOther: Boolean(action.showOther),
        status: action.mode === 'bluetooth' ? '蓝牙扫描完成（预览）' : '已找到 1 个 USB 接收器（预览）',
        placeholderTitle: '',
        placeholderDetail: '',
        hint: '在桌面客户端运行可扫描本机真实 2.4G / USB 与蓝牙外设。',
        aulaModels: ['自动识别', 'F87 Pro', 'F75', 'F99'],
        searchItems:
          action.mode === 'usb'
            ? [
                {
                  instanceId: 'mock-usb-1',
                  model: '狼蛛 F87 Pro',
                  subtitle: '2.4G 无线接收器 · 已添加',
                  action: '已添加',
                  transport: '2.4G',
                  asset: 'assets/optimized/keyboard-small.png',
                  aulaEligible: true,
                  selectedModel: 'F87 Pro',
                  selectedVariant: 0,
                  variants: [
                    { label: '星夜黑', colors: ['#18181b', '#3f3f46'] },
                    { label: '冰川白', colors: ['#f4f4f5', '#60a5fa'] },
                  ],
                  details: 'VID 3554 · PID FA09 · 支持 2.4G 实时电量',
                  fullDetails: '设备型号：狼蛛 F87 Pro\n硬件 ID：USB\\VID_3554&PID_FA09',
                },
              ]
            : [],
      })
      break
    case 'reorder': {
      const byId = new Map(mockSnapshot.devices.map((d) => [d.id, d]))
      const next = action.ids.map((id) => byId.get(id)).filter((d): d is DeviceEntry => Boolean(d))
      if (next.length === mockSnapshot.devices.length) {
        mockSnapshot = { ...mockSnapshot, devices: next }
        emitMock(mockSnapshot)
      }
      break
    }
    case 'updateCheck':
      emitMock({
        type: 'updateState',
        version: mockSettings.version,
        hasUpdate: false,
        updateStatus: '当前已是最新正式版本。',
        updateNotes: '',
        updateProgress: 0,
        updatePrimaryLabel: '检查更新',
        updatePrimaryEnabled: true,
        canIgnoreUpdate: false,
        updateAction: 'check',
      })
      break
    default:
      break
  }
}

export function postAction(action: OutgoingAction): void {
  const wv = getWebView()
  if (wv) {
    wv.postMessage(JSON.stringify(action))
    return
  }
  handleMockAction(action)
}

export function subscribeMessages(handler: (msg: IncomingMessage) => void): () => void {
  const wv = getWebView()
  if (wv) {
    const listener = (event: MessageEvent) => {
      try {
        const data = typeof event.data === 'string' ? JSON.parse(event.data) : event.data
        if (data && typeof data === 'object' && typeof data.type === 'string') {
          handler(data as IncomingMessage)
        }
      } catch {
        // Ignore malformed host frames
      }
    }
    wv.addEventListener('message', listener)
    postAction({ action: 'webReady' })
    return () => wv.removeEventListener('message', listener)
  }

  mockListeners.add(handler)
  const id = window.setTimeout(() => handler(mockSnapshot), 0)
  return () => {
    window.clearTimeout(id)
    mockListeners.delete(handler)
  }
}
