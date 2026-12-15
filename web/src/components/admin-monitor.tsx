import { useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  AlertCircle,
  ArrowLeft,
  ChevronLeft,
  ChevronRight,
  Pause,
  Play,
  RefreshCw,
  Search,
} from 'lucide-react'

import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { StatusBlock } from '@/components/status-block'
import { useLang } from '@/hooks/use-lang'
import { useAdminWhoami } from '@/lib/queries'
import { cn } from '@/lib/utils'

export function MonitorPage({
  workers = false,
  children,
}: {
  workers?: boolean
  children: ReactNode
}) {
  const { t } = useTranslation('admin')
  const lang = useLang()
  const whoami = useAdminWhoami()
  return (
    <section className="min-w-0 space-y-5">
      <Link
        className="inline-flex items-center gap-2 text-sm text-muted-foreground hover:text-primary"
        to="/$lang/admin"
        params={{ lang }}
      >
        <ArrowLeft className="size-4" />
        {t('pipelines.backToAdmin')}
      </Link>
      <header className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold tracking-tight">
          {t(workers ? 'monitor.workers' : 'pipelines.title')}
        </h1>
        <nav className="flex gap-1 rounded-lg bg-muted p-1 text-sm">
          <Link
            to="/$lang/admin/pipelines"
            params={{ lang }}
            className="rounded-md px-3 py-1.5 text-muted-foreground hover:text-foreground"
            activeProps={{ className: 'bg-card text-foreground shadow-sm' }}
          >
            {t('pipelines.title')}
          </Link>
          <Link
            to="/$lang/admin/downloader-workers"
            params={{ lang }}
            className="rounded-md px-3 py-1.5 text-muted-foreground hover:text-foreground"
            activeProps={{ className: 'bg-card text-foreground shadow-sm' }}
          >
            {t('monitor.workers')}
          </Link>
        </nav>
      </header>
      <StatusBlock loading={whoami.isLoading} error="" empty={false}>
        {whoami.error || !whoami.data?.is_admin ? (
          <Alert>
            <AlertCircle className="size-4" />
            <AlertTitle>{t(whoami.error ? 'loginPrompt' : 'adminOnly')}</AlertTitle>
            {whoami.error ? (
              <AlertDescription>
                <Button asChild size="sm">
                  <Link to="/login">{t('loginButton')}</Link>
                </Button>
              </AlertDescription>
            ) : (
              whoami.data?.login && (
                <AlertDescription>{t('signedInAs', { login: whoami.data.login })}</AlertDescription>
              )
            )}
          </Alert>
        ) : (
          children
        )}
      </StatusBlock>
    </section>
  )
}

export function RefreshBar({
  paused,
  onPause,
  onRefresh,
  fetching,
  updated,
  seconds,
}: {
  paused: boolean
  onPause: (paused: boolean) => void
  onRefresh: () => void
  fetching: boolean
  updated: number
  seconds: number
}) {
  const { t } = useTranslation('admin')
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
      <span className="inline-flex flex-wrap items-center gap-2 tabular-nums">
        <span className={cn('size-2 rounded-full', paused ? 'bg-amber-500' : 'bg-primary')} />
        {paused
          ? t('monitor.paused')
          : seconds === 2
            ? t('monitor.fast')
            : t('monitor.interval', { seconds })}
        {updated > 0 && (
          <span>
            · {t('monitor.updated')} {new Date(updated).toLocaleTimeString()}
          </span>
        )}
      </span>
      <div className="flex flex-wrap items-center gap-1">
        <Button
          size="sm"
          variant="ghost"
          onClick={() => {
            onPause(!paused)
            if (paused && !fetching) onRefresh()
          }}
        >
          {paused ? <Play /> : <Pause />}
          {t(paused ? 'monitor.resume' : 'monitor.pause')}
        </Button>
        <Button size="sm" variant="outline" disabled={fetching} onClick={onRefresh}>
          <RefreshCw className={fetching ? 'motion-safe:animate-spin' : ''} />
          {t('monitor.refresh')}
        </Button>
      </div>
    </div>
  )
}

export function Metrics({ items }: { items: [string, ReactNode, string?][] }) {
  return (
    <dl
      className={cn(
        'grid gap-3',
        items.length === 3 ? 'grid-cols-3' : 'grid-cols-2 sm:grid-cols-4',
      )}
    >
      {items.map(([label, value, color]) => (
        <div key={label} className="min-w-0 rounded-lg bg-muted/55 px-3 py-2">
          <dt className="text-xs text-muted-foreground">{label}</dt>
          <dd className={cn('mt-1 text-xl font-semibold tabular-nums', color)}>{value ?? '—'}</dd>
        </div>
      ))}
    </dl>
  )
}

const pageSize = 10

// Slice before creating rows. A refreshed snapshot may shrink while a page is open.
export function SnapshotList<T>({
  items,
  filters,
  search,
  placeholder,
  children,
}: {
  items: T[]
  filters: [string, string, (item: T) => boolean][]
  search: (item: T) => string
  placeholder: string
  children: (item: T) => ReactNode
}) {
  const { t } = useTranslation('admin')
  const [filter, setFilter] = useState('all')
  const [term, setTerm] = useState('')
  const [page, setPage] = useState(0)
  const needle = term.trim().toLowerCase()
  const matches = needle
    ? items.filter((item) => search(item).toLowerCase().includes(needle))
    : items
  const options: typeof filters = [['all', t('monitor.all'), () => true], ...filters]
  const selected = filters.find(([key]) => key === filter)
  const result = selected ? matches.filter(selected[2]) : matches
  const pages = Math.ceil(result.length / pageSize)
  const current = Math.max(0, Math.min(page, pages - 1))
  const start = current * pageSize
  return (
    <div className="min-w-0">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap gap-1">
          {options.map(([key, label, test]) => (
            <button
              type="button"
              key={key}
              aria-pressed={key === filter}
              onClick={() => {
                setFilter(key)
                setPage(0)
              }}
              className="inline-flex items-center gap-1.5 rounded-md px-2.5 py-2 text-xs font-medium text-muted-foreground hover:bg-muted aria-pressed:bg-primary/10 aria-pressed:text-primary"
            >
              {label}
              <span className="tabular-nums">
                {key === 'all'
                  ? matches.length
                  : matches.reduce((count, item) => count + Number(test(item)), 0)}
              </span>
            </button>
          ))}
        </div>
        <label className="relative w-full sm:w-60">
          <Search className="pointer-events-none absolute left-3 top-2 size-4 text-muted-foreground" />
          <Input
            className="h-8 pl-9 text-sm"
            type="search"
            placeholder={placeholder}
            aria-label={placeholder}
            value={term}
            onChange={(e) => {
              setTerm(e.target.value)
              setPage(0)
            }}
          />
        </label>
      </div>
      {result.length ? (
        <ul className="divide-y border-y">{result.slice(start, start + pageSize).map(children)}</ul>
      ) : (
        <p className="rounded-lg border border-dashed py-6 text-center text-sm text-muted-foreground">
          {t('monitor.noMatch')}
        </p>
      )}
      {pages > 1 && (
        <div className="mt-3 flex items-center justify-between gap-2 text-xs text-muted-foreground tabular-nums">
          <span>
            {start + 1}–{Math.min(start + pageSize, result.length)} / {result.length}
          </span>
          <div className="flex items-center gap-3">
            <Button
              variant="outline"
              size="icon-sm"
              aria-label={t('monitor.prev')}
              disabled={!current}
              onClick={() => setPage(current - 1)}
            >
              <ChevronLeft />
            </Button>
            {current + 1} / {pages}
            <Button
              variant="outline"
              size="icon-sm"
              aria-label={t('monitor.next')}
              disabled={current + 1 >= pages}
              onClick={() => setPage(current + 1)}
            >
              <ChevronRight />
            </Button>
          </div>
        </div>
      )}
    </div>
  )
}
