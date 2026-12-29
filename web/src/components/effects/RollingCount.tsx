import './RollingCount.css'

function reelFor(digit: string) {
  const target = Number(digit)
  return [0, Math.floor(target / 3), Math.floor(target * 2 / 3), target].join('\n')
}

// The real number reserves its final width and is the only text read or copied.
export default function RollingCount({ value }: { value?: number }) {
  if (value == null) return '—'
  if (value === 0) return '0'

  return (
    <span className="rolling-count">
      <span className="rolling-count__value">{value}</span>
      <span aria-hidden="true" className="rolling-count__reels">
        {String(value).split('').map((digit, i) => (
          <span
            key={`${i}-${digit}`}
            data-digits={reelFor(digit)}
            style={{ animationDelay: `${Math.min(i, 4) * 35}ms` }}
          />
        ))}
      </span>
    </span>
  )
}
