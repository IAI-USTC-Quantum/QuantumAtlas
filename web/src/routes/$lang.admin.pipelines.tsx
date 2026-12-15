import { useState, type FormEvent } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  CheckCircle2,
  Cog,
  Download,
  KeyRound,
  Loader2,
  Snowflake,
  Trash2,
  ListFilter,
} from 'lucide-react'

import { AdminJobs } from '@/components/admin-jobs'
import { Metrics, MonitorPage, RefreshBar } from '@/components/admin-monitor'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Panel } from '@/components/panel'
import { StatusBlock } from '@/components/status-block'
import {
  useAdminAddMineruToken,
  useAdminDeleteMineruToken,
  useAdminMineruStatus,
  useAdminMineruTokens,
  useAdminPipelineJobs,
} from '@/lib/queries'

export const Route = createFileRoute('/$lang/admin/pipelines')({
  component: () => (
    <MonitorPage>
      <Pipelines />
    </MonitorPage>
  ),
})

function Pipelines() {
  const { t } = useTranslation('admin')
  const [paused, setPaused] = useState(false)
  const [tokens, setTokens] = useState(false)
  const mineru = useAdminMineruStatus(!paused)
  const downloads = useAdminPipelineJobs(!paused)
  const data = mineru.data
  const last = data?.last_run
  const hasLastRun =
    last &&
    (data?.last_run_finished ||
      last.processed ||
      last.converted ||
      last.succeeded ||
      last.failed ||
      last.skipped)
  const jobs = downloads.data?.jobs ?? []
  const counters = downloads.data?.counters
  const cap = data?.daily_cap
  const converted = data?.converted_today
  const fast = jobs.some((job) => job.active)
  return (
    <>
      <RefreshBar
        paused={paused}
        onPause={setPaused}
        updated={downloads.dataUpdatedAt}
        seconds={fast ? 2 : 10}
        fetching={downloads.isFetching || mineru.isFetching}
        onRefresh={() => {
          void downloads.refetch()
          void mineru.refetch()
        }}
      />
      <div className="grid min-w-0 gap-4 xl:grid-cols-2">
        <Panel title={t('pipelines.downloader.title')} icon={Download} className="min-w-0">
          <StatusBlock
            loading={downloads.isLoading}
            error={downloads.error?.message ?? ''}
            empty={false}
          >
            <div className="mb-4 flex items-center gap-8">
              <div className="text-sm text-muted-foreground">
                {t('monitor.running')}
                <strong className="ml-3 text-2xl font-semibold tabular-nums text-primary">
                  {counters?.in_flight ?? '—'}
                </strong>
              </div>
              <div className="text-sm text-muted-foreground">
                {t('pipelines.downloader.counters.queued')}
                <strong className="ml-3 text-2xl font-semibold tabular-nums text-foreground">
                  {jobs.filter((j) => j.state === 'queued').length}
                </strong>
              </div>
            </div>
            <p className="mb-2 text-xs text-muted-foreground">{t('monitor.sinceStart')}</p>
            <Metrics
              items={[
                [t('monitor.admitted'), counters?.queued],
                [t('pipelines.downloader.counters.succeeded'), counters?.succeeded, 'text-primary'],
                [
                  t('pipelines.downloader.counters.failed'),
                  counters?.failed,
                  counters?.failed ? 'text-destructive' : '',
                ],
                [t('pipelines.downloader.counters.skipped'), counters?.skipped],
              ]}
            />
          </StatusBlock>
        </Panel>
        <Panel
          title={t('pipelines.mineru.title')}
          icon={Cog}
          className="min-w-0"
          suffix={
            <Button size="sm" variant="ghost" onClick={() => setTokens(true)}>
              <KeyRound />
              {t('monitor.keys')}
            </Button>
          }
        >
          <StatusBlock loading={mineru.isLoading} error={mineru.error?.message ?? ''} empty={false}>
            <div className="mb-2 flex flex-wrap items-center gap-2 text-sm">
              <Badge variant={data?.running ? 'default' : 'secondary'}>
                {t(data?.running ? 'pipelines.mineru.running' : 'pipelines.mineru.idle')}
              </Badge>
              <span title={data?.cap_day}>{t('pipelines.mineru.todayConverted')}</span>
              <strong className="ml-auto tabular-nums">
                {converted?.toLocaleString() ?? '—'}
                {cap != null && cap > 0 && ' / ' + cap.toLocaleString()}
              </strong>
            </div>
            {cap != null && cap > 0 && converted != null && (
              <progress
                aria-label={t('pipelines.mineru.todayConverted')}
                value={converted}
                max={cap}
                className="mb-2 block h-1.5 w-full appearance-none overflow-hidden rounded-full bg-muted [&::-webkit-progress-bar]:bg-muted [&::-webkit-progress-value]:bg-primary [&::-moz-progress-bar]:bg-primary"
              />
            )}
            <div className="mb-2 flex flex-wrap justify-between gap-1 text-xs text-muted-foreground">
              <span title={formatTime(data?.last_run_finished)}>
                {t('pipelines.mineru.lastRun')}
              </span>
              <span>
                {t('pipelines.mineru.nextRun')} · {formatTime(data?.next_run_at)}
              </span>
            </div>
            {last && hasLastRun ? (
              <Metrics
                items={[
                  [t('pipelines.mineru.processed'), last.processed],
                  [
                    t('pipelines.mineru.succeeded'),
                    last.converted ?? last.succeeded,
                    'text-primary',
                  ],
                  [
                    t('pipelines.mineru.failed'),
                    last.failed,
                    last.failed ? 'text-destructive' : '',
                  ],
                  ...(last.skipped == null
                    ? []
                    : [[t('pipelines.mineru.skipped'), last.skipped] as [string, number]]),
                ]}
              />
            ) : (
              <p className="text-sm text-muted-foreground">{t('pipelines.mineru.noLastRun')}</p>
            )}
            {data?.last_stop_reason && (
              <p className="mt-2 text-xs text-muted-foreground [overflow-wrap:anywhere]">
                {t('pipelines.mineru.lastStopReason')} ·{' '}
                <span title={data.last_stop_reason}>
                  {t('monitor.stop.' + data.last_stop_reason, {
                    defaultValue: data.last_stop_reason,
                  })}
                </span>
              </p>
            )}
          </StatusBlock>
        </Panel>
      </div>
      <Panel
        title={t('monitor.jobs')}
        icon={ListFilter}
        suffix={String(jobs.length)}
        className="min-w-0"
      >
        <StatusBlock
          loading={downloads.isLoading}
          error={downloads.error?.message ?? ''}
          empty={!jobs.length}
          emptyMessage={t('pipelines.downloader.empty')}
        >
          <AdminJobs jobs={jobs} />
        </StatusBlock>
      </Panel>
      <Dialog open={tokens} onOpenChange={setTokens}>
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>{t('pipelines.mineru.tokens.title')}</DialogTitle>
            <DialogDescription>{t('pipelines.mineru.tokens.hint')}</DialogDescription>
          </DialogHeader>
          {tokens && <MineruTokensSection />}
        </DialogContent>
      </Dialog>
    </>
  )
}

function formatTime(value?: string) {
  if (!value || value.startsWith('0001-')) return '—'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString()
}

function MineruTokensSection() {
  const { t } = useTranslation('admin')
  const tokens = useAdminMineruTokens(true)
  const add = useAdminAddMineruToken()
  const remove = useAdminDeleteMineruToken()
  const [value, setValue] = useState('')

  const list = tokens.data?.tokens ?? []
  const managed = tokens.data?.managed ?? false

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const token = value.trim()
    if (!token || add.isPending) return
    add.mutate(token, {
      onSuccess: () => {
        setValue('')
        toast.success(t('pipelines.mineru.tokens.added'))
      },
      onError: (err) => toast.error(err.message),
    })
  }

  return (
    <div className="min-w-0">
      {!managed && tokens.data && (
        <p className="mb-2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-1.5 text-xs text-amber-700 dark:text-amber-400">
          {t('pipelines.mineru.tokens.unmanaged')}
        </p>
      )}

      {tokens.error ? (
        <p className="text-sm text-destructive">{tokens.error.message}</p>
      ) : tokens.isLoading ? (
        <p className="text-sm text-muted-foreground">
          <Loader2 className="mr-1 inline size-4 animate-spin align-text-bottom" />
        </p>
      ) : list.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('pipelines.mineru.tokens.empty')}</p>
      ) : (
        <div className="overflow-x-auto rounded-lg border border-border">
          <table className="w-full text-sm">
            <thead className="bg-muted/40 text-left text-xs uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="px-3 py-2 font-medium">{t('pipelines.mineru.tokens.title')}</th>
                <th className="px-3 py-2 font-medium">{t('pipelines.mineru.tokens.rotatedAt')}</th>
                <th className="px-3 py-2 font-medium">{t('pipelines.mineru.tokens.status')}</th>
                <th className="px-3 py-2" />
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {list.map((tok) => {
                const lastRow = list.length <= 1
                return (
                  <tr key={tok.id}>
                    <td className="px-3 py-2 font-mono text-xs">{tok.masked}</td>
                    <td className="whitespace-nowrap px-3 py-2 text-muted-foreground">
                      {formatTime(tok.rotated_at)}
                    </td>
                    <td className="whitespace-nowrap px-3 py-2">
                      {tok.available ? (
                        <Badge
                          variant="outline"
                          className="border-emerald-500/50 text-emerald-600 dark:border-emerald-400/40 dark:text-emerald-400"
                        >
                          <CheckCircle2 className="size-3" />
                          {t('pipelines.mineru.tokens.available')}
                        </Badge>
                      ) : (
                        <Badge variant="secondary">
                          <Snowflake className="size-3" />
                          {t('pipelines.mineru.tokens.cooldown')} {formatTime(tok.cooldown_until)}
                        </Badge>
                      )}
                    </td>
                    <td className="px-3 py-2 text-right">
                      <Button
                        variant="ghost"
                        size="sm"
                        aria-label={t('pipelines.mineru.tokens.remove')}
                        title={
                          lastRow
                            ? t('pipelines.mineru.tokens.lastGuard')
                            : t('pipelines.mineru.tokens.remove')
                        }
                        disabled={remove.isPending || lastRow}
                        onClick={() =>
                          remove.mutate(tok.id, {
                            onSuccess: () => toast.success(t('pipelines.mineru.tokens.removed')),
                            onError: (err) => toast.error(err.message),
                          })
                        }
                      >
                        <Trash2 className="size-4" />
                      </Button>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}

      <form onSubmit={submit} className="mt-3 flex gap-2">
        <Input
          type="password"
          value={value}
          onChange={(e) => setValue(e.target.value)}
          placeholder={t('pipelines.mineru.tokens.placeholder')}
          className="font-mono"
          autoComplete="off"
          spellCheck={false}
        />
        <Button type="submit" disabled={!value.trim() || add.isPending}>
          {add.isPending && <Loader2 className="size-4 animate-spin" />}
          {t('pipelines.mineru.tokens.add')}
        </Button>
      </form>
    </div>
  )
}
