import type { ButtonHTMLAttributes, ReactNode } from 'react'

export type DialogButtonVariant = 'quiet' | 'primary' | 'danger' | 'success'
export type DialogButtonSize = 'sm' | 'md'

const VARIANT_CLASSES: Record<DialogButtonVariant, string> = {
  quiet:
    'bg-black/[0.07] text-slate-900 hover:bg-black/[0.12] dark:bg-white/[0.13] dark:text-white dark:hover:bg-white/[0.2]',
  primary: 'bg-[#1677E8] text-white hover:bg-[#1366cb]',
  danger:
    'bg-red-500/12 text-red-600 hover:bg-red-500/20 dark:bg-red-500/20 dark:text-red-300 dark:hover:bg-red-500/30',
  success:
    'bg-emerald-500/16 text-emerald-700 disabled:opacity-100 dark:bg-emerald-500/24 dark:text-emerald-300',
}

const SIZE_CLASSES: Record<DialogButtonSize, string> = {
  sm: 'h-8 gap-1.5 px-3.5 text-[13px] [&_svg]:size-3.5',
  md: 'h-9 gap-2 px-4 text-[13px] [&_svg]:size-4',
}

export function DialogButton({
  children,
  variant = 'quiet',
  size = 'sm',
  icon,
  iconPosition = 'start',
  className = '',
  type = 'button',
  ...rest
}: {
  children?: ReactNode
  variant?: DialogButtonVariant
  size?: DialogButtonSize
  icon?: ReactNode
  iconPosition?: 'start' | 'end'
  className?: string
} & Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'children' | 'className'>) {
  return (
    <button
      data-glass-pick=""
      type={type}
      className={`inline-flex shrink-0 cursor-pointer items-center justify-center rounded-full font-semibold whitespace-nowrap transition-[background-color,scale] duration-150 outline-none select-none focus-visible:ring-2 focus-visible:ring-[#3291FF] active:scale-[0.97] disabled:cursor-not-allowed disabled:opacity-45 [&_svg]:shrink-0 ${SIZE_CLASSES[size]} ${VARIANT_CLASSES[variant]} ${className}`}
      {...rest}
    >
      {icon && iconPosition === 'start' && icon}
      {children}
      {icon && iconPosition === 'end' && icon}
    </button>
  )
}
