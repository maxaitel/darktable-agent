# Source and third-party notices

This repository publishes source, native patches and build instructions. It does not distribute a compiled darktable, container image, Codex binary, model weights, calibration database or sample photographs. This inventory describes the terms of the respective components. It grants no blanket licence over other code.

## Native worker

The [pinned fork](https://github.com/mmcc-xx/darktable/tree/92a234c5a612ceb69fc404d6d30629ddfd9fcadd) of [darktable](https://www.darktable.org/about/) and the changes under [engine](engine) use [GPL-3.0-or-later](engine/LICENSE). The patches add the editing API, mask handling and private worker integration. This project is independent of darktable. The modifications and dates are recorded in the Git history.

[build-engine](scripts/build-engine) fetches that revision and the exact external source commits recorded in its Git tree. Use `git -C .build/source submodule status -- src/external` to inspect them. These include RawSpeed (LGPL-2.1), LibRaw (LGPL-2.1 or CDDL and embedded notices), libxcf (MIT), whereami (MIT option) and OpenCL headers (Apache-2.0). Other enabled libraries and codecs depend on the platform and build flags. The macOS installer can reuse local Lensfun calibration data. Set `DT_LENSFUN_DIR=system` to use the package manager's copy.

The installer and Docker build retain the engine licence and dependency notices in the private runtime's `licenses/` directory. The matching source trees remain in `.build/source` on native builds. Before redistributing a binary or image, review every included library, asset and codec, preserve required notices and provide corresponding source, changes and build scripts under the applicable licences. Publishing this repository alone is not a binary redistribution procedure.

## Clients and services

- [Go](https://go.dev/LICENSE), the [MCP SDK](https://github.com/modelcontextprotocol/go-sdk), [go-oidc](https://github.com/coreos/go-oidc) and other Go modules come from [go.mod](go.mod) and [go.sum](go.sum). The build copies the linked modules' licence and notice files. The gateway stores them in `/usr/share/doc/dt-gate`.
- The web UI includes [adapted components and sound cues](UI-NOTICES.md). [Geist](https://github.com/vercel/geist-font) is distributed under the SIL Open Font License 1.1. Lucide includes ISC and MIT notices. The [locked frontend](cmd/dt-web/ui/pnpm-lock.yaml) supplies these and the other packages. The built app includes their notices at `/assets/third-party-notices.txt`.
- Docker installs [Codex CLI](https://github.com/openai/codex) (Apache-2.0) from npm. The optional reference service pulls [Playwright MCP](https://github.com/microsoft/playwright-mcp) separately. Neither grants access to a model or account. Debian package notices are under `/usr/share/doc` in the corresponding image.
