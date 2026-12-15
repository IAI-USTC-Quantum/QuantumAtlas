import { useMemo, useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { AlertCircle, ChevronDown, Copy, KeyRound, ListFilter, Loader2, Server } from 'lucide-react'
import { toast } from 'sonner'

import { AdminJobs } from '@/components/admin-jobs'
import { Metrics, MonitorPage, RefreshBar, SnapshotList } from '@/components/admin-monitor'
import { cn } from '@/lib/utils'
import { Panel } from '@/components/panel'
import { StatusBlock } from '@/components/status-block'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  adminDownloaderEnrollment,
  type AdminDownloaderWorker,
  type DownloaderEnrollment,
  type DownloaderWorkerAction,
} from '@/lib/api'
import { useAdminDownloaderWorkerAction, useAdminDownloaderWorkers } from '@/lib/queries'

export const Route = createFileRoute('/$lang/admin/downloader-workers')({
  component: AdminDownloaderWorkersPage,
})

type Text = (en: string, zh: string) => string

function AdminDownloaderWorkersPage() {
  const { lang } = Route.useParams()
  const text: Text = (en, zh) => (lang === 'zh' ? zh : en)
  return (
    <MonitorPage workers>
      <WorkerAdmin text={text} />
    </MonitorPage>
  )
}

function online(worker: AdminDownloaderWorker, now: number) {
  return (
    (worker.status === 'approved' || worker.status === 'draining') &&
    !!worker.last_seen &&
    now - Date.parse(worker.last_seen) <= 90_000
  )
}

function WorkerAdmin({ text }: { text: Text }) {
  const { t } = useTranslation('admin')
  const [paused, setPaused] = useState(false)
  const snapshot = useAdminDownloaderWorkers(!paused)
  const names = useMemo(
    () => new Map(snapshot.data?.workers?.map((w) => [w.id, w.name || w.id])),
    [snapshot.data?.workers],
  )
  const workers = snapshot.data?.workers ?? []
  const jobs = snapshot.data?.jobs ?? []
  const now = snapshot.dataUpdatedAt
  const connected = workers.filter((w) => online(w, now))
  const pending = (w: AdminDownloaderWorker) => w.status === 'pending'
  const attention = (w: AdminDownloaderWorker) =>
    (w.status === 'approved' || w.status === 'draining') &&
    (!online(w, now) || w.browser_ok === false || !!w.last_error)
  const refresh = (
    <RefreshBar
      paused={paused}
      onPause={setPaused}
      fetching={snapshot.isFetching}
      onRefresh={() => void snapshot.refetch()}
      updated={now}
      seconds={10}
    />
  )
  const action = useAdminDownloaderWorkerAction()
  const [selection, setSelection] = useState<{
    worker: AdminDownloaderWorker
    action: DownloaderWorkerAction
  } | null>(null)

  // Fleet not wired (downloader.remote off): render an explanatory panel
  // instead of the management UI — enrollment/actions would all 503.
  if (snapshot.data && snapshot.data.enabled === false) {
    const viaProxy = snapshot.data.proxy_configured === true
    return (
      <>
        {refresh}
        <Panel title={text('Workers', '工作节点')} icon={Server}>
          <Alert>
            <AlertCircle className="size-4" />
            <AlertTitle>
              {text('Downloader worker fleet is not enabled', '下载工作节点集群未启用')}
            </AlertTitle>
            <AlertDescription className="mt-2 space-y-2 text-sm">
              <p>
                {viaProxy
                  ? text(
                      'This deployment delegates downloads to the legacy downloader proxy (downloader.proxy.url in config.yaml). No outbound workers can register while that lane is active — downloader.remote and downloader.proxy are mutually exclusive.',
                      '当前部署通过旧版 downloader proxy（config.yaml 的 downloader.proxy.url）代理下载。该模式下主动接入的工作节点无法注册——downloader.remote 与 downloader.proxy 互斥，不能同时开启。',
                    )
                  : text(
                      'The server runs with downloader.remote disabled, so there is no worker registry behind this page.',
                      '服务端未启用 downloader.remote，本页背后没有工作节点注册表。',
                    )}
              </p>
              <p className="text-xs text-muted-foreground">
                {text(
                  'To switch lanes: remove downloader.proxy.url, set downloader.remote.enabled: true (requires paper_access.enabled, downloader.enabled and postgres.dsn), restart qatlasd, then create an enrollment token here and point workers at this server.',
                  '切换方式：删除 downloader.proxy.url，设置 downloader.remote.enabled: true（需要 paper_access.enabled、downloader.enabled 与 postgres.dsn），重启 qatlasd，然后在此页创建注册令牌并让节点指向本服务器。',
                )}
              </p>
            </AlertDescription>
          </Alert>
        </Panel>
      </>
    )
  }

  const selectedWorker = workers.find((worker) => worker.id === selection?.worker.id)
  const actionAllowed =
    !!selection &&
    !!selectedWorker &&
    workerActions(selectedWorker.status).includes(selection.action)
  const labels: Record<DownloaderWorkerAction, string> = {
    approve: text('Approve', '批准'),
    reject: text('Reject', '拒绝'),
    drain: text('Drain', '排空'),
    enable: text('Enable', '启用'),
    revoke: text('Revoke', '撤销'),
  }
  const descriptions: Record<DownloaderWorkerAction, string> = {
    approve: text(
      'Only approve a worker whose identity you have verified. Approval allows it to lease download jobs.',
      '请仅批准已核实身份的节点。批准后该节点可以领取下载任务。',
    ),
    reject: text(
      'Reject this registration. The worker will not be allowed to lease jobs.',
      '拒绝此次注册，该节点将无法领取任务。',
    ),
    drain: text(
      'Stop issuing new leases to this worker while its current jobs finish.',
      '停止向此节点分配新任务，等待当前任务完成。',
    ),
    enable: text(
      'Allow this drained worker to lease jobs again.',
      '允许此排空中的节点重新领取任务。',
    ),
    revoke: text(
      'Revoke this worker’s access. Use drain instead if current jobs should finish first.',
      '撤销此节点的访问权限。如需等待当前任务完成，请使用排空。',
    ),
  }

  return (
    <div className="space-y-5">
      {refresh}
      <StatusBlock loading={snapshot.isLoading} error={snapshot.error?.message ?? ''} empty={false}>
        <Panel
          title={t('monitor.fleet')}
          icon={Server}
          className="min-w-0"
          suffix={<EnrollmentPanel text={text} />}
        >
          <Metrics
            items={[
              [t('monitor.online'), connected.length, 'text-primary'],
              [
                t('monitor.capacity'),
                connected.reduce((total, w) => total + (w.running ?? 0), 0) +
                  ' / ' +
                  connected.reduce((total, w) => total + (w.capacity ?? 0), 0),
              ],
              [t('monitor.pending'), workers.filter(pending).length],
              [
                t('monitor.attention'),
                workers.filter(attention).length,
                workers.some(attention) ? 'text-destructive' : '',
              ],
            ]}
          />
          <p className="mb-4 mt-2 text-xs text-muted-foreground">{t('monitor.heartbeatNote')}</p>
          <StatusBlock
            loading={false}
            error=""
            empty={!workers.length}
            emptyMessage={t('monitor.noWorkers')}
          >
            <SnapshotList
              items={workers}
              placeholder={t('monitor.workerSearch')}
              filters={[
                ['attention', t('monitor.attention'), attention],
                ['pending', t('monitor.pending'), pending],
                ['online', t('monitor.online'), (w) => online(w, now)],
                [
                  'archived',
                  t('monitor.archived'),
                  (w) => ['revoked', 'rejected'].includes(w.status),
                ],
              ]}
              search={(w) => [w.name, w.id, w.last_error].join(' ')}
            >
              {(worker) => (
                <WorkerRow key={worker.id} worker={worker} now={now} text={text}>
                  {workerActions(worker.status).map((verb) => (
                    <Button
                      key={verb}
                      size="sm"
                      variant={verb === 'approve' ? 'default' : 'outline'}
                      className={verb === 'revoke' || verb === 'reject' ? 'text-destructive' : ''}
                      disabled={action.isPending || !!snapshot.error}
                      onClick={() => {
                        action.reset()
                        setSelection({ worker, action: verb })
                      }}
                    >
                      {labels[verb]}
                    </Button>
                  ))}
                  {(worker.status === 'rejected' || worker.status === 'revoked') && (
                    <span className="text-xs text-muted-foreground">
                      {text('Re-enrollment required', '需要重新注册')}
                    </span>
                  )}
                </WorkerRow>
              )}
            </SnapshotList>
          </StatusBlock>
        </Panel>
        <Panel
          title={t('monitor.workerJobs')}
          icon={ListFilter}
          className="min-w-0"
          suffix={String(jobs.length)}
        >
          <StatusBlock
            loading={false}
            error=""
            empty={!jobs.length}
            emptyMessage={text('No worker jobs yet.', '暂无节点任务。')}
          >
            <AdminJobs jobs={jobs} names={names} />
          </StatusBlock>
        </Panel>
      </StatusBlock>

      <Dialog
        open={selection !== null}
        onOpenChange={(open) => {
          if (!open && !action.isPending) setSelection(null)
        }}
      >
        <DialogContent showCloseButton={!action.isPending}>
          <DialogHeader>
            <DialogTitle>
              {selection &&
                `${labels[selection.action]} — ${selection.worker.name || selection.worker.id}`}
            </DialogTitle>
            <DialogDescription>{selection && descriptions[selection.action]}</DialogDescription>
          </DialogHeader>
          <code className="break-all text-xs text-muted-foreground">{selection?.worker.id}</code>
          {!actionAllowed && (
            <p role="alert" className="text-sm text-destructive">
              {text(
                'Worker status changed. Close this dialog and refresh before trying again.',
                '节点状态已变化。请关闭对话框并刷新后重试。',
              )}
            </p>
          )}
          {action.error && (
            <p role="alert" className="text-sm text-destructive">
              {action.error.message}
            </p>
          )}
          <DialogFooter>
            <Button
              variant="outline"
              disabled={action.isPending}
              onClick={() => setSelection(null)}
            >
              {text('Cancel', '取消')}
            </Button>
            <Button
              variant={
                selection?.action === 'revoke' || selection?.action === 'reject'
                  ? 'destructive'
                  : 'default'
              }
              disabled={action.isPending || !actionAllowed || !!snapshot.error}
              onClick={() => {
                if (!selection || !actionAllowed) return
                action.mutate(
                  { id: selection.worker.id, action: selection.action },
                  {
                    onSuccess: () => {
                      toast.success(text('Worker updated', '节点已更新'))
                      setSelection(null)
                    },
                  },
                )
              }}
            >
              {action.isPending && <Loader2 className="size-4 animate-spin" />}
              {selection ? labels[selection.action] : text('Confirm', '确认')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

function EnrollmentPanel({ text }: { text: Text }) {
  // Keep the one-time secret out of query/mutation data and browser storage.
  // Leaving this admin-only component or dismissing the token clears it.
  const [enrollment, setEnrollment] = useState<DownloaderEnrollment | null>(null)
  const create = useMutation({
    mutationFn: async () => {
      setEnrollment(await adminDownloaderEnrollment())
    },
    retry: false,
  })

  async function copyToken() {
    if (!enrollment) return
    try {
      await navigator.clipboard.writeText(enrollment.token)
      toast.success(text('Token copied', '令牌已复制'))
    } catch {
      toast.error(
        text(
          'Clipboard unavailable. Select and copy the token manually.',
          '剪贴板不可用，请手动选择并复制令牌。',
        ),
      )
    }
  }

  return (
    <>
      <Button size="sm" disabled={create.isPending || !!enrollment} onClick={() => create.mutate()}>
        {create.isPending ? (
          <Loader2 className="size-4 animate-spin" />
        ) : (
          <KeyRound className="size-4" />
        )}
        {text('Create token', '创建注册令牌')}
      </Button>
      <Dialog
        open={enrollment !== null}
        onOpenChange={(open) => {
          if (!open) setEnrollment(null)
        }}
      >
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{text('Save this token now', '请立即保存此令牌')}</DialogTitle>
            <DialogDescription>
              {text(
                'Shown only here; it cannot be retrieved again. Closing this dialog clears the displayed token but does not revoke it.',
                '令牌仅在此显示，之后无法再次获取。关闭对话框将清除显示的令牌，但不会使其失效。',
              )}
            </DialogDescription>
          </DialogHeader>
          {enrollment && (
            <>
              <label htmlFor="worker-enrollment-token" className="block text-sm font-medium">
                {text('One-time enrollment token', '一次性注册令牌')}
              </label>
              <Input
                id="worker-enrollment-token"
                readOnly
                autoComplete="off"
                spellCheck={false}
                value={enrollment.token}
                className="font-mono"
                onFocus={(event) => event.target.select()}
              />
              <p className="text-sm text-muted-foreground">
                {text('Expires:', '有效期至：')} {formatTime(enrollment.expires_at)}
              </p>
              <p className="text-sm">
                {text(
                  'Configure the worker with these environment variables. Replace the server URL and token placeholders; do not commit secrets to source control.',
                  '通过以下环境变量配置节点。请替换服务器地址与令牌占位符，勿将密钥提交到代码仓库。',
                )}
              </p>
              <pre className="overflow-x-auto rounded-md bg-muted p-3 text-xs">
                <code>{`DL_WORKER_MASTER_URL=https://your-qatlas-server.example
DL_WORKER_ENROLLMENT_TOKEN=<one-time-token>
DL_WORKER_NAME=downloader-01
DL_WORKER_DATA_DIR=/var/lib/qatlas-downloader
DL_WORKER_CONCURRENCY=2`}</code>
              </pre>
              <p className="text-sm text-muted-foreground">
                {text(
                  'Persist the data directory for worker credentials and spool files. After registration, verify the worker’s identity here and approve it. Enrollment alone does not permit job leasing.',
                  '请持久化数据目录以保存节点凭据与暂存文件。注册后，请在此核实节点身份并批准。仅完成注册并不允许领取任务。',
                )}
              </p>
            </>
          )}
          <DialogFooter>
            <Button size="sm" variant="outline" onClick={() => void copyToken()}>
              <Copy className="size-4" />
              {text('Copy token', '复制令牌')}
            </Button>
            <Button size="sm" onClick={() => setEnrollment(null)}>
              {text('Done — clear token', '完成 — 清除令牌')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      {create.error && (
        <p role="alert" className="mt-2 text-sm text-destructive">
          {create.error.message}
        </p>
      )}
    </>
  )
}

function workerActions(status: string): DownloaderWorkerAction[] {
  switch (status) {
    case 'pending':
      return ['approve', 'reject']
    case 'approved':
      return ['drain', 'revoke']
    case 'draining':
      return ['enable', 'revoke']
    default:
      return []
  }
}

function WorkerRow({
  worker,
  now,
  text,
  children,
}: {
  worker: AdminDownloaderWorker
  now: number
  text: Text
  children: React.ReactNode
}) {
  const { t } = useTranslation('admin')
  const [open, setOpen] = useState(false)
  const connected = online(worker, now)
  const monitored = worker.status === 'approved' || worker.status === 'draining'
  const age = worker.last_seen
    ? Math.max(0, Math.floor((now - Date.parse(worker.last_seen)) / 1000))
    : NaN
  const health = !connected
    ? t('monitor.stale')
    : worker.browser_ok === false
      ? t('monitor.browserDown')
      : t('monitor.online')
  const percent = worker.capacity
    ? Math.min(100, ((worker.running ?? 0) / worker.capacity) * 100)
    : 0
  return (
    <li className="min-w-0 py-1 text-sm">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="grid w-full grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] items-center gap-x-3 gap-y-2 rounded-lg px-1 py-3 text-left hover:bg-muted/50 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_7rem_8rem_auto]"
      >
        <span className="min-w-0">
          <span className="block truncate font-semibold">{worker.name || worker.id}</span>
          <span className="mt-1 block truncate text-xs text-muted-foreground">{worker.id}</span>
        </span>
        <span className="flex flex-wrap items-center gap-1.5">
          <WorkerStatus status={worker.status} text={text} />
          {monitored && (
            <span
              className={cn(
                'inline-flex items-center gap-1.5 text-xs',
                connected && worker.browser_ok !== false ? 'text-primary' : 'text-destructive',
              )}
            >
              <span className="size-1.5 rounded-full bg-current" />
              {health}
            </span>
          )}
        </span>
        <span className="text-xs text-muted-foreground tabular-nums [overflow-wrap:anywhere]">
          {t('monitor.load')}{' '}
          <b className="text-foreground">
            {worker.running ?? '—'} / {worker.capacity ?? '—'}
          </b>
          <span className="mt-1.5 block h-1 w-full max-w-24 overflow-hidden rounded-full bg-muted">
            <span className="block h-full bg-primary" style={{ width: percent + '%' }} />
          </span>
        </span>
        <span
          className="text-xs text-muted-foreground tabular-nums [overflow-wrap:anywhere]"
          title={formatTime(worker.last_seen)}
        >
          {t('monitor.heartbeat')}{' '}
          {Number.isFinite(age)
            ? age < 60
              ? t('monitor.seconds', { count: age })
              : age < 3600
                ? t('monitor.minutes', { count: Math.floor(age / 60) })
                : formatTime(worker.last_seen)
            : '—'}
        </span>
        <ChevronDown
          className={cn(
            'col-start-3 row-start-1 size-4 text-muted-foreground md:col-auto md:row-auto',
            open && 'rotate-180',
          )}
        />
        {worker.last_error && (
          <span className="col-span-full truncate text-xs text-destructive">
            {worker.last_error}
          </span>
        )}
      </button>
      {open && (
        <div className="mb-2 space-y-3 rounded-lg bg-muted/50 p-4 text-xs [overflow-wrap:anywhere]">
          <p>
            {worker.name} · <code>{worker.id}</code>
          </p>
          <div className="flex flex-wrap gap-x-6 gap-y-2">
            <span>
              {t('monitor.heartbeat')} · {formatTime(worker.last_seen)}
            </span>
            <span>
              {t('monitor.browser')} ·{' '}
              {worker.browser_ok === true
                ? text('Ready', '就绪')
                : worker.browser_ok === false
                  ? text('Not ready', '未就绪')
                  : '—'}
            </span>
            <span>
              {t('monitor.disk')} · {formatBytes(worker.disk_free_bytes)}
            </span>
            <span>
              {t('monitor.spool')} · {formatBytes(worker.spool_bytes)}
            </span>
          </div>
          {worker.last_error && (
            <p className="whitespace-pre-wrap text-destructive">{worker.last_error}</p>
          )}
          <div className="flex flex-wrap gap-2">{children}</div>
        </div>
      )}
    </li>
  )
}

function WorkerStatus({ status, text }: { status: string; text: Text }) {
  const labels: Record<string, string> = {
    pending: text('Pending approval', '待审批'),
    approved: text('Approved', '已批准'),
    rejected: text('Rejected', '已拒绝'),
    revoked: text('Revoked', '已撤销'),
    draining: text('Draining', '排空中'),
  }
  return (
    <Badge
      variant={
        status === 'rejected' || status === 'revoked'
          ? 'destructive'
          : status === 'approved'
            ? 'secondary'
            : 'outline'
      }
    >
      {labels[status] ?? status}
    </Badge>
  )
}

function formatTime(value?: string): string {
  if (!value || value.startsWith('0001-')) return '—'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString()
}

function formatBytes(value?: number): string {
  if (value == null || !Number.isFinite(value) || value < 0) return '—'
  if (value === 0) return '0 B'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1)
  return `${(value / 1024 ** index).toLocaleString(undefined, { maximumFractionDigits: 1 })} ${units[index]}`
}
