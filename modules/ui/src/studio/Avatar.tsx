import styles from './Studio.module.css'

const swatches = [
  '#dce8ed',
  '#dce7f5',
  '#e7e0f8',
  '#f5dabc',
  '#f4e6d8',
  '#d9e9ea',
  '#e1e9dc',
  '#e5e3f2',
  '#f1e0e5',
  '#dce9ea',
  '#eee4f1',
]

export function initials(name: string) {
  return name
    .trim()
    .split(/\s+/)
    .slice(0, 2)
    .map((word) => [...word][0])
    .join('')
    .toUpperCase()
}

export function Avatar({
  name,
  size = 40,
  id = name,
}: {
  name: string
  size?: number
  id?: string
}) {
  const index = [...id].reduce((value, c) => (value * 31 + c.charCodeAt(0)) >>> 0, 0)
  const background = swatches[index % swatches.length]
  return (
    <span
      aria-hidden
      className={styles.avatar}
      style={{
        width: size,
        height: size,
        fontSize: Math.round(size * 0.34),
        background,
        color: '#4a535c',
      }}
    >
      {initials(name)}
    </span>
  )
}
