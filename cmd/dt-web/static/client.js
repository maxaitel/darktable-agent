// Dependency-free ES module. Pass the API origin for a separate local frontend.
export function darkroom(origin = '') {
  async function request(path, options) {
    const response = await fetch(origin + '/api/' + path, options)
    if (response.redirected || response.headers.get('content-type')?.includes('text/html')) {
      throw new Error('Sign in again to continue.')
    }
    if (!response.ok) {
      const detail = await response.json().catch(() => ({}))
      throw Object.assign(new Error(detail.error || response.statusText), { status: response.status })
    }
    return response
  }

  const post = (body) => ({
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  const json = (path, options) => request(path, options).then((r) => r.json())
  const photo = (id) => 'photos/' + encodeURIComponent(id)
  const download = (id, format, grade) =>
    request(
      photo(id) + '/export.' + format + (grade == null ? '' : '?grade=' + encodeURIComponent(grade)),
    ).then((r) => r.blob())
  const jobPath = (id, method, job) => photo(id) + '/' + method + '?jobId=' + encodeURIComponent(job)
  return {
    session: () => json('session'),
    async importPhoto(file, prompt = '', { onProgress = () => {} } = {}) {
      const item = { file, offset: 0 }
      await transfer(item, prompt, request, onProgress)
      return { id: item.id, accepted: item.accepted }
    },
    queue: (id, prompt = '', grade) => json(photo(id) + '/jobs', post({ prompt, grade })),
    cancel: (id, job) => json(jobPath(id, 'cancel', job), post({})),
    seen: (id, job) => json(jobPath(id, 'seen', job), post({})),
    async *watch(id, job, { signal } = {}) {
      yield* withImages(await request(jobPath(id, 'events', job), { signal }))
    },
    account: () => json('account'),
    login: () => json('login', post({})),
    cancelLogin: () => json('login/cancel', post({})),
    logout: () => json('logout', post({})),
    upload(file) {
      const body = new FormData()
      body.append('file', file)
      return json('photos', { method: 'POST', body })
    },
    photos: () => json('photos'),
    photo: (id) => json(photo(id)),
    latestRun: (id, { signal } = {}) => json(photo(id) + '/run', { signal }),
    preview: (id, params = {}) =>
      request(photo(id) + '/preview?' + new URLSearchParams(params)).then((r) => r.blob()),
    edit: (id, action, params = {}) => json(photo(id) + '/edits', post({ ...params, action })),
    exportJPEG: (id, grade) => download(id, 'jpg', grade),
    exportOriginal: (id, grade) => download(id, 'zip', grade),
    interrupt: (id, turnId) =>
      json(photo(id) + '/interrupt?turnId=' + encodeURIComponent(turnId), post({})),
    async *turn(id, prompt = '', { signal, grade, previews = false } = {}) {
      const response = await request(photo(id) + '/turns', { ...post({ prompt, grade, previews }), signal })
      yield* withImages(response)
    },
  }
}

// The UI retains this object with the File while retrying. A second attempt
// can reuse the same upload ID and offset, even after a lost final response.
export async function transfer(item, prompt, request, onProgress) {
  if (!item.id) {
    const spec = { name: item.file.name, size: item.file.size, prompt }
    const result = await request('imports', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(spec),
    })
    const { id, chunkSize } = await result.json()
    if (!id || !Number.isSafeInteger(chunkSize) || chunkSize < 1)
      throw new Error('Invalid upload response.')
    item.id = id
    item.chunkSize = chunkSize
  }
  let failures = 0
  while (!item.accepted) {
    const body = item.file.slice(item.offset, item.offset + item.chunkSize)
    const path = 'imports/' + encodeURIComponent(item.id) + '?offset=' + item.offset
    try {
      const result = await request(path, { method: 'POST', body, signal: AbortSignal.timeout(120000) })
      const { accepted, offset } = await result.json()
      if (accepted) {
        item.offset = item.file.size
        item.accepted = true
      } else if (
        Number.isSafeInteger(offset) &&
        offset >= 0 &&
        offset < item.file.size &&
        offset !== item.offset
      ) {
        item.offset = offset
      } else {
        throw new Error('Upload stalled. Retry to continue.')
      }
      failures = 0
    } catch (error) {
      if (error.status === 404) {
        item.id = undefined
        item.offset = 0
      }
      if (++failures >= 3 || error.status < 500) throw error
      await new Promise((resolve) => setTimeout(resolve, failures * 650))
      continue
    }
    onProgress(item.offset, item.file.size)
  }
}

export async function* readEvents(response) {
  if (response.status === 204) return
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
  let pending = ''
  try {
    for (;;) {
      const { value, done } = await reader.read()
      if (done) throw new Error('Activity stream ended early.')
      // Large JPEG events arrive in many chunks. Scan only new text.
      const lines = value.split('\n')
      lines[0] = pending + lines[0]
      pending = lines.pop()
      for (const line of lines) {
        if (!line.startsWith('data: ')) continue
        const event = JSON.parse(line.slice(6))
        yield event
        if (event.type === 'done') return
      }
    }
  } finally {
    await reader.cancel().catch(() => {})
  }
}

async function* withImages(response) {
  for await (const event of readEvents(response)) {
    if (event.type === 'preview') {
      const raw = atob(event.jpeg)
      const bytes = new Uint8Array(raw.length)
      for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i)
      event.image = new Blob([bytes], { type: 'image/jpeg' })
      delete event.jpeg
    }
    yield event
  }
}
