import { readEvents, transfer } from '../../../static/client.js'

export type Stage = 'importing' | 'queued' | 'running' | 'failed' | 'cancelled' | 'completed'
export type Job = {
  id: string
  photoId: string
  status: Stage
  prompt: string
  grade: number | null
  createdAt: number
  startedAt?: number
  finishedAt?: number
  error?: string
  result?: number
  unseen: boolean
}
export type Photo = {
  id: string
  name: string
  imgid: number
  width: number
  height: number
  grades: { imgid: number; prompt?: string }[]
  currentGrade: number | null
  rendering?: boolean
  createdAt: number
  updatedAt?: number
  threadId?: string
  job?: Job
}
export type Session = {
  hosted?: boolean
  email?: string
  account?: { type: string; planType?: string } | null
  pending?: boolean
  error?: string
}
export type Step = {
  type: 'tool' | 'text'
  itemId: string
  tool?: string
  status?: string
  label?: string
  durationMs?: number
  delta?: string
}
export type Run = {
  turnId: string
  status: string
  model?: string
  reasoningEffort?: string
  items: Step[]
  startedAt?: number
  durationMs?: number
}
export type Frame = { jobId: string; src: string; number: number; view: string }
export type Update =
  | Step
  | { type: 'run'; run: Run }
  | { type: 'preview'; jpeg: string; number: number; view: string }
  | { type: 'done' | 'ping' }
export type Upload = { file: File; offset: number; id?: string; chunkSize?: number; accepted?: boolean }

export const isBusy = (p: Photo) => !!p.job && ['importing', 'queued', 'running'].includes(p.job.status)
export const inProgress = (p: Photo) => isBusy(p) || !!p.rendering
export const photoURL = (id: string) => '/api/photos/' + encodeURIComponent(id)
export const gradeLabel = (n: number | null | 'live') =>
  n === 'live' ? 'Live' : n === null ? 'Current' : n === 0 ? 'Base' : 'Grade ' + n
// Omit size so the browser gets the same file as Export JPEG.
export function imageURL(p: Photo, grade: number | null, retry = 0) {
  const version = grade === null ? 'v=' + (p.updatedAt ?? 0) : 'grade=' + grade
  return photoURL(p.id) + '/preview?' + version + (retry ? '&retry=' + retry : '')
}
export function libraryImage(photo: Photo) {
  const grade = photo.currentGrade ?? (isBusy(photo) ? (photo.job?.grade ?? 0) : null)
  return imageURL(photo, grade)
}
export const message = (e: unknown) => (e instanceof Error ? e.message : 'An error occurred.')

async function checked(url: string, opts?: RequestInit) {
  const response = await fetch(url, opts)
  if (response.redirected || response.headers.get('content-type')?.includes('text/html'))
    throw Error('Sign in again to continue.')
  if (!response.ok && response.status !== 304) {
    const result = await response.json().catch(() => ({}))
    throw Object.assign(
      Error(
        result.error ||
          (response.status === 403
            ? 'Access denied. Sign in again.'
            : 'The server is unavailable. Try again.'),
      ),
      { status: response.status },
    )
  }
  return response
}

export async function library(tag: string) {
  const res = await checked('/api/photos', tag ? { headers: { 'If-None-Match': tag } } : undefined)
  if (res.status === 304) return
  return { photos: (await res.json()) as Photo[], tag: res.headers.get('ETag') ?? '' }
}
export async function get<T>(path: string, signal?: AbortSignal): Promise<T> {
  return (await checked(path, { signal })).json()
}

// The grid only fetches thumbnails. Decode the full JPEG on an explicit
// copy, preserving its pixel dimensions in the clipboard's PNG format.
async function clipboardPNG(url: string) {
  const image = await createImageBitmap(await (await checked(url)).blob())
  const canvas = document.createElement('canvas')
  canvas.width = image.width
  canvas.height = image.height
  try {
    const ctx = canvas.getContext('2d')
    if (!ctx) throw Error('Cannot decode image.')
    ctx.drawImage(image, 0, 0)
    return await new Promise<Blob>((resolve, reject) =>
      canvas.toBlob((blob) => (blob ? resolve(blob) : reject(Error('Cannot copy image.'))), 'image/png'),
    )
  } finally {
    image.close()
    canvas.width = canvas.height = 0
  }
}

export async function copyImage(url: string) {
  // Start the write within the user gesture, before awaiting the fetch.
  await navigator.clipboard.write([new ClipboardItem({ 'image/png': clipboardPNG(url) })])
}

export async function post<T = unknown>(path: string, data: unknown = {}): Promise<T> {
  return (
    await checked(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    })
  ).json()
}

export async function upload(u: Upload, prompt: string, progress: () => void) {
  await transfer(
    u,
    prompt,
    (path: string, options: RequestInit) => checked('/api/' + path, options),
    progress,
  )
}

export async function download(p: Photo, grade: number | null, original: boolean) {
  const response = await checked(
    photoURL(p.id) + (original ? '/export.zip' : '/export.jpg') + (grade === null ? '' : '?grade=' + grade),
  )
  const kind = grade === null ? 'edit' : grade === 0 ? 'base' : 'grade-' + grade
  const a = document.createElement('a')
  a.href = URL.createObjectURL(await response.blob())
  a.download = p.name.replace(/\.[^.]*$/, '') + '-' + kind + (original ? '.zip' : '.jpg')
  document.body.append(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(a.href), 30000)
}

export async function watch(
  photo: string,
  job: string,
  signal: AbortSignal,
  onEvent: (ev: Update) => Promise<void>,
) {
  const response = await checked(photoURL(photo) + '/events?jobId=' + job, { signal })
  for await (const ev of readEvents(response)) {
    if (signal.aborted) return
    await onEvent(ev)
  }
}
