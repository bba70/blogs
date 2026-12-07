import { Envelope, GithubLogo, Newspaper } from './blogIcons'
import './ProfileLinks.css'

export default function ProfileLinks() {
  return (
    <nav className="profile-links" aria-label="作者卡片快捷入口">
      <a className="profile-links__link" href="https://github.com/bba70">
        <GithubLogo size={24} aria-hidden="true" />
        <span className="profile-links__label">GitHub</span>
      </a>
      <a className="profile-links__link" href="mailto:bba70c@163.com">
        <Envelope size={24} aria-hidden="true" />
        <span className="profile-links__label">邮箱</span>
      </a>
      <a className="profile-links__link" href="/api/v1/rss.xml">
        <Newspaper size={24} aria-hidden="true" />
        <span className="profile-links__label">RSS</span>
      </a>
    </nav>
  )
}
