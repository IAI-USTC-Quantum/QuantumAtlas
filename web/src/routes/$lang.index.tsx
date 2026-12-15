import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Activity, FileText } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { ResearchPortal } from '@/components/research-portal'
import { useAuth } from '@/lib/auth'
import { MetricGrid } from '@/components/metric-grid'
import { Panel } from '@/components/panel'
import { StatusBlock } from '@/components/status-block'
import { useLang } from '@/hooks/use-lang'
import { usePaperStats, usePapersList } from '@/lib/queries'

export const Route = createFileRoute('/$lang/')({
  component: HomePage,
})

function HomePage() {
  const { isAuthed } = useAuth()
  return (
    <div className="space-y-6">
      <ResearchPortal />
      {isAuthed && <LibraryOverview />}
    </div>
  )
}

function LibraryOverview() {
  const { t } = useTranslation('home')
  const lang = useLang()
  const paperStats = usePaperStats()
  const converted = usePapersList({ has_md: true, per_page: 8, page: 1 })
  const convertedItems = converted.data?.items ?? []

  return (
    <section className="space-y-6">
      {paperStats.isLoading || paperStats.data?.available ? (
        <MetricGrid
          paperStats={paperStats.data}
          loading={paperStats.isLoading}
        />
      ) : (
        <Panel title={t('registryStats')} icon={Activity}>
          <p className="text-sm text-muted-foreground">
            {t('registryUnavailable')}
          </p>
        </Panel>
      )}

      <Panel
        title={t('convertedPapers')}
        icon={FileText}
        suffix={
          <Link
            to="/$lang/papers"
            params={{ lang }}
            className="text-primary hover:underline"
          >
            {t('viewAll')}
          </Link>
        }
      >
        <StatusBlock
          loading={converted.isLoading}
          error={converted.error?.message ?? ''}
          empty={!converted.isLoading && convertedItems.length === 0}
          emptyMessage={t('convertedPapersEmpty')}
        >
          <div className="grid gap-3 sm:grid-cols-2">
            {convertedItems.map((paper) => (
              <div
                key={paper.paper_id}
                className="rounded-xl border border-border bg-muted/20 p-4"
              >
                <Link
                  to="/$lang/papers/$paperId"
                  params={{ lang, paperId: paper.paper_id }}
                  className="line-clamp-2 font-medium text-foreground hover:text-primary hover:underline"
                  title={paper.title || paper.arxiv_id || paper.paper_id}
                >
                  {paper.title || paper.arxiv_id || paper.paper_id}
                </Link>
                <div className="mt-2 flex items-center justify-between gap-2 text-xs text-muted-foreground">
                  {paper.arxiv_id ? (
                    <Badge variant="secondary" className="font-mono">
                      {paper.arxiv_id}
                    </Badge>
                  ) : (
                    <span />
                  )}
                  <span>{formatDate(paper.created_at)}</span>
                </div>
              </div>
            ))}
          </div>
        </StatusBlock>
      </Panel>

    </section>
  )
}

function formatDate(value?: string): string {
  if (!value) return '—'
  const parsed = new Date(value)
  if (Number.isNaN(parsed.getTime())) return value
  return parsed.toLocaleDateString()
}
