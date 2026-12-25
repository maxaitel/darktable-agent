import { useEffect, useState } from 'react'
import {
  ArrowLeft,
  ArrowDown,
  ArrowUp,
  Check,
  ChevronRight,
  Copy,
  ExternalLink,
  ImagePlus,
  Plus,
  Trash2,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { get, gradeLabel, imageURL, message, post, type Photo } from '@/lib/api'
import './portfolios.css'

export type Selection = { photoId: string; grade: number }
type Portfolio = { title: string; slug: string; revision: string; published: boolean; items: Selection[] }
type Props = { photos: Photo[]; source?: Selection; close: () => void }
const endpoint = '/api/portfolios'
const pathFor = (title: string) =>
  title
    .normalize('NFKD')
    .toLowerCase()
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .slice(0, 64)
    .replace(/^-|-$/g, '')

function Thumb({ photo, grade }: { photo?: Photo; grade?: number }) {
  return photo && grade != null ? (
    <img src={imageURL(photo, grade) + '&size=640'} alt="" loading="lazy" decoding="async" />
  ) : (
    <ImagePlus aria-hidden="true" />
  )
}

export default function Portfolios({ photos, source, close }: Props) {
  const [all, setAll] = useState<Portfolio[]>()
  const [draft, edit] = useState<Portfolio>()
  const [picking, pick] = useState(false)
  const [search, find] = useState('')
  const [manualPath, setManualPath] = useState(false)
  const [saving, save] = useState(false)
  const [error, fail] = useState('')
  const [confirm, ask] = useState<'delete' | 'unpublish' | 'close' | 'back'>()
  const [copied, copiedLink] = useState(false)
  const byID = new Map(photos.map((p) => [p.id, p]))
  const original = all?.find((c) => c.revision === draft?.revision)
  const dirty =
    draft &&
    (original
      ? JSON.stringify(original) !== JSON.stringify(draft)
      : !!(draft.title || draft.slug || draft.items.length))
  const selected = new Map(draft?.items.map((i) => [i.photoId, i.grade]))
  const options = photos
    .filter((p) => p.grades.length && p.name.toLowerCase().includes(search.trim().toLowerCase()))
    .sort((a, b) => b.createdAt - a.createdAt)
  useEffect(() => {
    const controller = new AbortController()
    get<Portfolio[]>(endpoint, controller.signal)
      .then(setAll)
      .catch((e) => {
        if (!controller.signal.aborted) fail(message(e))
      })
    return () => controller.abort()
  }, [])

  function open(c?: Portfolio) {
    const next = c ?? { slug: '', title: '', revision: '', published: false, items: [] }
    let items = next.items
    if (source) {
      items = items.some((i) => i.photoId === source.photoId)
        ? items.map((i) => (i.photoId === source.photoId && i.grade !== source.grade ? source : i))
        : [...items, source]
    }
    edit({ ...next, items })
    setManualPath(!!c)
    copiedLink(false)
    fail('')
  }

  function leave(action: 'close' | 'back') {
    if (saving) return
    if (confirm) return ask(undefined)
    if (picking) return pick(false)
    if (dirty) return ask(action)
    if (action === 'close') close()
    else {
      edit(undefined)
      fail('')
    }
  }

  function update(change: Partial<Portfolio>) {
    if (!draft) return
    edit({ ...draft, ...change })
    fail('')
  }

  function move(i: number, shift: number) {
    if (!draft) return
    const items = [...draft.items]
    const [one] = items.splice(i, 1)
    items.splice(i + shift, 0, one)
    update({ items })
  }

  async function commit(action: 'save' | 'unpublish' | 'delete', published = false) {
    if (!draft || saving) return
    save(true)
    fail('')
    try {
      const result = await post<Portfolio>(endpoint, {
        action,
        title: draft.title,
        slug: draft.slug,
        revision: draft.revision,
        published,
        items: draft.items.map(({ photoId, grade }) => ({ photoId, grade })),
      })
      const others = (all ?? []).filter((c) => c.slug !== draft.slug)
      if (action === 'delete') {
        setAll(others)
        edit(undefined)
      } else {
        setAll([...others, result])
        edit(result)
        setManualPath(true)
        copiedLink(false)
      }
      toast.success(
        action === 'delete'
          ? 'Portfolio deleted'
          : action === 'unpublish'
            ? 'Portfolio unpublished'
            : published
              ? draft.published
                ? 'Portfolio updated'
                : 'Portfolio published'
              : 'Draft saved',
      )
    } catch (e) {
      fail(message(e))
    } finally {
      ask(undefined)
      save(false)
    }
  }

  function confirmAction() {
    if (confirm === 'delete' || confirm === 'unpublish') return void commit(confirm)
    if (confirm === 'close') return close()
    ask(undefined)
    edit(undefined)
    fail('')
  }

  const title = confirm
    ? confirm === 'delete'
      ? 'Delete portfolio?'
      : confirm === 'unpublish'
        ? 'Unpublish portfolio?'
        : 'Discard changes?'
    : picking
      ? 'Choose photos'
      : draft
        ? draft.revision
          ? 'Edit portfolio'
          : 'New portfolio'
        : source
          ? 'Add to portfolio'
          : 'Portfolios'
  const canSave = !!draft?.title.trim() && !!draft.slug && !saving
  const url = location.origin + '/' + draft?.slug
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v) leave('close')
      }}
    >
      <DialogContent className="portfolios" showCloseButton={false}>
        <div className="pf-head">
          {draft && !confirm && (
            <Button
              variant="ghost"
              size="icon"
              aria-label="Go back"
              disabled={saving}
              onClick={() => leave('back')}
            >
              <ArrowLeft />
            </Button>
          )}
          <DialogTitle>{title}</DialogTitle>
          <Button
            variant="ghost"
            size="icon"
            aria-label="Close"
            disabled={saving}
            onClick={() => leave('close')}
          >
            <X />
          </Button>
        </div>
        <DialogDescription className="sr-only">
          Choose saved versions to display in a shareable photo gallery.
        </DialogDescription>
        {error && (
          <p role="alert" className="problem">
            {error}
          </p>
        )}
        {confirm ? (
          <>
            <p>
              {confirm === 'delete'
                ? 'This removes the portfolio and its public link. The photos stay in your library.'
                : confirm === 'unpublish'
                  ? 'The public page and its image links will stop working. Your saved selection stays as a private draft.'
                  : 'Your unsaved selection and changes will be lost.'}
            </p>
            <div className="pf-actions">
              <Button variant="outline" onClick={() => ask(undefined)} disabled={saving}>
                Cancel
              </Button>
              <Button variant="destructive" onClick={confirmAction} disabled={saving}>
                {confirm === 'delete'
                  ? 'Delete portfolio'
                  : confirm === 'unpublish'
                    ? 'Unpublish'
                    : 'Discard'}
              </Button>
            </div>
          </>
        ) : !draft ? (
          <>
            {source && (
              <div className="pf-source">
                <Thumb photo={byID.get(source.photoId)} grade={source.grade} />
                <span>
                  {byID.get(source.photoId)?.name} · {gradeLabel(source.grade)}
                </span>
              </div>
            )}
            {!all && !error && <p>Loading portfolios…</p>}
            {all && (
              <>
                <div className="pf-scroll">
                  {all.length === 0 && (
                    <p>
                      Choose your photos, set their order, then publish a page anyone with the link can view.
                    </p>
                  )}
                  {all.map((c) => (
                    <button key={c.slug} className="pf-row pf-collection" onClick={() => open(c)}>
                      <Thumb photo={byID.get(c.items[0]?.photoId)} grade={c.items[0]?.grade} />
                      <span>
                        <strong>{c.title}</strong>
                        <small>
                          /{c.slug} · {c.items.length} {c.items.length === 1 ? 'photo' : 'photos'} ·{' '}
                          {c.published ? 'Public' : 'Draft'}
                        </small>
                      </span>
                      <ChevronRight />
                    </button>
                  ))}
                </div>
                <div className="pf-actions">
                  <Button onClick={() => open()}>
                    <Plus /> New portfolio
                  </Button>
                </div>
              </>
            )}
          </>
        ) : picking ? (
          <>
            <input
              type="search"
              placeholder="Search photos"
              aria-label="Search photos to add"
              value={search}
              onChange={(e) => find(e.target.value)}
            />
            <div className="pf-scroll pf-picker">
              {options.length === 0 && (
                <p>{search ? 'No matching photos.' : 'Your saved photos will appear here.'}</p>
              )}
              {options.map((p) => {
                const grade = selected.get(p.id) ?? p.currentGrade ?? p.grades.length - 1
                const on = selected.has(p.id)
                return (
                  <button
                    key={p.id}
                    aria-pressed={on}
                    onClick={() =>
                      update({
                        items: on
                          ? draft.items.filter((i) => i.photoId !== p.id)
                          : [...draft.items, { photoId: p.id, grade }],
                      })
                    }
                  >
                    <Thumb photo={p} grade={grade} />
                    <span>{p.name}</span>
                    {on && <Check />}
                  </button>
                )
              })}
            </div>
            <div className="pf-actions">
              <span>{selected.size} selected</span>
              <Button onClick={() => pick(false)}>Done</Button>
            </div>
          </>
        ) : (
          <>
            <div className="pf-fields">
              <label>
                Title
                <input
                  value={draft.title}
                  disabled={saving}
                  placeholder="Air"
                  maxLength={100}
                  onChange={(e) =>
                    update({
                      title: e.target.value,
                      ...(manualPath ? {} : { slug: pathFor(e.target.value) }),
                    })
                  }
                />
              </label>
              <label>
                Public URL
                <span className="pf-url">
                  <span>{location.host}/</span>
                  <input
                    value={draft.slug}
                    disabled={saving || !!draft.revision}
                    aria-label="Portfolio URL path"
                    placeholder="air"
                    maxLength={64}
                    onChange={(e) => {
                      setManualPath(true)
                      update({ slug: e.target.value.toLowerCase() })
                    }}
                  />
                </span>
              </label>
            </div>
            <div className="pf-sub">
              <strong>
                {draft.items.length} {draft.items.length === 1 ? 'photo' : 'photos'}
              </strong>
              <Button
                variant="outline"
                disabled={saving}
                onClick={() => {
                  find('')
                  pick(true)
                }}
              >
                <ImagePlus /> Add photos
              </Button>
            </div>
            <div className="pf-scroll pf-order">
              {draft.items.length === 0 && (
                <button
                  className="pf-empty"
                  onClick={() => {
                    find('')
                    pick(true)
                  }}
                  disabled={saving}
                >
                  <ImagePlus /> Choose photos from your library
                </button>
              )}
              {draft.items.map((item, i) => {
                const p = byID.get(item.photoId)
                return (
                  <div key={item.photoId} className="pf-row">
                    <Thumb photo={p} grade={item.grade} />
                    <span>
                      <strong>{p?.name ?? 'Unavailable photo'}</strong>
                      <select
                        aria-label={'Version of ' + p?.name}
                        disabled={saving}
                        value={item.grade}
                        onChange={(e) =>
                          update({
                            items: draft.items.map((v, n) =>
                              n === i ? { ...v, grade: Number(e.target.value) } : v,
                            ),
                          })
                        }
                      >
                        {p?.grades.map((_, n) => (
                          <option key={n} value={n}>
                            {gradeLabel(n)}
                          </option>
                        ))}
                      </select>
                    </span>
                    <Button
                      size="icon"
                      variant="ghost"
                      aria-label={'Move photo ' + (i + 1) + ' up'}
                      disabled={saving || i === 0}
                      onClick={() => move(i, -1)}
                    >
                      <ArrowUp />
                    </Button>
                    <Button
                      size="icon"
                      variant="ghost"
                      aria-label={'Move photo ' + (i + 1) + ' down'}
                      disabled={saving || i === draft.items.length - 1}
                      onClick={() => move(i, 1)}
                    >
                      <ArrowDown />
                    </Button>
                    <Button
                      size="icon"
                      variant="ghost"
                      aria-label={'Remove photo ' + (i + 1)}
                      disabled={saving}
                      onClick={() => update({ items: draft.items.filter((_, n) => i !== n) })}
                    >
                      <X />
                    </Button>
                  </div>
                )
              })}
            </div>
            {draft.published && (
              <div className="pf-live">
                <a href={url} target="_blank" rel="noreferrer">
                  View public page <ExternalLink />
                </a>
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={async () => {
                    try {
                      await navigator.clipboard.writeText(url)
                      copiedLink(true)
                    } catch {
                      fail('Copy the address from View public page.')
                    }
                  }}
                >
                  {copied ? <Check /> : <Copy />}
                  {copied ? 'Copied' : 'Copy link'}
                </Button>
              </div>
            )}
            <p>
              {draft.published ? 'Updates replace the public selection.' : 'Drafts are private.'} Publishing
              makes the selected full-resolution JPEGs available to anyone with the link.
            </p>
            <div className="pf-actions">
              {draft.revision && (
                <Button
                  variant="ghost"
                  size="icon"
                  disabled={saving}
                  aria-label="Delete portfolio"
                  title="Delete portfolio"
                  onClick={() => ask('delete')}
                >
                  <Trash2 />
                </Button>
              )}
              {draft.published && (
                <Button variant="ghost" disabled={saving} onClick={() => ask('unpublish')}>
                  Unpublish
                </Button>
              )}
              {!draft.published && draft.revision && !dirty && !!draft.items.length && (
                <Button variant="outline" asChild>
                  <a target="_blank" rel="noreferrer" href={endpoint + '/' + draft.slug + '/preview'}>
                    Preview <ExternalLink />
                  </a>
                </Button>
              )}
              {!draft.published && (dirty || !draft.revision) && (
                <Button variant="outline" disabled={!canSave} onClick={() => commit('save')}>
                  Save draft
                </Button>
              )}
              <Button
                disabled={!canSave || !draft.items.length || (draft.published && !dirty)}
                onClick={() => commit('save', true)}
              >
                {saving ? 'Saving…' : draft.published ? 'Update page' : 'Publish'}
              </Button>
            </div>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}
