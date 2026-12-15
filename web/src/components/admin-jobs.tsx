import { memo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { ChevronDown } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { SnapshotList } from '@/components/admin-monitor'
import { useLang } from '@/hooks/use-lang'
import type { DownloaderJob, DownloaderRemoteJob } from '@/lib/api'
import { cn } from '@/lib/utils'

type Job = DownloaderJob | DownloaderRemoteJob

export const AdminJobs = memo(function AdminJobs({
  jobs,
  names,
}: {
  jobs: Job[]
  names?: Map<string, string>
}) {
  const { t } = useTranslation('admin')
  function owner(job: Job) {
    return 'paper_id' in job ? job.strategy : job.worker_id && names?.get(job.worker_id)
  }
  return (
    <SnapshotList
      items={jobs}
      filters={[
        ['active', t('monitor.active'), (job) => job.state === 'running' || job.state === 'staged'],
        ['queued', t('pipelines.downloader.counters.queued'), (job) => job.state === 'queued'],
        ['failed', t('monitor.failed'), (job) => job.state === 'failed'],
        ['done', t('monitor.done'), (job) => job.state === 'done'],
      ]}
      search={(job) =>
        [
          'paper_id' in job
            ? [job.input, job.paper_id, job.phase].join(' ')
            : [job.identifier, job.id, job.worker_id].join(' '),
          owner(job),
          job.error,
        ].join(' ')
      }
      placeholder={t(names ? 'monitor.jobSearch' : 'monitor.paperSearch')}
    >
      {(job) => (
        <JobRow key={'paper_id' in job ? job.paper_id : job.id} job={job} name={owner(job)} />
      )}
    </SnapshotList>
  )
})

const JobRow = memo(function JobRow({ job, name }: { job: Job; name?: string }) {
  const { t } = useTranslation('admin')
  const { t: td } = useTranslation('downloader')
  const lang = useLang()
  const [open, setOpen] = useState(false)
  const local = 'paper_id' in job
  const identifier = local ? job.input || job.paper_id : job.identifier || job.id
  const id = local ? job.paper_id : job.id
  const phase = local && job.phase ? td('phase.' + job.phase, { defaultValue: job.phase }) : ''
  const detail = local
    ? [phase, name].filter(Boolean).join(' · ')
    : name || job.worker_id || t('monitor.unassigned')
  const time = job.updated_at ? new Date(job.updated_at) : null
  return (
    <li className="min-w-0 text-sm">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="grid w-full grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 rounded-md px-1 py-3 text-left hover:bg-muted/50 md:grid-cols-[7rem_minmax(0,1fr)_minmax(0,0.8fr)_auto_auto]"
      >
        <span
          className={cn(
            'inline-flex items-center gap-2 text-xs font-medium',
            job.state === 'failed'
              ? 'text-destructive'
              : job.state === 'done'
                ? 'text-emerald-700 dark:text-emerald-400'
                : job.state === 'queued'
                  ? 'text-muted-foreground'
                  : 'text-blue-700 dark:text-blue-300',
          )}
        >
          <span className="size-1.5 rounded-full bg-current" />
          {td('state.' + job.state, { defaultValue: job.state })}
        </span>
        <span className="truncate font-medium" title={identifier}>
          {identifier}
        </span>
        <span
          className={cn(
            'col-span-2 row-start-2 truncate text-xs text-muted-foreground md:col-span-1 md:row-auto',
            job.error && 'text-destructive',
          )}
        >
          {job.error || detail || '—'}
        </span>
        <span
          title={time?.toLocaleString()}
          className="hidden text-xs tabular-nums text-muted-foreground md:inline"
        >
          {time?.toLocaleTimeString() ?? '—'}
        </span>
        <ChevronDown
          className={cn(
            'col-start-3 row-start-1 size-4 text-muted-foreground md:col-auto md:row-auto',
            open && 'rotate-180',
          )}
        />
      </button>
      {open && (
        <div className="mb-3 space-y-2 rounded-lg bg-muted/50 p-4 text-xs leading-5 [overflow-wrap:anywhere]">
          <p className="font-medium">{identifier}</p>
          <p className="text-muted-foreground">
            {detail} · {time?.toLocaleString() ?? '—'}
          </p>
          {local && id ? (
            <Link
              to="/$lang/papers/$paperId"
              params={{ lang, paperId: id }}
              className="text-primary underline"
            >
              {id}
            </Link>
          ) : (
            <code>
              {id}
              {!local && job.worker_id && ' · ' + job.worker_id}
            </code>
          )}
          {job.error && <p className="whitespace-pre-wrap text-destructive">{job.error}</p>}
          {local && !!job.trace?.length && (
            <>
              <p className="font-semibold">
                {t('pipelines.downloader.trace', { count: job.trace.length })}
              </p>
              <ol className="space-y-2 border-l pl-3">
                {job.trace.map((attempt, index) => (
                  <li key={index}>
                    <span className="font-medium">{attempt.strategy}</span>
                    {attempt.ms !== undefined && ' · ' + attempt.ms + ' ms'}
                    {attempt.url && <p>{attempt.url}</p>}
                    {attempt.error && <p className="text-destructive">{attempt.error}</p>}
                  </li>
                ))}
              </ol>
            </>
          )}
        </div>
      )}
    </li>
  )
})
