import { useState } from 'react'
import { Link } from 'react-router'
import { ArrowUpRight, Flask } from '@/components/blogIcons'
import './LabPage.css'

interface LabExperiment {
  id: string
  number: string
  title: string
  subtitle: string
  status: '运行中' | '持续迭代'
  summary: string
  tags: string[]
  to?: string
  href?: string
}

const experiments: LabExperiment[] = [
  {
    id: 'silver-swiss',
    number: 'EXP.01',
    title: '银盐冷灰 × 瑞士网格设计系统',
    subtitle: 'Design System & Typography',
    status: '运行中',
    summary: '以 97% 银盐冷灰白与黑曜墨灰为基底，将瑞士朱砂控制在 1% 以下，用三声部字阶与 1px 细线替代厚重卡片与阴影。',
    tags: ['设计系统', '排印', 'CSS'],
    to: '/blog',
  },
  {
    id: 'moments-notebook',
    number: 'EXP.02',
    title: '动态图文手账时间线',
    subtitle: 'Moments & Lightbox',
    status: '运行中',
    summary: '面向单作者的轻量化图文记录流，支持多图自适应拼图、原生 dialog 灯箱以及栏目与单条双层可见性控制。',
    tags: ['React', 'Go', '交互'],
    to: '/moments',
  },
  {
    id: 'markdown-pipeline',
    number: 'EXP.03',
    title: '长文阅读与 Markdown 写作流',
    subtitle: 'Milkdown & Reading Experience',
    status: '持续迭代',
    summary: '基于 Milkdown 编辑器与自研分级目录、阅读进度条、代码块昼白高亮和本地包导入，打通写作到阅读的完整闭环。',
    tags: ['Milkdown', 'TypeScript', '工作流'],
    to: '/blog',
  },
]

const paletteTokens = [
  { name: 'Canvas', token: '--color-canvas', hex: '#FFFFFF' },
  { name: 'Silver Soft', token: '--color-soft', hex: '#F5F6F8' },
  { name: 'Obsidian Ink', token: '--color-ink', hex: '#0F1115' },
  { name: 'Swiss Vermilion', token: '--color-primary', hex: '#D93829' },
]

export default function LabPage() {
  const [selectedToken, setSelectedToken] = useState(paletteTokens[3])

  return (
    <div className="lab-page">
      <header className="lab-hero">
        <div className="lab-shell">
          <p className="lab-hero__eyebrow">INDEX / LAB</p>
          <h1>
            <span>试验田</span>
            <span className="lab-hero__sub" aria-hidden="true">Experiments &amp; playground</span>
          </h1>
          <p className="lab-hero__desc">
            博客之外的长期技术试验田——记录正在运行的交互实验、排版方案与工程工具。
          </p>
        </div>
      </header>

      <div className="lab-shell lab-body">
        <section className="lab-section" aria-labelledby="lab-projects-title">
          <div className="lab-section__heading">
            <h2 id="lab-projects-title">
              <span className="section-accent-bar" aria-hidden="true" />
              进行中的实验
            </h2>
            <span className="lab-section__count">{String(experiments.length).padStart(2, '0')} ITEMS</span>
          </div>

          <div className="lab-grid">
            {experiments.map((item) => {
              const cardInner = (
                <>
                  <div className="lab-card__top">
                    <span className="lab-card__num">{item.number}</span>
                    <span className="lab-card__status">
                      <span className="lab-card__dot" aria-hidden="true" />
                      {item.status}
                    </span>
                  </div>
                  <h3>{item.title}</h3>
                  <p className="lab-card__sub">{item.subtitle}</p>
                  <p className="lab-card__summary">{item.summary}</p>
                  <div className="lab-card__footer">
                    <div className="lab-card__tags">
                      {item.tags.map((tag) => (
                        <span key={tag} className="lab-tag">{tag}</span>
                      ))}
                    </div>
                    <ArrowUpRight className="lab-card__arrow" size={16} aria-hidden="true" />
                  </div>
                </>
              )

              if (item.to) {
                return (
                  <Link key={item.id} to={item.to} className="lab-card">
                    {cardInner}
                  </Link>
                )
              }

              return (
                <a key={item.id} href={item.href} target="_blank" rel="noreferrer" className="lab-card">
                  {cardInner}
                </a>
              )
            })}
          </div>
        </section>

        <section className="lab-section" aria-labelledby="lab-specimen-title">
          <div className="lab-section__heading">
            <h2 id="lab-specimen-title">
              <span className="section-accent-bar" aria-hidden="true" />
              实时样本 · 本站视觉令牌
            </h2>
            <span className="lab-section__count">LIVE SPECIMEN</span>
          </div>

          <div className="lab-specimen">
            <div className="lab-specimen__swatches" role="group" aria-label="设计色板检视">
              {paletteTokens.map((item) => (
                <button
                  key={item.token}
                  type="button"
                  className="lab-swatch"
                  aria-pressed={selectedToken.token === item.token}
                  onClick={() => setSelectedToken(item)}
                >
                  <span className="lab-swatch__chip" style={{ background: item.hex }} aria-hidden="true" />
                  <span className="lab-swatch__meta">
                    <strong>{item.name}</strong>
                    <span>{item.hex}</span>
                  </span>
                </button>
              ))}
            </div>

            <div className="lab-specimen__readout">
              <div className="lab-specimen__badge">
                <Flask size={15} aria-hidden="true" />
                <span>{selectedToken.token}</span>
              </div>
              <p className="lab-specimen__line">
                <span>三声部排印：</span>
                <em className="lab-specimen__serif">Serif 衬线</em>
                <span aria-hidden="true">/</span>
                <strong>Sans 无衬线</strong>
                <span aria-hidden="true">/</span>
                <code>{selectedToken.hex}</code>
              </p>
            </div>
          </div>
        </section>
      </div>
    </div>
  )
}
