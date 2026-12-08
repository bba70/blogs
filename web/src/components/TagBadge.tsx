import { Link } from 'react-router'

export default function TagBadge({ name, active }: { name: string; active?: boolean }) {
  return (
    <Link
      to={`/topics?tag=${encodeURIComponent(name)}`}
      className={`inline-flex min-h-[25px] items-center rounded-full border px-2.5 text-xs leading-none transition-colors [@media(pointer:coarse)]:min-h-11 [@media(pointer:coarse)]:px-3.5 ${
        active
          ? 'border-ink bg-ink text-white'
          : 'border-[rgb(15_17_21/11%)] bg-transparent text-muted hover:border-[rgb(15_17_21/36%)] hover:bg-canvas hover:text-ink'
      }`}
    >
      {name}
    </Link>
  )
}
