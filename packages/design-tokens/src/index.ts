import css from './tokens.css?raw'

function token(name: string): string {
  const value = css.match(new RegExp(`--${name}:\\s*([^;]+);`))?.[1]
  if (!value) throw new Error(`Missing design token: ${name}`)
  return value.trim()
}

export const brandPrimary = token('brand-primary')
export const brandWarning = token('brand-accent')
export const brandFontFamily = token('brand-font')
