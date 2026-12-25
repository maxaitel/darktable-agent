import { useMemo, useState } from 'react'
import { ContextMenu } from 'radix-ui'
import { toast } from 'sonner'
import {
  ArrowDownUp,
  Copy,
  Download,
  ExternalLink,
  ChevronDown,
  ImageOff,
  Search,
  Upload,
  Clock3,
  X,
  CircleAlert,
  ImagePlus,
  Images,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Empty,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
  EmptyDescription,
  EmptyContent,
} from '@/components/ui/empty'
import { Tabs } from '@/components/ui/tabs'
import { InputGroup, InputGroupInput, InputGroupAddon, InputGroupButton } from '@/components/ui/input-group'
import {
  DropdownMenu,
  DropdownMenuGroup,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
} from '@/components/ui/dropdown-menu'
import { FilterBar, ImageShimmer, Rays, type Filter } from '@/components/bencho'
import { type Photo, copyImage, libraryImage, gradeLabel, inProgress, isBusy } from '@/lib/api'
import { cue } from '@/lib/sounds'
import type { Selection } from './Portfolios'

const orders = ['Newest first', 'Oldest first', 'File name']
function Caption({ p }: { p: Photo }) {
  switch (p.job?.status) {
    case 'importing':
      return (
        <span>
          <Rays />
          Importing
        </span>
      )
    case 'queued':
      return (
        <span>
          <Clock3 />
          Queued
        </span>
      )
    case 'running':
      return (
        <span className="working">
          <Rays />
          Grading
        </span>
      )
    case 'failed':
      return (
        <span className="problem">
          <CircleAlert />
          Retry
        </span>
      )
    case 'cancelled':
      return <span>Stopped</span>
    default:
      if (p.rendering)
        return (
          <span className="working">
            <Rays />
            Rendering
          </span>
        )
      return <span>{gradeLabel(p.currentGrade)}</span>
  }
}

function Thumbnail({ p, src }: { p: Photo; src: string }) {
  const [state, setState] = useState<'loading' | 'ok' | 'failed'>('loading')
  if (state === 'failed' || (!p.imgid && !isBusy(p)))
    return (
      <span className="missing-thumb">
        <ImageOff />
      </span>
    )
  return (
    <>
      {state === 'loading' && <ImageShimmer />}
      {p.imgid > 0 && (
        <img
          src={src}
          alt=""
          data-loaded={state === 'ok'}
          loading="lazy"
          decoding="async"
          onLoad={() => setState('ok')}
          onError={() => setState('failed')}
        />
      )}
    </>
  )
}

function Shot({ p, addToPortfolio }: { p: Photo; addToPortfolio: (source: Selection) => void }) {
  const grade = p.currentGrade ?? (isBusy(p) ? p.job?.grade : null)
  const image = libraryImage(p)
  const thumbnail = image + '&size=640'
  const link = (
    <a href={'#photo/' + p.id} className="shot" onClick={() => cue('pick')}>
      <div className="picture">
        <Thumbnail p={p} key={thumbnail} src={thumbnail} />
      </div>
      <div className="caption">
        <span>
          {p.job?.unseen && (
            <span className="dot">
              <span className="sr-only">Unseen </span>
            </span>
          )}
          <span className="truncate" title={p.name}>
            {p.name}
          </span>
        </span>
        <Caption p={p} />
      </div>
    </a>
  )
  if (!p.imgid) return link

  function copy() {
    const id = toast.loading('Copying full-resolution image…')
    copyImage(image).then(
      () => toast.success('Image copied', { id }),
      () => toast.error('Open the photo and use Copy Image in the editor.', { id }),
    )
  }

  return (
    <ContextMenu.Root>
      <ContextMenu.Trigger asChild>{link}</ContextMenu.Trigger>
      <ContextMenu.Portal>
        <ContextMenu.Content className="shot-menu" collisionPadding={8}>
          {grade != null && (
            <ContextMenu.Item onSelect={() => addToPortfolio({ photoId: p.id, grade })}>
              <ImagePlus /> Add to portfolio
            </ContextMenu.Item>
          )}
          <ContextMenu.Item onSelect={copy}>
            <Copy /> Copy Image
          </ContextMenu.Item>
          <ContextMenu.Item asChild>
            <a href={image} target="_blank" rel="noreferrer">
              <ExternalLink /> Open full resolution
            </a>
          </ContextMenu.Item>
          <ContextMenu.Item asChild>
            <a href={image} download={p.name.replace(/\.[^.]*$/, '') + '.jpg'}>
              <Download /> Download JPEG
            </a>
          </ContextMenu.Item>
        </ContextMenu.Content>
      </ContextMenu.Portal>
    </ContextMenu.Root>
  )
}

type Props = {
  addToPortfolio: (source: Selection) => void
  photos: Photo[]
  open: () => void
  batching: boolean
  connected: boolean
}
export default function Library({ photos, open, batching, connected, addToPortfolio }: Props) {
  const [search, setSearch] = useState('')
  const [order, setOrder] = useState(orders[0])
  const [filter, setFilter] = useState<Filter>('all')
  const visible = useMemo(() => {
    const list = photos.filter(
      (p) =>
        (filter === 'all' || (filter === 'unseen' ? p.job?.unseen : inProgress(p))) &&
        p.name.toLowerCase().includes(search.trim().toLowerCase()),
    )
    return list.sort((a, b) =>
      order === orders[2]
        ? a.name.localeCompare(b.name, undefined, { numeric: true })
        : order === orders[1]
          ? a.createdAt - b.createdAt
          : b.createdAt - a.createdAt,
    )
  }, [photos, filter, order, search])
  const unseen = photos.filter((p) => p.job?.unseen).length
  const active = photos.filter(inProgress).length
  const action = (
    <Button className="upload-photos" onClick={open}>
      {batching ? <Rays /> : <Upload data-icon="inline-start" />}
      {batching ? 'Uploads' : connected ? 'Upload photos' : 'Sign in with ChatGPT'}
    </Button>
  )

  return (
    <main className="library">
      <div className="lib-top">
        <div className="lib-title">
          <h1>Library</h1>
          <span>
            {photos.length} {photos.length === 1 ? 'photo' : 'photos'}
          </span>
        </div>
        {photos.length > 0 && action}
      </div>
      {photos.length === 0 ? (
        <Empty className="dropzone">
          <EmptyHeader>
            <EmptyMedia>
              <span className="empty-stack">
                <Images />
              </span>
            </EmptyMedia>
            <EmptyTitle>Drop your photos here</EmptyTitle>
            <EmptyDescription>
              Choose one shot or a whole batch. Darkroom grades each photo and marks it Unseen when it’s
              ready.
            </EmptyDescription>
          </EmptyHeader>
          <EmptyContent>
            {action}
            <p className="hint">RAW, JPEG, PNG or TIFF · Up to 256 MiB each</p>
          </EmptyContent>
        </Empty>
      ) : (
        <>
          <div className="lib-tools">
            <Tabs
              value={filter}
              onValueChange={(v) => {
                setFilter(v as Filter)
                cue('click')
              }}
            >
              <FilterBar selected={filter} unseen={unseen} active={active} />
            </Tabs>
            <div className="search-sort">
              <InputGroup className="search">
                <InputGroupInput
                  aria-label="Search photos"
                  placeholder="Search photos"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                />
                <InputGroupAddon>
                  <Search />
                </InputGroupAddon>
                {search && (
                  <InputGroupAddon align="inline-end">
                    <InputGroupButton aria-label="Clear search" onClick={() => setSearch('')}>
                      <X />
                    </InputGroupButton>
                  </InputGroupAddon>
                )}
              </InputGroup>
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button variant="outline" className="sort" aria-label={'Sort photos, ' + order}>
                    <ArrowDownUp data-icon="inline-start" />
                    <span>{order}</span>
                    <ChevronDown data-icon="inline-end" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent className="fold" align="end" sideOffset={6}>
                  <DropdownMenuGroup>
                    <DropdownMenuRadioGroup
                      value={order}
                      onValueChange={(next) => {
                        setOrder(next)
                        cue('click')
                      }}
                    >
                      {orders.map((v) => (
                        <DropdownMenuRadioItem key={v} value={v}>
                          {v}
                        </DropdownMenuRadioItem>
                      ))}
                    </DropdownMenuRadioGroup>
                  </DropdownMenuGroup>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          </div>
          {visible.length === 0 ? (
            <Empty className="no-results">
              <EmptyHeader>
                <EmptyTitle>
                  {search
                    ? 'No matching photos'
                    : filter === 'unseen'
                      ? 'You’re all caught up'
                      : 'No grades in progress'}
                </EmptyTitle>
              </EmptyHeader>
              <EmptyContent>
                <Button
                  variant="secondary"
                  onClick={() => {
                    setSearch('')
                    setFilter('all')
                  }}
                >
                  Show all photos
                </Button>
              </EmptyContent>
            </Empty>
          ) : (
            <div className="contact" aria-label="Photos">
              {visible.map((p) => (
                <Shot p={p} key={p.id} addToPortfolio={addToPortfolio} />
              ))}
            </div>
          )}
        </>
      )}
    </main>
  )
}
