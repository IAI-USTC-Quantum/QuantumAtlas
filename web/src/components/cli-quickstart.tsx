import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ArrowUpRight, BookOpen, Check, Copy, Terminal } from 'lucide-react'

const installers = {
  uv: 'uv tool install qatlas-cli',
  pipx: 'pipx install qatlas-cli',
  pip: 'python -m pip install qatlas-cli',
}

function CommandLine({ command, label }: { command: string; label: string }) {
  const { t } = useTranslation('home')
  const code = useRef<HTMLElement>(null)
  const [feedback, setFeedback] = useState<'copied' | 'manual' | null>(null)
  useEffect(() => {
    if (!feedback) return
    const timer = window.setTimeout(() => setFeedback(null), 2500)
    return () => window.clearTimeout(timer)
  }, [feedback])

  async function copy() {
    try {
      await navigator.clipboard.writeText(command)
      setFeedback('copied')
    } catch {
      if (code.current) {
        const range = document.createRange()
        range.selectNodeContents(code.current)
        const selection = window.getSelection()
        selection?.removeAllRanges()
        selection?.addRange(range)
      }
      setFeedback('manual')
    }
  }

  return (
    <div className="flex items-center gap-2 border-t border-white/10 px-3 py-1.5 sm:px-5">
      <span aria-hidden="true" className="select-none font-mono text-[#a9e3a0]">$</span>
      <code ref={code} className="min-w-0 flex-1 select-all break-words font-mono text-[12px] leading-5 text-[#eff8f6] [overflow-wrap:anywhere] sm:text-[13px]">
        {command}
      </code>
      <span role="status" className={feedback === 'manual' ? 'text-xs text-[#cbf8b0]' : 'sr-only'}>
        {feedback === 'manual' ? t('cliManual') : feedback === 'copied' ? t('cliCopied') : ''}
      </span>
      <button type="button" aria-label={t('cliCopy', { label })} title={t('cliCopy', { label })}
        onClick={() => void copy()}
        className="grid size-9 shrink-0 place-items-center rounded-md text-[#b3ccc7] hover:bg-white/10 hover:text-white focus-visible:outline-2 focus-visible:outline-[#ccef9b]">
        {feedback === 'copied' ? <Check className="size-4 text-[#ccef9b]" /> : <Copy className="size-4" />}
      </button>
    </div>
  )
}

export function CliQuickstart() {
  const { t } = useTranslation('home')
  const [installer, setInstaller] = useState<keyof typeof installers>('uv')
  return (
    <section id="cli" aria-labelledby="cli-heading"
      className="grid scroll-mt-8 items-center gap-5 rounded-2xl border border-border bg-muted/30 p-4 sm:p-6 lg:grid-cols-[minmax(0,2fr)_minmax(0,3fr)] lg:gap-8 lg:p-8">
      <div className="min-w-0">
        <div className="flex items-center gap-2 text-sm font-medium text-primary">
          <Terminal className="size-5" />
          <span className="font-mono">qatlas-cli</span>
          <span className="ml-1 rounded-md border border-border bg-background px-2 py-0.5 text-xs text-muted-foreground">Python 3.11+</span>
        </div>
        <h2 id="cli-heading" className="mt-3 text-xl font-semibold tracking-tight sm:text-2xl">{t('cliHeadline')}</h2>
        <p className="mt-2 max-w-prose text-sm leading-6 text-muted-foreground">{t('cliIntro')}</p>
        <div className="mt-4 flex flex-wrap gap-x-6 gap-y-3 text-sm font-medium text-primary">
          <a href="/doc/guide/cli.html" className="inline-flex items-center gap-1.5 hover:underline">
            <BookOpen className="size-4" />{t('cliGuide')}
          </a>
          <a href="https://github.com/IAI-USTC-Quantum/qatlas-cli" className="inline-flex items-center gap-1 hover:underline">
            GitHub <ArrowUpRight className="size-4" />
          </a>
        </div>
      </div>
      <div className="min-w-0 overflow-hidden rounded-xl bg-[#102b2d] text-white shadow-sm">
        <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 sm:px-5">
          <span className="text-xs font-medium text-[#c6dcd8]">{t('cliSteps')}</span>
          <div role="group" aria-label={t('cliInstaller')} className="flex gap-1">
            {(Object.keys(installers) as Array<keyof typeof installers>).map(name => (
              <button type="button" key={name} aria-pressed={installer === name} onClick={() => setInstaller(name)}
                className="rounded-md px-3 py-1.5 font-mono text-xs font-semibold text-[#c6dcd8] hover:bg-white/10 aria-pressed:bg-[#ccef9b] aria-pressed:text-[#153b32]">
                {name}
              </button>
            ))}
          </div>
        </div>
        <CommandLine key={installer} label={t('cliInstall')} command={installers[installer]} />
        <CommandLine label={t('cliConfigure')} command={'qatlas config set server_url ' + window.location.origin} />
        <CommandLine label={t('cliLogin')} command="qatlas auth login" />
        <CommandLine label={t('cliQuery')} command={'qatlas search "quantum phase estimation" --limit 5'} />
      </div>
    </section>
  )
}
