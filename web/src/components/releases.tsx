import { changelog } from '../changelog'
import { useLang, useT } from '../lib/i18n'
import { Badge, cx } from './ui'

/** How many versions the menu lists. */
const SHOWN = 3

/** The last versions and what changed in them, the running one first. */
export default function Releases({ version, fresh }: { version: string; fresh: boolean }) {
  const t = useT()
  const lang = useLang()
  // The running version first; a build without an entry of its own (dev, a patch) takes the newest.
  const running = version.replace(/^v/, '')
  const at = Math.max(0, changelog.findIndex((r) => r.version === running))
  const releases = changelog.slice(at, at + SHOWN)
  const date = new Intl.DateTimeFormat(lang, { dateStyle: 'medium', timeZone: 'UTC' })

  return (
    <ol className="max-h-96 divide-y divide-line overflow-y-auto">
      {releases.map((release, i) => {
        const current = i === 0
        return (
          <li
            key={release.version}
            aria-current={current || undefined}
            className={cx('border-s-2 px-4 py-3', current ? 'border-s-accent' : 'border-s-transparent', current && fresh && 'bg-accent/10')}
          >
            <div className="flex items-center gap-2">
              <span dir="ltr" className={cx('font-pixel text-sm', current ? 'text-accent' : 'text-fg')}>
                {current ? version : release.version}
              </span>
              {current && <Badge tone={fresh ? 'accent' : 'muted'}>{fresh ? t.shell.newVersion : t.shell.currentVersion}</Badge>}
              {release.date && !(current && release.version !== running) && (
                <time dateTime={release.date} className="ms-auto text-xs text-muted">{date.format(new Date(release.date))}</time>
              )}
            </div>
            <ul className="mt-2 space-y-1.5 text-xs text-muted">
              {(release.changes[lang] ?? release.changes.en).map((line) => (
                <li key={line} className="flex gap-2">
                  <span aria-hidden className={current ? 'text-accent' : undefined}>+</span>
                  <span className="min-w-0 break-words">{line}</span>
                </li>
              ))}
            </ul>
          </li>
        )
      })}
    </ol>
  )
}
