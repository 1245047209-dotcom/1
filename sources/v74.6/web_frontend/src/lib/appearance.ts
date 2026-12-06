import type { CSSProperties } from 'react'

import type { GlassOptics } from '@/components/liquid-glass/glass-layer'

export type FontOption = {
  value: string
  label: string
  fontFamily: string
}

export const FONT_OPTIONS: readonly FontOption[] = [
  {
    value: 'system',
    label: '系统默认（微软雅黑）',
    fontFamily: "'Microsoft YaHei UI', 'PingFang SC', 'Segoe UI', system-ui, sans-serif",
  },
  {
    value: 'dengxian',
    label: '等线现代（DengXian）',
    fontFamily: "'DengXian', 'Microsoft YaHei UI', sans-serif",
  },
  {
    value: 'yahei-light',
    label: '雅黑轻盈（细体）',
    fontFamily: "'Microsoft YaHei UI Light', 'DengXian Light', 'Microsoft YaHei UI', sans-serif",
  },
  {
    value: 'simhei',
    label: '黑体醒目（SimHei）',
    fontFamily: "'SimHei', 'Microsoft YaHei UI', sans-serif",
  },
  {
    value: 'simsun',
    label: '宋体典雅（SimSun）',
    fontFamily: "'SimSun', 'NSimSun', 'Songti SC', serif",
  },
  {
    value: 'kaiti',
    label: '楷体书韵（KaiTi）',
    fontFamily: "'KaiTi', 'STKaiti', 'BiauKai', serif",
  },
]

const LEGACY_FONT_LABELS: Record<string, FontOption> = {
  'alibaba-thin': {
    value: 'alibaba-thin',
    label: '普惠体 纤细',
    fontFamily: "'Alibaba PuHuiTi 2.0 35 Thin', 'Microsoft YaHei UI', sans-serif",
  },
  'alibaba-light': {
    value: 'alibaba-light',
    label: '普惠体 细体',
    fontFamily: "'Alibaba PuHuiTi 2.0 45 Light', 'Microsoft YaHei UI', sans-serif",
  },
  'alibaba-regular': {
    value: 'alibaba-regular',
    label: '普惠体 常规',
    fontFamily: "'Alibaba PuHuiTi 2.0 55 Regular', 'Microsoft YaHei UI', sans-serif",
  },
  'alibaba-medium': {
    value: 'alibaba-medium',
    label: '普惠体 中等',
    fontFamily: "'Alibaba PuHuiTi 2.0 65 Medium', 'Microsoft YaHei UI', sans-serif",
  },
  'alibaba-semibold': {
    value: 'alibaba-semibold',
    label: '普惠体 半粗',
    fontFamily: "'Alibaba PuHuiTi 2.0 75 SemiBold', 'Microsoft YaHei UI', sans-serif",
  },
  'alibaba-bold': {
    value: 'alibaba-bold',
    label: '普惠体 粗体',
    fontFamily: "'Alibaba PuHuiTi 2.0 85 Bold', 'Microsoft YaHei UI', sans-serif",
  },
}

export function getFontOptions(currentValue?: string): FontOption[] {
  if (!currentValue || FONT_OPTIONS.some((opt) => opt.value === currentValue)) {
    return [...FONT_OPTIONS]
  }
  const legacy = LEGACY_FONT_LABELS[currentValue]
  if (legacy) return [...FONT_OPTIONS, legacy]
  return [...FONT_OPTIONS]
}

function lerp(a: number, b: number, t: number): number {
  return a + (b - a) * t
}

export type GlassSurfaceConfig = {
  dialog: {
    tint: number
    blur: number
    optics: GlassOptics
  }
  card: {
    tint: number
    blur: number
    optics: GlassOptics
  }
  ambientOpacity: number
  rowStyle: CSSProperties
  buttonGroupMaterial: 'clear' | 'tinted'
  buttonGroupClassName: string
}

export function computeGlassSurface({
  glass,
  glassLevel,
  theme,
}: {
  glass: boolean
  glassLevel: number
  theme: 'light' | 'dark'
}): GlassSurfaceConfig {
  const level = Math.max(0, Math.min(1, glassLevel))

  if (!glass) {
    return {
      dialog: {
        tint: theme === 'dark' ? 0.96 : 0.98,
        blur: 0,
        optics: {
          tintColor: theme === 'dark' ? '#131a27' : '#f8fafc',
          refraction: 0,
          bendDepth: 0,
          dispersion: 0,
          saturation: 1,
          frostMix: 1,
          frostEdge: 1,
          borderAlpha: theme === 'dark' ? 0.16 : 0.1,
          dark: {
            tint: 0.96,
            tintColor: '#131a27',
            borderColor: '#ffffff',
            borderAlpha: 0.16,
          },
        },
      },
      card: {
        tint: theme === 'dark' ? 0.96 : 0.98,
        blur: 0,
        optics: {
          tintColor: theme === 'dark' ? '#141b28' : '#ffffff',
          refraction: 0,
          bendDepth: 0,
          dispersion: 0,
          saturation: 1,
          borderAlpha: theme === 'dark' ? 0.14 : 0.08,
          dark: {
            tint: 0.96,
            tintColor: '#141b28',
            borderColor: '#ffffff',
            borderAlpha: 0.14,
          },
        },
      },
      ambientOpacity: 0,
      rowStyle: {
        backgroundColor: theme === 'dark' ? '#141b28' : '#ffffff',
      },
      buttonGroupMaterial: 'tinted',
      buttonGroupClassName: 'bg-white text-slate-900 dark:bg-slate-800 dark:text-slate-100',
    }
  }

  const dialogDarkTint = lerp(0.88, 0.34, level)
  const dialogDarkBorderAlpha = lerp(0.35, 0.92, level)
  const cardDarkTint = lerp(0.88, 0.28, level)
  const cardDarkBorderAlpha = lerp(0.22, 0.75, level)

  return {
    dialog: {
      tint: theme === 'dark' ? dialogDarkTint : lerp(0.9, 0.38, level),
      blur: lerp(18, 2.5, level),
      optics: {
        refraction: lerp(0.15, 2.4, level),
        bendDepth: lerp(0.2, 1.5, level),
        bendCurve: lerp(18, 7, level),
        dispersion: lerp(0, 0.45, level),
        saturation: lerp(1.0, 2.1, level),
        frostMix: lerp(0.98, 0.72, level),
        frostEdge: lerp(1.0, 1.35, level),
        borderAlpha: theme === 'dark' ? dialogDarkBorderAlpha : lerp(0.06, 0.18, level),
        dark: {
          tint: dialogDarkTint,
          tintColor: '#000000',
          borderColor: '#ffffff',
          borderAlpha: dialogDarkBorderAlpha,
        },
      },
    },
    card: {
      tint: theme === 'dark' ? cardDarkTint : lerp(0.94, 0.44, level),
      blur: lerp(14, 1.2, level),
      optics: {
        refraction: lerp(0.15, 2.2, level),
        bendDepth: lerp(0.2, 1.4, level),
        bendCurve: lerp(18, 7, level),
        dispersion: lerp(0, 0.4, level),
        saturation: lerp(1.0, 2.0, level),
        borderAlpha: theme === 'dark' ? cardDarkBorderAlpha : lerp(0.04, 0.16, level),
        dark: {
          tint: cardDarkTint,
          tintColor: '#1e2430',
          borderColor: '#ffffff',
          borderAlpha: cardDarkBorderAlpha,
        },
      },
    },
    ambientOpacity: lerp(0.35, 1.0, level),
    rowStyle: {
      backgroundColor:
        theme === 'dark'
          ? `rgba(20, 27, 40, ${lerp(0.92, 0.42, level).toFixed(3)})`
          : `rgba(255, 255, 255, ${lerp(0.94, 0.52, level).toFixed(3)})`,
      backdropFilter: `blur(${lerp(14, 4, level).toFixed(1)}px) saturate(${Math.round(lerp(100, 170, level))}%)`,
    },
    buttonGroupMaterial: 'clear',
    buttonGroupClassName: '',
  }
}
