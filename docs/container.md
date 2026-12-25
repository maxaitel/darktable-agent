# Darkroom

## Grade a batch

1. Select **Upload photos** or drop several photos into the Library. Remove any shots you want to skip. Each file can be up to 256 MiB.
2. Leave **Style** blank for an automatic grade or enter a reference like “warm film”, “vintage” or “warm highlights, natural skin”. The brief is shared across this batch. Each photo gets its own Codex thread and edit history.
3. Select **Upload & grade**. Keep the tab open until the confirmation says you can close it. Hiding upload progress keeps the transfer running in the tab. If one transfer fails, **Retry uploads** retries the remaining files.
4. You can close the browser after upload. Darkroom runs three initial grades at a time by default. Set `DT_GRADE_CONCURRENCY` to a positive integer in `.env` to change this. Follow-ups on photos with a saved edit start immediately, even from Base, without using a batch slot. Each photo can have one active grade. You can retry cancelled grades. Interrupted jobs recover from their saved source when the server restarts.
5. Return to **Library → Unseen**. A yellow dot marks a new grade until that result loads in a visible editor. Opening another version or viewing a thumbnail leaves it unread. **In progress** shows imports, queued photos and active edits. Click **Library** or the darkroom logo to return to the same view.
6. Select a grade and refine it, or press **Send** with an empty prompt for another automatic pass. **←** and **→** step through versions. Press **C** or click **Compare** to put Base on the left. Drag across the image, use arrows with the divider focused, or press **Home** and **End** for the extremes. Double-click to recenter. Press **Esc** to leave comparison.
7. **Export → JPEG** renders the selected version at full resolution in sRGB, quality 95, without metadata or the divider. **RAW + edits** downloads a ZIP with the untouched camera file, its metadata, an editable XMP sidecar and any required `.dtdata` masks. For other files this option reads **Original + edits**.

The Library loads 640-pixel thumbnails. Right-click a thumbnail to copy, open or download the full-size image. If your browser blocks clipboard access, open the photo in the editor and use its native **Copy Image** menu. The editor and both sides of Compare use the full rendered dimensions, including any crop.

Darkroom prepares the thumbnail and full-resolution JPEG for each new grade in the background, even with all tabs closed. **Rendering** counts as work in progress until the cache is ready. It uses no grading slot. Opening a grade early shares the render already underway. Base renders on first view. Saved images live under `web/thumbs` and `web/fullsize` in the catalog volume. If a render fails, opening the grade retries it. After a restart, Darkroom checks completed jobs for missing current JPEGs.

**Live** appears when Codex first calls `dt_preview` on the photo. Each ordinary preview triggers a fresh full-size view of the working image while you follow Live. This may include changes made since the tool call. Special views such as masks and zoomed details show the exact tool image at its requested size. Comparison pauses for these views and resumes at your split position on the next normal photo. Select Base or a saved grade to pause following, then select **Live** to catch up. These temporary views stay out of your saved grades.

Open **Activity** in the top right to follow the latest Codex run for the photo. The panel shows elapsed time, recent tool calls and Codex updates, plus model and reasoning settings when available. **View all** expands earlier steps or messages. The short list groups repeated actions. The panel follows the run as you compare grades. Closing it keeps the edit running and remembers your preference separately for desktop and narrow screens.

Base is darktable’s initial rendering. Saved grades are virtual copies with full editing history, all referencing the same uploaded file. Browsing leaves the working photo untouched. Editing from a different version restores it to the working photo first. **Undo** and **Redo** step through individual darktable edits. **Current** shows unsaved history changes or an interrupted edit. On first launch after upgrading, Darkroom recovers earlier grades from completed Codex turns where the edit history is still available.

Use the speaker button or account menu to mute sounds on this device. The interface uses shadcn/ui with Bencho’s tab bar, upload dropzone, image shimmer, thinking loader, agent run, reply versions, fold dropdown and chat input adapted to the real library. Bencho sound cues run in Web Audio after user interaction. Fonts and UI assets are bundled with the application.

### Share a portfolio

Open **Portfolios → New portfolio**. Give it a title and check the URL path before the first save. For example, **Air** suggests `/air`. The path stays fixed so existing links keep working. Select **Add photos** to choose photos in order. The version menu pins a particular grade or Base. Use the arrows to reorder or × to remove a selection. A new grade never replaces an existing selection automatically.

You can also right-click a thumbnail or open **Export → Add to portfolio** from a saved version. Choose a portfolio and save your changes. **Save draft** keeps the page private and enables **Preview**. **Publish** makes the selected full-resolution JPEGs accessible to anyone who visits the URL. Use **Copy link** to share. Hosted links need the Access and tunnel configuration below.

Choose **Update page** to apply changes to a published page. **Unpublish** returns it to a private draft. Removing a photo or unpublishing revokes the corresponding public image links. Previously downloaded copies stay with their recipients. Deleting a portfolio leaves the library intact.

The public index and slideshow use the same full-size, metadata-free JPEG as Export, with lazy loading further down the page. Click a photo for the slideshow. Use the arrow keys or swipe, and press Escape to return to the index. The catalog keeps the manifest and hard links to published images in `web/portfolios`. Back up that directory with the catalog even when excluding the disposable cache.

### Reopen an editable export

Extract the ZIP into its own folder and keep the files together, for example `photo.CR3`, `photo.CR3.xmp` and, if present, `photo.CR3.dtdata`. The XMP uses the [pinned darktable engine](../README.md#install-and-remove). With that version of `dt` installed, load the sidecar into a new virtual copy.

```sh
dt open "$PWD/photo.CR3"
dt xmp_import path="$PWD/photo.CR3.xmp"
```

Other RAW processors and older darktable versions may interpret the settings differently or ignore them. External assets such as custom LUTs and profiles are separate. Choose JPEG when you need the finished appearance to travel with the file.

## Run on a local computer

Start from a clean clone using the [quick start](../README.md#start-darkroom). Run Docker locally with Linux containers and a recent Compose plugin supporting `--wait`. Use Docker Engine 28 or newer for [loopback isolation](https://docs.docker.com/engine/network/port-publishing/). The first build downloads dependencies and compiles darktable. Allocate more memory or lower parallelism with `docker compose build --build-arg DT_JOBS=2` if the compiler runs out of memory.

```sh
docker compose up -d --build --wait
docker compose ps
curl -fsS http://127.0.0.1:8787/healthz
```

Expect `ok`. Visit [Darkroom](http://127.0.0.1:8787/). Use **Sign in with ChatGPT** and enter the one-time code only on OpenAI’s verification page. Use your own account with Codex access. Enable [device code login](https://learn.chatgpt.com/docs/auth#login-on-headless-devices) in your security settings or workspace permissions if needed. Keep codes, auth files and logs private. If the editor is unavailable, check `docker compose ps` and inspect `docker compose logs --tail 40 editor` locally. Never paste unreviewed logs into an issue.

No configuration file is required. If port 8787 is busy, copy [the example](../.env.example) to `.env`, set `DT_PORT=8888` and rerun the startup command. The default project is `dt-local`. To start another installation on the same machine, choose a separate `COMPOSE_PROJECT_NAME` and port first. Use the same settings on subsequent starts. A changed project name selects different volumes.

On a rootless Docker host, Codex may warn about Linux user namespaces when probing its [command sandbox](https://learn.chatgpt.com/docs/sandboxing). Darkroom disables shell tools and edits through the separate darktable MCP process. Keep the container restrictions enabled. Use the synthetic container test below to verify that imports and editing work on your host.

### Stop, update or remove

- Run `docker compose down` to stop and remove containers. Return with `docker compose up -d --wait`. Volumes survive.
- Back up the volumes before an update. In a clean checkout use `git pull --ff-only`, then rerun `docker compose up -d --build --wait`.
- To remove saved credentials, let jobs finish and sign out from the account menu. Signing out preserves the local library and thread history.
- To erase **all** local uploads, grades, catalog data and the saved login for this project, confirm the project with `docker compose ps`, back up anything you need, then use `docker compose down --volumes`. This is irreversible. Installed CLI workspaces are separate.

### Optional public references

The default editor has no browser service and disables web search. To opt in, use the override for trusted briefs when you want the model to look up public visual references.

```sh
docker compose -f compose.yaml -f compose.references.yaml up -d --build --wait
```

This enables live search and a separate [Playwright MCP](https://github.com/microsoft/playwright-mcp) container with an isolated browser profile and no shared volumes or host ports. Reference queries can disclose parts of your brief to external services. Avoid personal or confidential references. To turn it off, run `docker compose -f compose.yaml -f compose.references.yaml down` and restart with the default command. The same volumes are used.

## Run on a personal server

The public hostname leads to [Cloudflare Access for a self-hosted app](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/self-hosted-public-app/), then a Cloudflare Tunnel, then the loopback-only Go gateway. Only the gateway is published on the server. The editor, catalog and Codex home stay private. The library and editor are owner-only. Published portfolios can be shared using the path configuration below. Use a dedicated checkout and project name. Keep the local editor port closed.

- Create a self-hosted Access application for the entire hostname. Choose the email PIN identity provider, enable the binding cookie and HTTP-only cookie, and use one Allow policy containing exactly your email. Keep this rule in place before enabling DNS. Use a 24-hour session or your preferred duration.
- In the server checkout, create a private `.env` file with mode `0600`. These placeholders illustrate a Linux deployment. Use the audience from that specific Access application and the team domain without a scheme. The first two variables make ordinary `docker compose` commands select the server configuration. Keep this file out of version control.

```dotenv
COMPOSE_PROJECT_NAME=darkroom
COMPOSE_FILE=compose.yaml:compose.server.yaml
DARKROOM_OWNER=owner@example.org
DARKROOM_HOST=photos.example.org
ACCESS_TEAM=your-team.cloudflareaccess.com
ACCESS_AUD=your-application-audience
DARKROOM_PORT=18787
```

- Use a current Docker Compose plugin with support for the `!reset` override. Check `docker compose config --services` includes `gateway`. Use a dedicated Codex sign-in on the server. The [Compose merge reference](https://docs.docker.com/reference/compose-file/merge/) explains how the override removes the editor port.

```sh
docker compose build
docker compose run --rm --no-deps editor codex login --device-auth
docker compose up -d --wait
docker compose ps
docker compose exec editor codex login status
```

- Before publishing, check that only the gateway has a host mapping, on `127.0.0.1:18787`. A direct request to `/api/photos` with the public Host and no Access token must return HTTP 403. Route this hostname in your existing tunnel to `http://127.0.0.1:18787`. Enable [Protect with Access](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/configure-tunnels/origin-parameters/#access-settings) using the same team name and audience. Place the rule before the catch-all and preserve other hostnames. Point a proxied CNAME at the tunnel’s `<tunnel-id>.cfargotunnel.com` target.
- In a signed-out browser the public site must prompt for the owner’s email PIN. Verify the Library opens after sign-in. The account menu signs out of [Cloudflare Access](https://developers.cloudflare.com/cloudflare-one/access-controls/access-settings/session-management/), which can also end sessions for other apps on the same Access team. This leaves the grading worker signed in.

The gateway [verifies the signed application token](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/authorization-cookie/validating-json/) against the team’s public signing keys, issuer, expiry, application audience, subject and single owner email. It requires the public HTTPS origin for writes, restricts private routes to the owner, and removes credentials and cookies before proxying. There is no signup or public Codex login, shell, RPC or direct turn endpoint.

### Enable public portfolios on the editor hostname

First deploy both the gateway and the editor with hostname-wide protection intact. Verify the gateway rejects anonymous requests to `/app`, `/api/session`, `/api/photos` and `/api/portfolios`. Keep the private port and volumes inaccessible. If you only need private galleries, leave hostname-wide Access in place.

For public sharing, configure the same self-hosted Access application to protect [specific paths](https://developers.cloudflare.com/cloudflare-one/access-controls/policies/app-paths/) on the host. Use `/app`, `/api`, `/assets` and `/aperture.svg` with the same owner policy and audience, and a session cookie scoped to the hostname. Keep tunnel JWT validation on those paths. Route the root, single-segment gallery paths and their `/{slug}/images/{key}.jpg` paths to the same gateway without a tunnel login challenge. Put private paths first. Preserve unrelated hostnames and the fallback rule.

The root redirects to `/app` for sign-in. Public GET and HEAD requests can only resolve a published manifest or one of its JPEGs. Missing pages and unpublished drafts return 404. Check those routes and the private sign-in boundary from a signed-out browser before sharing. To roll back, restore hostname-wide Access and tunnel validation first.

### Worker and storage

The private worker uses [non-interactive Codex](https://learn.chatgpt.com/docs/non-interactive-mode) with the CLI’s saved ChatGPT account and resumes each photo’s thread. `codex app-server --stdio` supplies private MCP control for darktable. [App-server authentication](https://learn.chatgpt.com/docs/app-server#auth-endpoints) is restricted to local or open-source applications. The server disables all interactive Codex authentication endpoints.

If the worker needs a fresh login, wait for current work to settle, SSH to the server and run `docker compose exec editor codex login --device-auth` in the checkout. Complete the OpenAI prompt privately, confirm `docker compose exec editor codex login status`, restart the editor with `docker compose restart editor`, then retry affected photos. Do not copy or share an existing auth file.

[Codex configuration](../container/config.toml) selects a read-only command sandbox, disables shell and local image tools and defaults to no web search. The web service creates a private control thread for imports, previews, snapshots and exports. Each grading thread instead starts `dt mcp --grade IMAGE_ID` with a limited editing directory for its assigned photo. Model turns cannot use that server to open another file, export, enumerate the catalog or query image metadata. The ordinary `dt mcp` command remains a full-access local editing tool for trusted clients.

These controls reduce exposure within a single-user installation. The non-root editor process still has access to the catalog, uploads and saved login, and needs network access for Codex. Compose drops Linux capabilities and mounts named volumes. No Docker socket or host folder is required. Never offer this installation as a shared or commercial grading service.

The worker requests maximum reasoning effort. The original stays in the source volume. The preview, style and tool results enter model context and may reveal details of the photo. Model availability, processing time, limits and results depend on the account. Use the browser’s **Activity** panel to follow the latest turn.

The `photos` volume holds sources and scratch files. `catalog` holds darktable data, previews, saved photo records, job state and the latest activity. `codex` contains credentials and thread history. All three survive ordinary Compose restarts. For a consistent backup stop the editor first, back up the volumes together to protected storage, then start the service again. **Do not use `docker compose down -v` on an installation you want to keep.** The `-v` option deletes the volumes. No cross-machine replication or off-host backup is enabled by default.

## Connect a frontend

The [JavaScript client](../cmd/dt-web/static/client.js) uses browser APIs. In local mode you can import it from the editor. For a separate frontend allow only the exact local origin with `DT_FRONTEND_ORIGIN=http://localhost:5173 docker compose up -d --build --wait`. The hosted UI bundles the code and uses same-origin requests.

```js
import { darkroom } from 'http://127.0.0.1:8787/client.js'

const api = darkroom('http://127.0.0.1:8787')
const { id } = await api.importPhoto(file, style) // File plus optional string
// Upload is committed. The server owns the remaining work.
const photo = await api.photo(id)
if (photo.job.status === 'running') {
  for await (const event of api.watch(id, photo.job.id)) {
    if (event.type === 'preview') display(event.image)
  }
}
const unseen = (await api.photos()).filter(p => p.job?.unseen)
```

Use `api.photos()` to discover new job states and refresh after the stream ends. A viewer can disconnect at any time. `api.watch` takes an optional third argument `{ signal }` for disconnecting only that viewer. Stop the job with `api.cancel(id, job.id)`. Mark the result seen with `api.seen(id, job.id)` only after showing the matching grade. Old job IDs cannot clear a newer result.

Use the **array index** in `(await api.photo(id)).grades` for selection. Index 0 is Base. Index 1 is Grade 1. Pass `{ grade: 0 }` to `api.preview` for the original, and `{ grade: n }` for the selected grade. Both blobs can be displayed at the same dimensions and clipped locally as you drag. Use `api.exportJPEG(id, n)` for a full-size JPEG or `api.exportOriginal(id, n)` for the editable ZIP. Continue from a specific version with `api.queue(id, 'less grain', n)`. Omitting the grade uses the live working image.

For the local device sign-in flow, call `api.account()`. When signed out, call `api.login()` on a user action, show the returned `userCode` and link to `verificationUrl`. Poll `api.account()` every two seconds while `pending` and check `account` or `error`. Keep the code private.

### Library HTTP API

All paths in the table start at `/api`. Success responses use JSON unless indicated. Errors normally include an `error` field. A Cloudflare session timeout may instead redirect to the login page.

| Method and path | Input or result |
| --- | --- |
| `GET /portfolios` | Owner's portfolio list, including drafts and pinned grade numbers. |
| `POST /portfolios` | Send `action` (`save`, `unpublish` or `delete`), `slug` and the saved `revision` when updating. Save accepts `title`, `published` and ordered `items` with `photoId` and `grade`. |
| `GET /portfolios/{slug}/preview` | Owner-only preview of a saved portfolio. |
| `GET /session` | In server mode, the verified owner email and `hosted: true`. Local mode returns Codex account status. |
| `POST /imports` | Send `{name, size, prompt}` with size in bytes. Returns `{id, chunkSize}`. |
| `POST /imports/{id}?offset=…` | Send raw bytes in parts up to 8 MiB. Response gives the next `offset`. Retry an uncertain response at the same offset. Only `accepted: true` confirms the photo and job are durable. Incomplete staging directories expire after 24 hours. |
| `GET /photos`, `GET /photos/{id}` | Photo metadata, `grades`, `currentGrade` and latest job. The list accepts `If-None-Match` with the last `ETag`. |
| `POST /photos/{id}/jobs` | Optional `prompt` and `grade` in a JSON object. Returns the job, or 409 if this photo is already busy. |
| `GET /photos/{id}/events?jobId=…` | SSE for an active grade, HTTP 204 otherwise. Reconnecting sends the latest activity and preview. |
| `POST /photos/{id}/cancel?jobId=…`, `POST /photos/{id}/seen?jobId=…` | Stop the matching job or acknowledge a completed result. |
| `GET /photos/{id}/run` | Latest run or `null`, with timing, model, reasoning level, tool labels and public messages. |
| `GET /photos/{id}/preview` | Full-size inline JPEG of the working image or optional `grade`. Specify `size` from 64 to 4096 for a smaller preview. Temporary `history_end` views use the preview engine, which fits within 8192 pixels when size is omitted. |
| `POST /photos/{id}/edits` | `{"action":"undo"}`, `{"action":"redo"}` or `{"action":"exposure","ev":0.5}` from −5 to 5 EV. An optional `grade` selects the source. |
| `GET /photos/{id}/export.jpg`, `GET /photos/{id}/export.zip` | Full-size JPEG or original with native history and mask data. Optional `grade`. |

Jobs progress from `importing` to `queued`, `running` and finally `completed`, `failed` or `cancelled`. Job timestamps are Unix milliseconds. `result` is the grade number when available. `unseen` is set for a newly saved grade.

When `event.type === 'preview'`, `event.image` is a JPEG Blob ready to display. Use `URL.createObjectURL(event.image)` and revoke old URLs when replacing them. A stream contains `run`, `text`, `tool`, `preview`, `ping` and `done` events. Update each item by `itemId`. In a background job a text item contains a complete message. A preview carries a sequence number, a base64 JPEG and a view such as `photo`, `zoom` or `mask`. The server keeps only the latest live frame in memory. Internal reasoning and command output stay out of the activity feed.

### Local compatibility endpoints

Local mode also offers `GET /account`, `POST /login`, `POST /login/cancel` and `POST /logout`. The original `api.upload(file)` posts a single multipart file to `POST /photos` for manual import. `api.turn(id, prompt, { grade, previews: true })` streams a foreground turn from `POST /photos/{id}/turns`. Its text events are deltas. Closing that legacy stream interrupts its turn, as does `api.interrupt(id, turnId)`. Use `api.importPhoto` and `api.queue` for work that should survive closing the page.

## Development and checks

```sh
go test -race ./...
go vet ./...
node --test tests/darkroom-client.mjs
(cd cmd/dt-web/ui && pnpm install --frozen-lockfile && pnpm build)
tests/container.sh
DT_TEST_RAW=/absolute/path/photo.CR3 tests/container.sh
```

For UI development run `pnpm dev` inside `cmd/dt-web/ui` with the loopback editor on port 8787 and `DT_FRONTEND_ORIGIN` set to the exact Vite origin. Docker builds the frontend automatically. The UI assets are embedded only in builds with the `webui` tag.

Use Go 1.25+, Node 24, pnpm 11.9.0 and Python 3. Use `make web` for a production UI build and a Go server with the `webui` build tag. Use Compose for the complete runtime, including isolated Codex configuration. The container test uses a separate temporary project and synthetic PNG by default. It verifies the private control channel, scoped grading tools, import, preview, branching, persistence across restart, undo, JPEG and ZIP exports and an XMP round trip. No account or paid model call is required.

For a release, stage only reviewed sources. Run `scripts/check-release` to inspect the index and compare the exact Docker inputs against `.dockerignore`. After intentionally changing those inputs, run `scripts/check-release --write-context`, review and stage the updated list, then rerun the check. Use a GitHub noreply author and committer. Before pushing, run `scripts/check-release --history` and `gitleaks git --redact --log-opts=HEAD .` in a clean checkout. Review the exact diff, generated UI, licence notices and proposed refs independently. Never commit catalogs, real photos, logs, account files, local deployment settings or scan reports.
