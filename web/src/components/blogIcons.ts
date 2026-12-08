import { createElement, type ComponentType } from 'react'
import {
  Archive as LucideArchive,
  ArrowDown as LucideArrowDown,
  ArrowRight as LucideArrowRight,
  ArrowUp as LucideArrowUp,
  ArrowUpRight as LucideArrowUpRight,
  BookOpen as LucideBookOpen,
  Calendar as LucideCalendar,
  Camera as LucideCamera,
  Check as LucideCheck,
  ChevronDown as LucideChevronDown,
  ChevronUp as LucideChevronUp,
  Clock as LucideClock,
  Code as LucideCode,
  Copy as LucideCopy,
  Ellipsis as LucideEllipsis,
  FileText as LucideFileText,
  FlaskConical as LucideFlask,
  Globe as LucideGlobe,
  Hash as LucideHash,
  House as LucideHouse,
  Library as LucideLibrary,
  Link2 as LucideLink2,
  Lock as LucideLock,
  Mail as LucideMail,
  NotebookText as LucideNotebookText,
  PenLine as LucidePenLine,
  Plus as LucidePlus,
  Rss as LucideRss,
  Search as LucideSearch,
  User as LucideUser,
  Users as LucideUsers,
  X as LucideX,
  type LucideProps,
} from 'lucide-react'

const DEFAULT_STROKE_WIDTH = 1.65

function withStroke(Icon: ComponentType<LucideProps>) {
  return function BlogIcon({ strokeWidth = DEFAULT_STROKE_WIDTH, ...props }: LucideProps) {
    return createElement(Icon, { strokeWidth, ...props })
  }
}

export const Archive = withStroke(LucideArchive)
export const ArrowDown = withStroke(LucideArrowDown)
export const ArrowRight = withStroke(LucideArrowRight)
export const ArrowUp = withStroke(LucideArrowUp)
export const ArrowUpRight = withStroke(LucideArrowUpRight)
export const BookOpen = withStroke(LucideBookOpen)
export const Books = withStroke(LucideLibrary)
export const Calendar = withStroke(LucideCalendar)
export const Camera = withStroke(LucideCamera)
export const CaretDown = withStroke(LucideChevronDown)
export const CaretUp = withStroke(LucideChevronUp)
export const Check = withStroke(LucideCheck)
export const Clock = withStroke(LucideClock)
export const Code = withStroke(LucideCode)
export const Copy = withStroke(LucideCopy)
export const DotsThree = withStroke(LucideEllipsis)
export const Envelope = withStroke(LucideMail)
export const FileText = withStroke(LucideFileText)
export const Flask = withStroke(LucideFlask)
export const Globe = withStroke(LucideGlobe)
export const Hash = withStroke(LucideHash)
export const House = withStroke(LucideHouse)
export const LinkSimple = withStroke(LucideLink2)
export const Lock = withStroke(LucideLock)
export const MagnifyingGlass = withStroke(LucideSearch)
export const Notebook = withStroke(LucideNotebookText)
export const PenLine = withStroke(LucidePenLine)
export const Plus = withStroke(LucidePlus)
export const Rss = withStroke(LucideRss)
export const UserCircle = withStroke(LucideUser)
export const Users = withStroke(LucideUsers)
export const X = withStroke(LucideX)

export function GithubLogo({ size = 24, strokeWidth = DEFAULT_STROKE_WIDTH, ...props }: LucideProps) {
  return createElement(
    'svg',
    {
      width: size,
      height: size,
      viewBox: '0 0 24 24',
      fill: 'none',
      stroke: 'currentColor',
      strokeWidth,
      strokeLinecap: 'round',
      strokeLinejoin: 'round',
      ...props,
    },
    createElement('path', {
      d: 'M15 22v-4a4.8 4.8 0 0 0-1-3.5c3 0 6-2 6-5.5.08-1.25-.27-2.48-1-3.5.28-1.15.28-2.35 0-3.5 0 0-1 0-3 1.5-2.64-.5-5.36-.5-8 0C6 2 5 2 5 2c-.3 1.15-.3 2.35 0 3.5A5.4 5.4 0 0 0 4 9c0 3.5 3 5.5 6 5.5-.39.49-.68 1.05-.85 1.65-.17.6-.22 1.23-.15 1.85v4',
    }),
    createElement('path', { d: 'M9 18c-4.51 2-5-2-7-2' }),
  )
}
