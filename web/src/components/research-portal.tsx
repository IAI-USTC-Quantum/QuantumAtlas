import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArrowRight, ArrowUpRight, BookOpen, Download, Library, Orbit, Search, Telescope, Terminal,
} from 'lucide-react'

import { CliQuickstart } from '@/components/cli-quickstart'
import { ThemeToggle } from '@/components/theme-toggle'
import { Button } from '@/components/ui/button'
import { useLang } from '@/hooks/use-lang'

// Enter through the main site's shared-session bootstrap. The child site
// requires its own session even when the user is logged in to the main app.
export const pursuitEntry = 'https://qatlas.chenzhaoyun.com/pursuit-session/'

export function PortalHeader() {
  const { t } = useTranslation('home')
  const lang = useLang()
  return (
    <header className="flex items-center gap-2 py-4 max-[370px]:gap-1 sm:gap-4 sm:py-7">
      <Link to="/$lang" params={{ lang }} className="mr-auto flex items-center gap-2 text-base font-semibold tracking-tight max-[370px]:text-sm sm:text-xl">
        <Orbit className="size-7 text-primary max-[370px]:hidden" strokeWidth={1.8} />
        QuantumAtlas
      </Link>
      <a href="#cli" className="inline-flex items-center gap-1 text-sm font-medium text-primary hover:underline">
        <Terminal className="hidden size-4 sm:block" />CLI
      </a>
      <a href="/doc/" className="hidden text-sm text-muted-foreground hover:text-primary sm:inline">{t('docs')}</a>
      <Link to="/$lang" params={{ lang: lang === 'zh' ? 'en' : 'zh' }} className="px-1 text-sm font-medium hover:text-primary">
        {lang === 'zh' ? 'EN' : '中文'}
      </Link>
      <ThemeToggle />
      <Button asChild size="sm">
        <Link to="/login" search={{ from: '/' + lang }}>{t('signIn')}</Link>
      </Button>
    </header>
  )
}

// Project a family of latitude and longitude curves onto a tilted sphere.
function AtlasFigure() {
  const points = (fixed: number, meridian: boolean) => {
    const segments = []
    for (let i = 0; i <= 96; i++) {
      const a = (i / 96 - 0.5) * Math.PI
      const u = meridian ? fixed : a
      const v = meridian ? a : fixed
      const x = Math.sin(u) * Math.cos(v)
      const y = Math.sin(v) * 0.95 + Math.cos(u) * Math.cos(v) * 0.31
      segments.push([x * 149, y * 149].map(n => n.toFixed(2)).join(','))
    }
    return segments.join(' ')
  }
  return (
    <svg aria-hidden="true" viewBox="-240 -195 480 390" fill="none"
      className="pointer-events-none absolute -right-36 -top-16 h-[125%] opacity-20 sm:-right-20 sm:opacity-35 lg:inset-y-0 lg:right-0 lg:h-full lg:w-[44%] lg:opacity-100">
      <defs>
        <radialGradient id="atlas-glow">
          <stop stopColor="#48c99c" stopOpacity=".2" />
          <stop offset="1" stopColor="#48c99c" stopOpacity="0" />
        </radialGradient>
        <linearGradient id="atlas-grid" x1="0" x2="1" y1="0" y2="1">
          <stop stopColor="#e1ffce" />
          <stop offset="1" stopColor="#4fc6b4" />
        </linearGradient>
      </defs>
      <circle r="194" fill="url(#atlas-glow)" />
      <g stroke="#9be4cd" strokeWidth=".65" opacity=".5">
        <path d="M-232 0H232M0 -188V188" strokeDasharray="2 6" />
        <circle r="176" strokeDasharray="1 6" />
        <ellipse rx="222" ry="74" transform="rotate(31)" strokeDasharray="5 6" />
      </g>
      <g transform="rotate(-28)" stroke="url(#atlas-grid)" strokeWidth=".8" opacity=".7">
        <circle r="149" />
        {Array.from({ length: 21 }, (_, i) => (i - 10) * Math.PI / 22).map(angle => (
          <g key={angle}>
            <polyline points={points(angle, true)} />
            <polyline points={points(angle, false)} />
          </g>
        ))}
      </g>
      <ellipse rx="224" ry="59" transform="rotate(-26)" stroke="#d3ef98" strokeWidth="1.2"/>
      <g fill="#e1ffa4">
        <circle cx="201" cy="-98" r="5" />
        <circle cx="-140" cy="4" r="4.5" />
        <circle cy="-176" r="3.5" />
      </g>
      <circle cx="106" cy="105" r="5" fill="#b2f7e1" />
      <circle cx="106" cy="105" r="12" stroke="#b2f7e1" strokeOpacity=".65" />
    </svg>
  )
}

export function ResearchPortal() {
  const { t } = useTranslation('home')
  const lang = useLang()
  const navigate = useNavigate()
  const search = (q: string) => navigate({
    to: '/$lang/papers/search', params: { lang }, search: q ? { q } : {},
  })
  const card = 'group relative rounded-2xl border border-border bg-card py-4 pl-16 pr-9 md:p-6 transition-colors hover:border-primary/60 focus-visible:outline-2 focus-visible:outline-primary'
  return (
    <div className="space-y-5 sm:space-y-6">
      <section className="relative isolate overflow-hidden rounded-3xl bg-[#0b3535] text-white">
        <AtlasFigure />
        <div className="relative space-y-4 px-5 py-7 sm:space-y-6 sm:px-12 sm:py-14 lg:max-w-[60%] lg:pr-2">
          <div>
            <div className="mb-4 hidden items-center sm:flex gap-3 font-mono text-xs uppercase tracking-[.18em] text-[#cbeab1]">
              <span className="h-px w-7 bg-current" />QuantumAtlas
            </div>
            <h1 className="text-balance text-[1.65rem] font-semibold leading-tight tracking-tight sm:text-[2.8rem]">
              {t('portalTitle')}
            </h1>
            <p className="mt-3 text-pretty text-sm leading-6 text-[#cde4df] sm:text-base">{t('portalSubtitle')}</p>
          </div>
          <form role="search" className="flex items-center rounded-xl bg-white p-1.5 shadow-md"
            onSubmit={event => {
              event.preventDefault()
              const value = new FormData(event.currentTarget).get('q')
              void search(String(value ?? '').trim())
            }}>
            <Search className="ml-3 hidden size-5 shrink-0 text-[#5d7b75] sm:block" />
            <input name="q" type="search" aria-label={t('searchHint')} placeholder={t('placeholder')}
              className="h-11 min-w-0 flex-1 rounded-lg px-3 text-sm text-[#132e28] outline-none placeholder:text-[#667773] focus-visible:ring-2 focus-visible:ring-emerald-700 sm:text-base" />
            <button className="flex h-11 items-center gap-2 rounded-lg bg-[#ccef9b] px-4 font-semibold text-[#153b32] hover:bg-[#ddffb3]" type="submit">
              {t('searchAction')} <ArrowRight className="hidden size-4 sm:block" />
            </button>
          </form>
          <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs sm:text-sm">
            <span className="text-[#accac2]">{t('examples')}</span>
            {['quantum error correction', '10.1038/s41467-018-07090-4'].map(q => (
              <button key={q} onClick={() => void search(q)}
                className="underline decoration-white/30 underline-offset-4 hover:decoration-white">{q}</button>
            ))}
          </div>
        </div>
      </section>
      <nav className="grid gap-3 md:grid-cols-3 md:gap-4" aria-label={t('tools')}>
        {([
          ['search', Search, 'bg-emerald-100 text-emerald-800', '/$lang/papers/search'],
          ['download', Download, 'bg-sky-100 text-sky-800', '/$lang/downloader'],
          ['pursuit', Telescope, 'bg-amber-100 text-amber-900', null],
        ] as const).map(([key, Icon, color, to]) => {
          const contents = (
            <>
              <div className="absolute inset-x-3.5 top-4 flex items-center justify-between md:static">
                <span className={'rounded-xl p-2 md:p-3 ' + color}><Icon className="size-5 md:size-6" strokeWidth={1.8} /></span>
                {to ? <ArrowRight className="size-5 text-muted-foreground group-hover:text-primary" />
                  : <ArrowUpRight className="size-5 text-muted-foreground group-hover:text-primary" />}
              </div>
              <h2 className="text-lg font-semibold tracking-tight md:mt-5 md:text-xl">{t(key + 'Title')}</h2>
              <p className="mt-1 text-sm leading-5 text-muted-foreground md:mt-2 md:leading-6">{t(key + 'Body')}</p>
            </>
          )
          return to ? <Link key={key} to={to} params={{ lang }} className={card}>{contents}</Link>
            : <a key={key} href={pursuitEntry} className={card}>{contents}</a>
        })}
      </nav>
      <CliQuickstart />
      <nav className="flex flex-wrap items-center justify-center gap-x-6 gap-y-4 py-3 text-sm text-muted-foreground [&_a]:flex [&_a]:items-center [&_a]:gap-2 [&_a:hover]:text-primary">
        <Link to="/$lang/papers" params={{ lang }}><Library className="size-4" />{t('catalog')}</Link>
        <a href="/doc/"><BookOpen className="size-4" />{t('docs')}</a>
        <a href="/doc/guide/search.html"><Search className="size-4" />{t('searchGuide')}</a>
      </nav>
    </div>
  )
}
