import { Link } from 'react-router'
import AuthorAvatar from '@/components/AuthorAvatar'
import ProfileLinks from '@/components/ProfileLinks'
import { ArrowUpRight } from '@/components/blogIcons'
import './AboutPage.css'

const techStack = [
  'Go',
  'chi',
  'PostgreSQL',
  'React',
  'TypeScript',
  'Vite',
  'Tailwind CSS',
  'Milkdown',
  'Lucide',
]

export default function AboutPage() {
  return (
    <div className="about-page">
      <header className="about-hero">
        <div className="about-shell">
          <p className="about-hero__eyebrow">INDEX / ABOUT</p>
          <h1>
            <span>关于</span>
            <span className="about-hero__sub" aria-hidden="true">Author, craft &amp; colophon</span>
          </h1>
          <p className="about-hero__desc">
            关于我、这座个人站点，以及为什么依然选择自己写代码维护博客。
          </p>
        </div>
      </header>

      <div className="about-shell about-layout">
        <main className="about-main">
          <section className="about-section" aria-labelledby="about-me-title">
            <h2 id="about-me-title">
              <span className="section-accent-bar" aria-hidden="true" />
              关于我
            </h2>
            <p>
              你好，我是 <strong>bba70</strong>，一名独立开发者与写作者。白天和夜晚的大部分时间都在与代码、产品细节和界面排版打交道。
            </p>
            <p>
              相比追逐短暂的流量，我更习惯把思考沉淀成可长期回看的文字——无论是解决一个具体的工程问题，还是记录某天夜里的一个念头。
            </p>
          </section>

          <section className="about-section" aria-labelledby="about-site-title">
            <h2 id="about-site-title">
              <span className="section-accent-bar" aria-hidden="true" />
              关于「逃跑计划」
            </h2>
            <p>
              「逃跑计划」既是我的单作者个人博客，也是一块长期维护的技术试验田。站内内容按厚度自然分成几层：
            </p>
            <ul className="about-list">
              <li>
                <Link to="/blog">文章 <ArrowUpRight size={14} aria-hidden="true" /></Link>
                <span>成体系的技术记录、产品观察与深度复盘。</span>
              </li>
              <li>
                <Link to="/moments">动态 <ArrowUpRight size={14} aria-hidden="true" /></Link>
                <span>不必成篇的日常碎片、光影与图文手账。</span>
              </li>
              <li>
                <Link to="/lab">试验田 <ArrowUpRight size={14} aria-hidden="true" /></Link>
                <span>正在折腾的设计系统、交互实验与工程工具。</span>
              </li>
            </ul>
          </section>

          <section className="about-section" aria-labelledby="about-colophon-title">
            <h2 id="about-colophon-title">
              <span className="section-accent-bar" aria-hidden="true" />
              技术与设计（Colophon）
            </h2>
            <p>
              本站后端保持克制的模块化单体，前端采用「银盐冷灰 × 瑞士网格」视觉语言与 Lucide 1.65px 单线图标体系，所有界面均围绕清爽阅读与长期可维护性构建。
            </p>
            <div className="about-stack">
              {techStack.map((item) => (
                <span key={item} className="about-stack__pill">{item}</span>
              ))}
            </div>
          </section>
        </main>

        <aside className="about-aside" aria-label="作者名片">
          <div className="about-card">
            <AuthorAvatar editable={false} className="about-card__avatar" />
            <h2 className="about-card__name">bba70</h2>
            <p className="about-card__role">独立开发者 <span>/</span> 写作者</p>
            <p className="about-card__bio">在代码、产品与日常之间，记录值得长期保留的想法。</p>
            <div className="about-card__links">
              <ProfileLinks />
            </div>
          </div>
        </aside>
      </div>
    </div>
  )
}
