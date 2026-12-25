# Darkroom and dt

Grade a batch of photos in the browser or edit a photo or [video clip](#grade-a-video) through the command line and MCP. Both use the same pinned [darktable](https://www.darktable.org/) engine. The web app saves grades as editable versions. The CLI keeps a separate private catalog and imports by reference. For video, darktable builds the color transform and FFmpeg decodes and renders the movie.

## Start Darkroom

Use Git and a running Docker Desktop or Docker Engine 28+ with a current Compose plugin and Linux containers. Allow several GB of free space and internet access for the initial build. Docker builds the UI, the native engine, the CLI, the MCP server and the web service. No separate Go, Node or darktable installation is needed.

```sh
git clone https://github.com/maxaitel/darktable-agent.git
cd darktable-agent
docker compose up -d --build --wait
```

Open [Darkroom on this computer](http://127.0.0.1:8787/). Select **Sign in with ChatGPT** using your own Codex-enabled account. You may need to enable [device code login](https://learn.chatgpt.com/docs/auth#login-on-headless-devices). Usage counts against your account. The [CLI and MCP](#install-and-remove) work independently without a ChatGPT account.

1. Choose **Upload photos**. Leave **Style** empty for an automatic grade or try “warm film, soft contrast”. Select **Upload & grade** and wait for upload confirmation. You can close the tab while the queue runs.
2. Open **Library → Unseen**. Review **Live** previews, compare saved versions with **Base**, or send another edit. Three photos can grade at once by default. Follow-ups on previously graded photos start even when all batch slots are busy.
3. The Library loads small thumbnails. Darkroom prepares the full-resolution JPEG in the background as each grade finishes. Right-click a thumbnail and choose **Copy Image** to copy the full-size photo, or open it in the editor. You can also export the JPEG or download the original with editable darktable history. The original may include location and camera metadata.
4. Choose **Portfolios → New portfolio** to collect saved versions. Save a private draft or publish a full-resolution gallery at a path such as `/air`. Online sharing needs the [hosted setup](docs/container.md#run-on-a-personal-server). Local links stay on your computer.

**Privacy** · Use trusted photos and briefs on a private computer. The editor binds to loopback. Local users and processes can access the library. Grading sends previews, instructions and tool results to Codex. Live search and reference browsing are off by default. Do not forward the local port or share your login.

`docker compose down` stops the app and preserves the library and credentials in Docker volumes. See [setup, optional references, backup and removal](docs/container.md#run-on-a-local-computer), [single-owner access](docs/container.md#run-on-a-personal-server) and the [JavaScript and HTTP API](docs/container.md#connect-a-frontend).

## Install and remove

For a native CLI and MCP install on Apple Silicon macOS, install Homebrew and the Xcode command line tools first. Start here if you only need the local editor. Skip the clone and change of directory if you already have this checkout.

```sh
git clone https://github.com/maxaitel/darktable-agent.git
cd darktable-agent
make install
```

For local models, G'MIC and extra codecs, use `make install DT_FULL=1` in the last step.

The installer adds missing Homebrew dependencies, builds the engine, and starts it against a temporary catalog before replacing an earlier managed install. The first build takes a few minutes. macOS can take about a minute to load new plugins. Use `~/.local/bin/dt` or add `~/.local/bin` to PATH. Set `PREFIX="$HOME/tools"` to choose another destination. The installer refuses to replace an unrelated `dt`.

- Repeat the same install command to update. For individual options use `DT_AI=1`, `DT_GMIC=1` or `DT_CODECS=1`. Models and Spektrafilm data download separately. Use `dt models` and `dt export_formats` to check the installed build.
- `dt uninstall` removes the command and its managed runtime. `make uninstall` also works from here with the original prefix. Your photos, edits, private resources, exports and shared dependencies stay in place. `make clean` removes the source build and local development command.
- By default the workspace is `~/.local/share/dt-agent`. Set `DT_HOME` to a short, private directory for a separate project. Run `dt stop` before backing up **both `config` and `data`**, or before uninstalling from each active workspace. Cache files can be rebuilt.

## Grade a video

In Codex, attach a local movie and try “Color grade this for a funny documentary.” The same four tools handle photos and video. If you updated dt while Codex was running, reconnect the dt server or start a fresh session to load the new tools.

From the CLI, look at the frames before choosing adjustments.

```sh
dt open /path/to/clip.MP4
dt preview frames.jpg
dt video_grade warmth=8 contrast=5 highlights=-12
dt preview check.jpg compare=true
dt export graded.mov
dt export look.cube
```

- Use `time=2.5` for one frame, `times='[0,2,5]'` for several, or `original=true` for the source without input conversion. A comparison puts the source on the left and the current grade on the right. Statistics describe the preview before JPEG compression.
- `dt help video_grade` lists the controls. Values are absolute. `undo`, `redo`, `history_list` and `history_end` work across restarts. Step zero includes the input conversion. To match the next clip, open it and use `dt video_grade from=VIDEO_ID` with the first clip's ID. This copies creative settings and keeps the new camera conversion.
- Export a 10-bit ProRes 422 `.mov` for editing, H.264 `.mp4` for viewing or a 65³ `.cube` LUT for the original clip. **Use the LUT once on the source** with matching data levels. It already includes the camera conversion to SDR Rec.709 Gamma 2.4. A rendered movie already has the look baked in. Movies keep source resolution, timing, timecode when present, and all audio tracks by default. Use `audio=aac` for incompatible audio or `max_width=1920` for a smaller copy.
- Video is available through the CLI and MCP. The Darkroom web uploader still accepts photos. See [video support and verification](docs/video.md) for input profiles, scope and limitations.

## First photo edit

```sh
dt open /path/to/photo.CR3
dt preview before.jpg
dt get exposure fields=exposure,black
dt set exposure exposure=0.45EV
dt preview after.jpg
dt history_list
dt export print.tif bpp=16
dt xmp_export path=edit.xmp
```

`open` imports by reference. CLI calls use the selected image unless you give `dt --id 7 ...`. Keep the returned image ID in scripts, especially when working with several photos. Commands emit JSON on stdout. Errors go to stderr and set a nonzero exit code. Use a new filename for each output. The worker autosaves edits into the private library with automatic sidecar writing disabled. It stops after 90 idle seconds, or immediately with `dt stop`.

Use `dt help` to list actions, `dt help video`, `dt help photo` or `dt help catalog` to filter, and `dt help ACTION` for arguments. Any action accepts a JSON object, `@file.json` or `-` for stdin. Inspect the current image before choosing settings.

High-quality exports can process the full RAW before resizing. The CLI allows up to 30 minutes for exports, previews, mask and pixel renders, and model jobs. A client can impose a shorter deadline. Work in a separate `DT_HOME` for an independent queue.

```sh
dt module_list all=true
dt get toneequal
dt module_action operation=toneequal action=auto_exposure
dt picker_list operation=exposure
dt blend_get operation=exposure options=true
dt asset_list
```

`dt get MODULE[:INSTANCE]` shows fields, ranges, availability, native actions and diagnostic views. `dt set` uses absolute values. A number uses the native units. A string like `"15%"` uses the displayed scale. Use `fields=name,other` to narrow the reply. For color curves, Liquify, retouch and other structured controls see the [module directory](docs/darkroom-parity.md#module-by-module-inventory).

## Place and check a mask

Start with a full-frame preview. Add a second exposure instance so the base edit stays independent. The example assumes the returned instance is 1. Use the actual instance and shape ID from the responses.

```sh
dt module_add operation=exposure key=sky
dt set exposure:1 exposure=-0.4EV
dt mask_add operation=exposure instance=1 key=horizon \
  shape='{"type":"path","points":[[0.01,0.01],[0.99,0.01],[0.99,0.30],[0.5,0.25],[0.01,0.31]],"border":0.02,"corners":"sharp"}'
dt preview coverage.jpg mask=exposure:1
dt mask_list operation=exposure instance=1 space=pixels
dt mask_node operation=exposure instance=1 formid=123 index=3 dy=-1
dt preview edge.jpg mask=exposure:1 zoom=1 center_x=0.5 center_y=0.25 width=640 height=480
dt mask_render operation=exposure instance=1 path=coverage.png
dt undo
dt redo
```

- Positions start at the top left. The default mask space uses visible image fractions, with sizes in fractions of the shorter raw side and native angles. Use `space=pixels` for full-resolution viewport coordinates, local pixel sizes and clockwise degrees. Use `space=raw` for sensor coordinates. Retouch defaults to raw space and accepts image or pixel coordinates for both source and destination.
- Preview width and height set maximum dimensions. The reply includes actual `width` and `height`, full-resolution `full_width` and `full_height`, and `scale`. `zoom=1` shows one rendered pixel per preview pixel. `coords` converts points between spaces. With `mask_node`, indices start at zero, dx moves right and dy moves down in full-resolution pixels. Move a corner with its handles, adjust a single handle, or split or delete a node. `mask_transform` moves, rotates or scales a whole selection.
- Check the result with `mask_render` for a 16-bit plane, centroid, bounds and alpha statistics. For a specific member include its `formid`. The default fits within 1200 pixels. Supply full dimensions or zoom into an edge to check pixel placement.
- Inspect a pixel in `edge.jpg` with `dt sample space=preview points='[[320,240]]' radius=0 blend_of='{"operation":"exposure","instance":1}' width=640 height=480 zoom=1 center_x=0.5 center_y=0.25`. This returns the rendered color, native picker readings and coverage at that point. Use `space=pixels` for full-resolution addresses and `space=image` for fractions of the entire image.
- Editing a shared shape changes each use. `mask_manage mode=unlink` creates an independent copy. Use `parent` to identify one membership. `blend_set` with `values='{"masks":"off"}'` bypasses blending. Use `"on"` to restore it or `"uniform"` to detach the group.

## Bring another tool's selection

Give an external segmentation tool the JPEG from `dt preview`. Have it return a mask with exactly the same dimensions. Choose one of these for the selected layer.

```sh
dt mask_import operation=exposure instance=1 path=soft.png space=preview
dt mask_trace operation=exposure instance=1 path=outline.png space=preview threshold=0.5
```

Use `space=preview` for the current preview grid. Repeat `zoom`, `center_x`, `center_y` and `uncropped` when used. Keep geometry unchanged until you import the result. A mask from a zoomed region covers only that region. For an independently resized full-frame image, use `space=image`. For stored sensor coordinates, use `space=raw`.

- `mask_import` keeps continuous values from PNG or grayscale PFM. `mask_trace` turns a selection into editable paths, including holes. Both multiply the brightest selected color channel by PNG alpha. Use `alpha=only` for a selection encoded as transparency or `alpha=ignore` to read just the color channels.
- Preview and image imports resample coverage onto the sensor grid. This can soften a clipped edge. To reuse exactly the same stored pixels on another instance, give `mask_import` the `entry` from `raster_list` instead of a path. This also works with `mask_trace` to get editable contours. `raster_export` copies the stored pixels.
- To map a point you see in the JPEG, run `dt coords from=preview to=pixels width=640 height=480 zoom=1 center_x=0.5 center_y=0.25 points='[[320,240]]'` using the same view options. Supply the result to a mask or a retouch action with `space=pixels`.

For native prompts, install the AI option and run `dt models` to find model IDs. Use `dt models download=ID` followed by `dt models activate=ID`. See `dt help mask_ai` for inclusion and exclusion points and `dt help restore` for DNG or TIFF restoration. For film stocks, open a photo and run `dt module_action operation=spektrafilm action=download`. These downloads are optional.

## Compare, save and move edits

Each ordinary edit returns `history_start` and `history_end`. A compound edit such as rotating an already cropped photo can add several history entries. `dt undo` steps back one entry. If the edit started at 12, `dt history_end end=12` undoes the whole change. Redo survives a worker restart, including mask geometry. A new edit after undo replaces the remaining steps for that version only.

Use `history_list details=true` to see changes, `preview history_end=...` for an earlier view, or `render_variants` for temporary comparisons. `image_duplicate` makes a persistent branch. Supply `key` to name and reuse it. `images_list` and `image_info` return that name as `version_name`. Use its returned `imgid` explicitly. `history_paste mode=restore` restores a snapshot of the same original. Only use `reset` and `history_compress` when ready to discard history.

To copy a masked adjustment between photos, use the IDs and instance from the source edit. This also works before the destination's first preview.

```sh
dt history_paste from=1 imgids='[2]' modules='[{"operation":"exposure","instance":1}]' masks=copy instances=new
dt --id 2 history_list details=true
```

Use the destination's history to find the new instance. If it is 1, run `dt --id 2 mask_list operation=exposure instance=1 space=pixels` for the copied shape IDs. Both instance and shape IDs can differ between images.

Styles and presets can carry drawn shapes. They drop pixel objects from `mask_import` and `mask_ai`, which can turn a local edit into a global change. Use `omit_pixels=true` only if that loss is intentional. Check `messages` and `mask_render` when applying an existing style.

For a temporary gamut check, run `dt preview gamut.jpg proof='{"profile":"srgb","gamut":true}'`. For a print proof, use the printer's ICC path as `profile`, set `gamut` to false and choose `intent` and `bpc` (black point compensation). Proofs leave the edit and export profile unchanged.

`xmp_export` writes editable history and a matching `.dtdata` companion when needed. Keep both together. Check linked images, LUTs, profiles and other dependencies with `asset_list`. `xmp_import` loads history onto a new copy. Use the pinned worker for native files. For compatible older SDR workflows, `xmp_export target=5.6` converts supported settings and refuses incompatible edits. Rendering can differ across versions. Keep the agent library separate from older desktop installations.

The desktop is optional. `dt gui` opens the matching build on the private catalog and waits for it to close. The CLI and MCP can perform the [audited edits](docs/darkroom-parity.md) without launching it.

## MCP

For Codex, register the command with `codex mcp add dt -- "$HOME/.local/bin/dt" mcp`. Disconnect with `codex mcp remove dt`. Other clients can run the absolute path to `dt` with args `["mcp"]`. The transport is stdio. Use a trusted client with access to local files. Tool results can contain previews and metadata.

| Tool | Use |
| --- | --- |
| `dt_open` | Supply an absolute photo or video `path` and keep the returned `imgid`. |
| `dt_help` | List actions, filter by `scope` (video, photo, catalog) or pass `action` for details. |
| `dt_call` | Run an action with `imgid`, `action` and `params`. Omit the top-level ID for catalog actions. |
| `dt_preview` | Get a JPEG inline. See video frames, comparisons and previous steps, or inspect photo masks, zoom and diagnostics. |

A one-pixel adjustment through `dt_call` looks like this.

```json
{"imgid":7,"action":"mask_node","params":{"operation":"exposure","instance":1,"formid":123,"index":3,"dy":-1}}
```

The CLI and MCP share a worker and catalog by default. MCP calls leave the CLI selection alone.

## Development and verification

Run `make engine build` and use `./dt` for source work. `DT_ENGINE` overrides the path to the patched darktable-api. `make test` runs Go tests. Set `DT_TEST_BIN` for the [video integration checks](docs/video.md#verification) and add `DT_TEST_RAW` for [photo verification](docs/darkroom-parity.md#reproduce-or-extend-the-audit). Both use disposable libraries.

The [pinned source](https://github.com/mmcc-xx/darktable/tree/92a234c5a612ceb69fc404d6d30629ddfd9fcadd) and [native patches](engine) use darktable's [GPL-3.0-or-later terms](engine/LICENSE). The [Go MCP SDK](https://github.com/modelcontextprotocol/go-sdk) handles the protocol.

See the [source and dependency notices](THIRD-PARTY.md) and [release checks](docs/container.md#development-and-checks).
