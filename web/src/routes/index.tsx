import { createFileRoute, Link, Navigate } from '@tanstack/react-router'
import { ArrowRight, BookOpen, Github, Sparkles } from 'lucide-react'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { useAuth } from '@/lib/auth'
import { detectLang } from '@/lib/lang-detect'

export const Route = createFileRoute('/')({
  component: HomeEntry,
})

function HomeEntry() {
  const { isAuthed } = useAuth()
  if (isAuthed) {
    return <Navigate to="/$lang" params={{ lang: detectLang() }} replace />
  }
  return <PublicLanding />
}

function PublicLanding() {
  const { t, i18n } = useTranslation('landing')
  const lang = i18n.resolvedLanguage === 'en' ? 'en' : 'zh'

  useEffect(() => {
    document.documentElement.lang = lang
  }, [lang])

  return (
    <div className="min-h-svh bg-background text-foreground">
      <header className="mx-auto flex max-w-6xl items-center justify-between gap-4 px-5 py-5 sm:px-8">
        <span className="flex items-center gap-3 text-base font-semibold">
          <span className="grid size-9 place-items-center rounded-lg bg-primary/10 text-primary">
            <Sparkles className="size-5" aria-hidden="true" />
          </span>
          QuantumAtlas
        </span>
        <nav aria-label={t('navigation')} className="flex items-center gap-2 sm:gap-4">
          <Button variant="ghost" size="sm" asChild>
            <a href="https://github.com/IAI-USTC-Quantum/QuantumAtlas">
              <Github className="size-4" aria-hidden="true" /> GitHub
            </a>
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            lang={lang === 'zh' ? 'en' : 'zh'}
            onClick={() => void i18n.changeLanguage(lang === 'zh' ? 'en' : 'zh')}
          >
            {lang === 'zh' ? 'English' : '中文'}
          </Button>
        </nav>
      </header>
      <main className="mx-auto max-w-6xl px-5 pb-16 pt-10 sm:px-8 sm:pt-20">
        <section className="rounded-2xl border border-border bg-gradient-to-br from-primary/10 via-background to-accent/25 px-6 py-12 sm:px-12 sm:py-20">
          <h1 className="max-w-3xl text-4xl font-semibold tracking-tight sm:text-6xl">
            {t('headline')}
          </h1>
          <p className="mt-6 max-w-2xl text-base leading-relaxed text-muted-foreground sm:text-lg">
            {t('description')}
          </p>
          <div className="mt-8 flex flex-wrap gap-3">
            <Button size="lg" asChild>
              <Link to="/login">
                {t('signIn')} <ArrowRight className="size-4" aria-hidden="true" />
              </Link>
            </Button>
            <Button size="lg" variant="outline" asChild>
              <a href="/doc/">
                <BookOpen className="size-4" aria-hidden="true" /> {t('docs')}
              </a>
            </Button>
          </div>
        </section>
        <section className="mt-8 max-w-2xl px-1 sm:px-2">
          <h2 className="text-xl font-semibold">{t('contributeTitle')}</h2>
          <p className="mt-2 leading-relaxed text-muted-foreground">{t('contributeDescription')}</p>
          <a
            className="mt-3 inline-flex items-center gap-2 text-sm font-medium text-primary hover:underline"
            href="/doc/client/contribute-content.html"
          >
            {t('contributionGuide')} <ArrowRight className="size-4" aria-hidden="true" />
          </a>
        </section>
      </main>
    </div>
  )
}
