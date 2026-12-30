import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { dockerMetricsQuery, hostMetricsQuery } from '../lib/api'
import { locale, useT } from '../lib/i18n'
import { useMetricsStream } from '../lib/live'
import { DockerMetrics } from './docker-metrics'
import { HostHistory, HostMetrics } from './host-metrics'
import { cx } from './ui'
import { useCan } from '../lib/roles'

const OPEN_KEY = 'server-details-open'

const percent = (n: number | null | undefined) => (n == null ? '—' : `${new Intl.NumberFormat(locale(), { maximumFractionDigits: 0 }).format(n)}%`)
const level = (n: number | null | undefined) => (n == null ? '' : n >= 90 ? 'text-danger' : n >= 75 ? 'text-warn' : 'text-fg')

/**
 * The state of the server in one line: how full it is and whether Docker answers. It
 * unfolds into the live, stored and Docker readings; the choice is remembered in this browser.
 */
export function ServerLine() {
  const t = useT()
  const host = useQuery(hostMetricsQuery)
  // Docker's readings name every container: not for a member limited to some projects.
  const { limited } = useCan()
  const docker = useQuery({ ...dockerMetricsQuery, enabled: !limited })
  useMetricsStream('host')
  useMetricsStream('docker', !limited)
  const [open, setOpen] = useState(() => {
    try { return localStorage.getItem(OPEN_KEY) === '1' } catch { return false }
  })
  const toggle = () => {
    const next = !open
    setOpen(next)
    try { localStorage.setItem(OPEN_KEY, next ? '1' : '0') } catch { /* storage blocked */ }
  }
  const m = host.data
  const d = docker.data
  const down = docker.isError || (d && !d.online)
  const readings = [[t.metrics.cpu, m?.cpu.percent], [t.metrics.ram, m?.memory?.percent], [t.metrics.disk, m?.disk?.percent]] as const
  return (
    <section className="space-y-4">
      <button type="button" aria-expanded={open} onClick={toggle}
        className="flex w-full flex-wrap items-center gap-x-5 gap-y-1 border border-line bg-surface px-4 py-3 text-start text-sm text-muted hover:bg-raised">
        <span className="font-medium text-fg">{t.overview.server}</span>
        {host.isError
          ? <span className="text-warn">{t.metrics.failed}</span>
          : readings.map(([label, value]) => <span key={label}>{label} <span dir="ltr" className={cx('tabular-nums', level(value))}>{percent(value)}</span></span>)}
        {!limited && <span>Docker <span className={down ? 'text-danger' : 'text-fg'}>{down ? t.dockerMetrics.offline : d ? t.overview.containers(d.containers?.running ?? 0) : '—'}</span></span>}
        <span className="ms-auto text-xs">{open ? t.overview.hideDetails : t.overview.details}</span>
      </button>
      {open && <><HostMetrics /><HostHistory />{!limited && <DockerMetrics />}</>}
    </section>
  )
}
