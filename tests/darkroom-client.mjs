import assert from 'node:assert/strict'
import { test } from 'node:test'
import { darkroom, readEvents, transfer } from '../cmd/dt-web/static/client.js'

test('a lost final receipt retries the same part before reporting the upload as safe', async () => {
  const item = { file: new File(['abcdef'], 'shot.CR3'), offset: 0 }
  const progress = []
  const requests = []
  let receiptLost = false
  const request = async (path, options) => {
    assert.equal(options.method, 'POST')
    if (path === 'imports') {
      requests.push(JSON.parse(options.body))
      return Response.json({ id: 'abcd', chunkSize: 4 })
    }
    requests.push([path, await options.body.text()])
    if (item.offset === 0) return Response.json({ offset: 4 })
    if (!receiptLost) {
      receiptLost = true
      throw new TypeError('connection lost after commit')
    }
    assert.deepEqual(progress, [4])
    assert.ok(!item.accepted)
    return Response.json({ accepted: true })
  }
  const send = () => transfer(item, 'vintage', request, (offset) => progress.push(offset))
  await send()
  await send() // Retrying a batch must skip a file that is already committed.
  assert.deepEqual(requests, [
    { name: 'shot.CR3', size: 6, prompt: 'vintage' },
    ['imports/abcd?offset=0', 'abcd'],
    ['imports/abcd?offset=4', 'ef'],
    ['imports/abcd?offset=4', 'ef'],
  ])
  assert.deepEqual(progress, [4, 6])
  assert.equal(item.accepted, true)
})

test('expired staging restarts with the original file and style only on manual retry', async () => {
  const item = { file: new File(['full'], 'a.jpg'), id: 'old', offset: 2, chunkSize: 2 }
  const paths = []
  const request = async (path, { body }) => {
    paths.push(path)
    if (path === 'imports/old?offset=2') throw Object.assign(Error('expired'), { status: 404 })
    if (path === 'imports') {
      assert.equal(JSON.parse(body).prompt, 'warm')
      return Response.json({ id: 'new', chunkSize: 8 })
    }
    assert.equal(await body.text(), 'full')
    return Response.json({ accepted: true })
  }
  const send = () => transfer(item, 'warm', request, () => {})
  await assert.rejects(send(), /expired/)
  assert.equal(item.offset, 0)
  assert.equal(item.id, undefined)
  await send()
  assert.deepEqual(paths, ['imports/old?offset=2', 'imports', 'imports/new?offset=0'])
})

test('watch reconstructs split UTF-8 and a large JPEG and releases the stream on done', async (t) => {
  const bytes = Buffer.alloc(210000, 0xab)
  const message = { type: 'text', itemId: 'step', delta: 'Highlights −½ EV' }
  const preview = { type: 'preview', number: 3, jpeg: bytes.toString('base64') }
  const payload = Buffer.from([message, preview, { type: 'done' }]
    .map(event => 'data: ' + JSON.stringify(event) + '\n\n').join(''))
  let cancelled = false
  const stream = new ReadableStream({
    start(controller) {
      const split = payload.indexOf('−') + 1
      controller.enqueue(payload.subarray(0, split))
      for (let i = split; i < payload.length; i += 997) controller.enqueue(payload.subarray(i, i + 997))
    },
    cancel() { cancelled = true },
  })
  t.mock.method(globalThis, 'fetch', async (path) => {
    assert.equal(path, '/api/photos/p/events?jobId=j')
    return new Response(stream)
  })
  const [text, frame, end] = await Array.fromAsync(darkroom().watch('p', 'j'))
  assert.deepEqual(text, message)
  assert.equal(frame.image.type, 'image/jpeg')
  assert.equal(frame.number, 3)
  assert.equal(frame.jpeg, undefined)
  assert.deepEqual(Buffer.from(await frame.image.arrayBuffer()), bytes)
  assert.equal(end.type, 'done')
  assert.equal(cancelled, true)
})

test('a finished job can have no stream, but losing a running stream needs a reconnect', async () => {
  assert.deepEqual(await Array.fromAsync(readEvents(new Response(null, { status: 204 }))), [])
  const interrupted = new Response('data: {"type":"ping"}\n\ndata: {"type":"preview","jpeg":"')
  await assert.rejects(Array.fromAsync(readEvents(interrupted)), /stream ended early/)
})
