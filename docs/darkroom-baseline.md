# Baseline before the parity work

> Archived findings from the original build. For current commands, test results and limits see the [updated audit](darkroom-parity.md).

**The agent still needs darktable editing features that are only available interactively.** The biggest gaps are precise mask placement across preview sizes, editing existing mask trees, operation-specific data such as warps and file selections, native automatic adjustments, and seeing what the engine used to make a decision.

**31 of the 71 current desktop modules** have an identified gap in the agent. The 5.6.2 breakdown is 11 missing data paths, 16 missing actions and 4 missing views. The agent build adds three more current modules with a gap each. The remaining 40 inherit limitations in shared controls. Start with the [reproduced failures](#bugs-that-affect-ordinary-edits), [implementation order](#what-to-implement-first) or [complete inventory](#module-by-module-inventory).

This is a snapshot of the installed `dt` CLI and its shared `dt_call` implementation. The target is to reproduce an edit, inspect it and save or reverse it without launching the desktop. A shortcut, tab, slider, graph or mouse gesture needs an equivalent **outcome**. UI layout, keyboard bindings and window management are out of scope.

## Evidence

| Check | Result on a Canon EOS R7 Bayer CR3 |
| --- | --- |
| Processing plugins | All 93 desktop plugins are present in the agent build. The build adds contrast & texture, saturation curve, Spektrafilm and an internal demosaic scale stage. |
| Runtime inventory | 74 current, 16 deprecated, 7 hidden. Of the current 74, 71 are also in the installed desktop. Applicability depends on the photo. |
| Generic interface | 772 named settings across 97 operations. Of those, 687 belong to current modules, 77 to legacy modules and 8 to hidden stages. Arrays count once. These are storage names, including flags and reserved fields. |
| Write, save, restart, reread | 763 of 764 non-hidden names accepted their current value and returned it after restart. Framing rejected its own aspect. 87 non-hidden operations had at least one name to exercise. |
| Non-default examples | 68 out of 69 example edits changed the 640 px JPEG. For output color profile, the preview correctly stayed sRGB and the exported profile changed from sRGB to Adobe RGB (compatible). Unedited controls matched. |
| No example edit | `liquify`, `rasterfile`, `colormapping`, `lut3d` and `spektrafilm` lack a usable direct input or required data in the tested setup. Saturation curve was exercised via a preset. |
| Pickers | Tested 69 actions in 26 modules on separate copies. 62 changed the serialized parameters in the starting mode. Four custom-hue pickers and filmic RGB middle gray needed mode changes. Both Spektrafilm pickers required missing data. |
| Blending | The source declares blending on 70 operations. 67 responded to `blend_get`. RAW highlights, hot pixels and RAW denoise failed the engine's color-space check. |
| Controls coupled to other controls | 48 operations declare `gui_changed`. 21 have dedicated headless handlers. Many of the other 27 only update UI state. The lens flag below is an observed functional difference. |

A write-back test catches type/range mismatches. An example can change the image simply by enabling a module. Neither test certifies the desktop's exact pixels, every operating mode, or the effect of each field. The tests used the public CLI, which shares the action registry, validation and worker with MCP. They did not drive a second GUI or query a personal library.

The [desktop baseline](https://github.com/darktable-org/darktable/tree/20891f6c6fa7be995e5bf9dff9d1ee5062051773/src/iop) is release 5.6.2. The [agent engine](https://github.com/mmcc-xx/darktable/tree/92a234c5a612ceb69fc404d6d30629ddfd9fcadd/src/iop) is a development revision plus the [local tracing patch](../engine/mask-trace.patch). Stored parameter versions differ in `temperature`, `rasterfile`, `highlights`, `demosaic`, `overlay`, `colorin`, `channelmixerrgb`, `sigmoid` and `agx`. Treat the desktop's feature set and pixel equivalence to a particular release as separate tests. Do not point the two builds at the same library.

## Bugs that affect ordinary edits

| Finding | Reproduction and consequence | Safe behavior to require |
| --- | --- | --- |
| Coordinates depend on the last preview | On a 4660 × 6984 portrait render, a circle at (0.4, 0.6) read back 13.55 full-resolution pixels higher after a 480 px preview and 4.82 higher after a 1200 px preview. The stored RAW location was unchanged. | Use a stable full-resolution transform for `coords`, masks, tracing and fits. Test both directions at different preview sizes, with crop, mirror, orientation, perspective and lens correction. Verify location in the final render too. |
| Absolute placement can change the saved edit | After a 480 px preview, rewriting the original (0.4, 0.6) to the circle moved it **13.55 px down** when measured after restart. A separate path starting at that point moved **exactly 1 px up** after `mask_node dy=-1`. | A no-op coordinate write must preserve the original RAW point. Relative and absolute edits should agree in the same frame. |
| A saved lens edit can be ignored | Setting scale to 1.1, then 1.8, produced identical previews on the test image. Setting `has_been_set=true` at 1.8 changed the pixels. `lens.cc` uses auto defaults until that flag is set. | Make a manual lens edit set the native flag. Expose a return to automatic matching. Until then include `has_been_set=true` with manual changes on a matched lens. |
| Framing cannot restore its own default | `borders.aspect` is advertised as 1–3. The desktop also uses −1 for constant width and 0 for image aspect. Both were rejected. | Accept the two special values for this field. Keep strict validation on other fields. |
| Mask coverage is ambiguous | `sample blend_of` returns channel statistics under `in` and `out`, before blending. It provides no final alpha. The actual yellow overlay is available via `preview show_mask`. | Return the post-refinement alpha at points/boxes and a lossless mask plane on request. Keep pre-blend signals separate. |
| A successful mask change can do nothing | `mask_set` accepted `shape.name` and `shape.active` while leaving both unchanged. A child found by `mask_list` could be moved, but `mask_remove` rejected its ID. | Validate nested keys, address a membership by parent and child and return the updated node. Check readback and undo. |

The coordinate issue is consistent with the [orientation transform](https://github.com/mmcc-xx/darktable/blob/92a234c5a612ceb69fc404d6d30629ddfd9fcadd/src/iop/flip.c#L214-L233) reading the previous processed scale. Rendering alone changed the coordinate mapping. An absolute write through that mapping changed the saved RAW point. For precision work today, keep native positions with `space=raw`, prefer relative `dx` and `dy` for existing nodes and check the final result at 100%. The one-pixel result applies to the tested orientation and geometry.

## What has to be shared by all modules

### Masks, blending and retouch

| Available through the agent | Still required |
| --- | --- |
| Image, uncropped and RAW point transforms. Circles, ellipses, gradients, paths and brush strokes. `mask_node` adjusts a node, its Bézier handles, asymmetric borders, hardness and density. Replacing `points` can insert or delete nodes. | Stable mapping across zoom/size changes. Convert angles, radii, widths and source anchors as well as points. Allow unclipped off-frame geometry where the native editor permits it. Give agents shape bounds and a way to transform a whole selection, including its feather. |
| Nested groups at creation, shared forms, shape edits, opacity and inversion. Union, intersection, difference, exclusion, screen, product and sum are accepted by this build. | Address existing nested memberships. Move, reorder, regroup, ungroup, detach, unlink a copy, rename, disable, invert a group's result, change operators, manage unused shapes and apply group layouts. Distinguish a shared shape from one use of it. |
| Global blend mode, direction, opacity, parameter, feathering/guide, blur, contrast, brightness, details, combination, parametric input/output intervals, inversion, boosts and an earlier raster source. Opacity, blur and a restrictive parametric range all changed test renders. | RAW blending where supported, switchable blend color space, mask lock, per-group and per-member refinement, independent raster/parametric/object elements inside one tree, channel previews, sample-to-range and final mask measurements. A module-level raster source replaces other mask modes in this API. |
| External black-and-white PNG tracing produces editable contours, including holes. | Import a soft mask with continuous values, preserve its depth, resolution and alignment, select a stored entry, export it and round-trip it. A thresholded path cannot retain hair, haze or translucent edges exactly. |
| Retouch supports circles, ellipses, paths and brushes with clone/heal or blur/fill controls. `mask_set operation=retouch` also changed a spot's opacity. | Give `retouch_*` an instance, separate the shapes used for healing from the blend mask, allow precise source and destination edits in one space, inspect individual wavelet scales and preview suppressed edits. Scale moves can already be assembled per spot. |

The newer group and refinement model is described in [darktable's mask data model](https://github.com/mmcc-xx/darktable/blob/92a234c5a612ceb69fc404d6d30629ddfd9fcadd/dev-doc/masks_data_model.md). Some of those features extend beyond 5.6.2. The basic failures above apply to this installed agent.

### Editing panels and the feedback loop

| Area | What works | What the agent still needs |
| --- | --- | --- |
| Module lifecycle and order | Discover, enable, duplicate, label, move, remove and apply a preset. Order can travel with styles or history. | Native per-instance reset and reset-with-mask behavior, named order presets, valid moves, effective order, required/disabled state, incompatibilities and processing warnings. |
| History and versions | List, undo, redo, jump, render a prior step, paste selected history, create virtual copies and apply styles. | Compress/truncate, restore defaults, per-step parameter differences, snapshot capture/restore across history branches, version naming and safe cleanup of temporary variants. A saved preview or virtual copy already supports ordinary comparisons. |
| Presets and styles | Preset listing/application. Style listing, creation and application. | User preset creation, update, deletion and match/auto-apply conditions. Style update, removal and exchange. Support selective copy with explicit mask and instance policies. |
| Samples and scopes | sRGB previews, zoom, output RGB/Lab samples, boxes, clipping fractions, channel histograms, blend-channel measurements and tone equalizer EV grid. | RAW clipping and output clipping with native thresholds and modes, channel and module-specific views, picker targets and modifiers, profile-aware samples, accurate scope data and intermediate linear pixels. External tools can plot waveform, parade, vectorscope and comparisons when given the right data. |
| Color assessment | Built-in input, working and output color-space selections. | Enumerate and load profiles. Choose soft proof, proof intent, black point compensation, gamut warning and histogram profile. Return proofed renders and warnings so an agent can evaluate them. |
| Export and portability | Local files, size, quality, supported bit depths and style. Edits autosave in the private catalog. | Explicit export profile/intent, metadata policy, module-specific codec options, verified XMP/style import and export, mask sidecars and resource references. Test compatibility before relying on an previous release to read new sidecars. |
| Optional processing | The lean build uses the existing external PNG path. | The desktop also contains neural restore and AI-dependent actions. Exact native model parity needs an optional backend and assets. The installed format plugins also lack the desktop's HEIF, JPEG XL and OpenEXR. G’MIC compressed LUTs are disabled. External tools can supply assets or conversions, with exact native equivalence tested separately. |

This excludes catalog administration, tethering, screen layout, printing, maps and delivery services. Those do not change the darkroom edit. The optional OpenCV bracket-alignment feature belongs to HDR creation before development.

## What to implement first

1. **Make edits dependable.** Fix coordinate drift, set native lens state on a manual edit, handle framing sentinels and reject unused shape keys. Report per-image applicability, effective values, units, active modes and warnings through `module_get`. Preserve existing field names and use native conversions for Kelvin/tint, EV, radians, ratios and percentages. Test a tiny move before and after preview, restart, undo, redo and export.
2. **Make a local edit fully inspectable.** Add membership operations, raster import, per-element refinement and a lossless mask output. Address Retouch instances and wavelet previews. Verify a feathered selection with a hole, nested subtraction, shared and independent copies, a clone and an exact one-pixel correction.
3. **Expose missing edit data.** Extend the existing curve methods for saturation/brilliance. Add typed Liquify nodes, per-image color mapping acquisition and resource selectors for Lensfun, noise and WB profiles, ICC, LUTs, watermark and overlay. Validate paths, dimensions, asset availability and links. Preserve names and IDs across reopening.
4. **Expose native actions and measurements.** Extend picker actions with mode, channel, target and modifiers. Add native auto levels, tone equalizer boosts, harmony detection, perspective structure detection, chart solving, module diagnostics, soft proofing and clipping. Compare the chosen settings and produced pixels with the matching GUI engine on fixtures.
5. **Complete the workflow.** Surface safe native history/variant actions, presets, copies, order and portable edits. Verify export profile and metadata. Keep optional processing packs opt-in. Include legacy edits when opening old work.

For the narrower 5.6.2 target, skip the three newer processing modules and newer mask-tree extras. Keep desktop window management outside the contract. A new named setting should be discoverable through the existing CLI and MCP interface, without a new server or a separate tool for every slider.

### Which layer owns the gap

- **Already in the native worker.** `render_variants`, `history_compress` including its truncate option, whole-image `reset`, `style_delete` and `image_remove` are outside the Go action registry. The first three were exercised directly. A variant left 14 history items intact, compression reduced 14 to 12 and reset re-applied the 11 starting workflow entries on a disposable copy. Whole-image reset discards history. It is distinct from resetting one module. Restrict destructive operations to explicit targets. Native `strict=false` also accepted the framing sentinel, but exposing a general bypass would discard other checks.
- **Needs typed engine work.** [The worker](https://github.com/mmcc-xx/darktable/blob/92a234c5a612ceb69fc404d6d30629ddfd9fcadd/src/api/server.c) exposes scalars and selected numeric arrays. `module_get raw=true` adds an opaque serialized record. There is no safe general setter for arbitrary strings, array counts, pointers or structures. Keep count validation and dependency handling with each owning module. [Picker ports](https://github.com/mmcc-xx/darktable/blob/92a234c5a612ceb69fc404d6d30629ddfd9fcadd/src/api/pickers.c) and [dependent setting handlers](https://github.com/mmcc-xx/darktable/blob/92a234c5a612ceb69fc404d6d30629ddfd9fcadd/src/api/also_changed.c) already provide patterns.
- **Can stay external.** An agent can find subjects, detect candidate lines, propose LUTs, generate assets, draw charts, compare renders and manage files. The engine needs to load those inputs faithfully, convert coordinates, perform its own pipeline operations, expose the results and preserve them in history. Optional native algorithms still require a matching build and resources for exact equivalence.

### Exact gaps in generic parameter access

Comparing generated introspection against `module_get` found 46 omitted field names across 19 operations. Direct `module_set` probes returned “no field” for all 43 non-reserved names tested. This list separates the data that needs an API from fields that already have one or should stay private.

| Operation | Omitted names | What to expose |
| --- | --- | --- |
| `rasterfile` | `path`, `file`, `entry`, `entry_producer` | Attach or replace a raster, with a valid resource reference and metadata. |
| `lens` | `camera`, `lens` | Select a compatible camera/lens pair and recalculate corrections and scale. |
| `overlay` | `filename`, `dummy1`, `dummy2` | Derive the filename from a validated source ID. Leave both dummy fields private. |
| `liquify` | `nodes` | Read and write valid warp objects with stable node identity and linked segments. |
| `retouch` | `rt_forms` | Already handled by dedicated methods for the first instance. Extend them to all instances. |
| `colorin`, `colorout` | `filename` in both, `filename_work` on input | Enumerate, validate, select and read back actual profile identities. |
| `colormapping` | `source_mean`, `source_var`, `target_hist`, `target_mean`, `target_var` | Acquire and inspect matched statistics from a source and destination. |
| `satcurvergb` | `channel` | Two curve records, each with nodes, count and interpolation. |
| `lut3d` | `filepath`, `lutname`, `c_clut` | Load a LUT through its native loader. Derive the compressed payload when supported. |
| `watermark` | `filename`, `text`, `font` | Template selection and text styling. |
| `borders` | `aspect_text`, `pos_h_text`, `pos_v_text` | Derive labels from ratios and positions. The numeric aspect sentinel is the actual render blocker. |
| `rgbcurve`, `colorzones` | `curve_nodes` or `curve`, plus `curve_num_nodes` and `curve_type` on each | Already mapped to `curve_get` and `curve_set`. |
| `tonecurve`, `basecurve` | `tonecurve`, `tonecurve_nodes`, `tonecurve_type` and the three `basecurve` counterparts | Main desktop curves already covered by the curve methods. |
| `spots`, `colortransfer` | `clone_id`, `clone_algo` and `mean`, `var` respectively | Legacy spot ownership needs a typed editor. Color transfer has no active GUI editor. |
| `dither` | `random.range` | Reserved. No editing API needed. |

`clahe`, `overexposed` and `rawoverexposed` have no introspection at all, so they fall outside those counts. In color calibration the edge/surface WB code is behind a disabled `AI_ACTIVATED` macro in both sources. It is excluded from the list of required desktop actions.

## Module-by-module inventory

Each row has one primary assessment. **Data** identifies missing or rejected state, **Action** a calculation, picker option or other missing operation, **View** missing visual feedback and **Pack** a missing runtime asset. **Mapped** means no additional module-specific edit blocker surfaced in this pass. Every row still inherits the shared limitations above. **Internal** denotes plumbing.

Among the 74 current modules, 12 have data gaps, 16 have action gaps, 5 have feedback gaps, 1 needs its data pack and 40 have no additional identified blocker. The categories identify work to do. They do not measure percent parity.

**F** counts public field names. **P** counts listed picker actions. Dedicated shape, curve, blending, Retouch and geometry methods are additional. Use `dt get OPERATION` and `dt picker_list operation=OPERATION` to retrieve live details. `+` marks operations absent from the installed 5.6.2 build. The [processing module manual](https://docs.darktable.org/usermanual/development/en/module-reference/processing-modules/) gives the desktop terminology.

### Sensor, detail and optics

| Module | Operation | F | P | Finding | Scope and remaining work |
| --- | --- | ---: | ---: | --- | --- |
| raw black/white point | `rawprepare` | 7 | 0 | Mapped | Sensor crop, four black levels, white point and flat-field mode. Gate gain maps and crop by sensor. |
| white balance | `temperature` | 6 | 1 | Action | RGB/fourth-channel coefficients, integer preset, late correction and area neutralization work. Need Kelvin/tint conversion in both directions, named camera settings and fine tuning with matching coefficients. |
| external raster masks | `rasterfile` | 6 | 0 | Data | Mode and entry metadata only. No file selection, sidecar import, continuous pixels or entry reference. Trace is a binary vector alternative. |
| highlight reconstruction | `highlights` | 10 | 0 | Action | Reconstruction controls work. Need clipped, combined, candidate and strength diagnostics, no-clipping auto-disable and RAW blending. |
| raw chromatic aberrations | `cacorrect` | 2 | 0 | Mapped | Iterations and color-shift protection. |
| hot pixels | `hotpixels` | 4 | 0 | Action | Threshold, strength, permissive and marking flag. Need RAW blending and fixed-pixel count. Marking is suppressed in export pipes. |
| raw denoise | `rawdenoise` | 3 | 0 | Action | Threshold and per-channel wavelet x/y arrays. Missing RAW blending. |
| demosaic | `demosaic` | 15 | 0 | View | Methods, refinement, sharpening, moiré, gain map and capture tuning are present. Need dual-method and sharpening overlays plus sensor-specific choices. |
| denoise (profiled) | `denoiseprofile` | 18 | 0 | Action | Modes, coefficients, wavelet x/y arrays and automatic estimation. Need camera/ISO profile enumeration, interpolation result, named selection and variance readout. |
| surface blur | `bilateral` | 5 | 0 | Mapped | Surface blur radius and per-channel controls. Reserved fields do not represent UI controls. |
| scale pixels | `scalepixels` | 1 | 0 | Mapped | Pixel aspect ratio. |
| lens correction | `lens` | 24 | 0 | Data | Method, corrections and geometry fields. Missing camera/lens lookup and override, autoscale, matching/status, upgrade action and vignette view. Manual settings can be ignored until flagged. |
| chromatic aberrations | `cacorrectrgb` | 5 | 0 | Mapped | Guidance channel, radius, strength, correction mode and refinement. |
| haze removal | `hazeremoval` | 4 | 0 | Mapped | Strength, distance and adaptive behavior. |

### Geometry, layers and local edits

| Module | Operation | F | P | Finding | Scope and remaining work |
| --- | --- | ---: | ---: | --- | --- |
| rotate and perspective | `ashift` | 17 | 0 | Action | Manual correction, auto-crop and fit from supplied lines or quad. Need native structure detection, options, line selection/inliers and refitting from detections. |
| orientation | `flip` | 1 | 0 | Mapped | Right-angle rotation and mirrors via `geometry_set`. See the coordinate consistency issue below. |
| enlarge canvas | `enlargecanvas` | 5 | 0 | Mapped | Four margins and canvas color. |
| composite | `overlay` | 11 | 0 | Data | An imported image ID and placement controls are available. Missing source filename and the drag-and-drop path that checks for cycles, records dependencies and supports relinking. |
| liquify | `liquify` | 0 | 0 | Data | No named fields. Need native point, line and Bézier paths, editable centers, cusp/smooth/symmetric/auto handles, linear/grow/shrink modes, strength vectors, radius, falloff, insert, delete and move. |
| retouch | `retouch` | 11 | 1 | Data | Clone, heal, blur, fill, shape, source and wavelet settings work on instance 0. Need other instances, source coordinates in visible space, scale isolation/levels, suppress and scale-copy actions. |
| exposure | `exposure` | 7 | 1 | Action | Manual and deflicker controls plus correction picker. Need a per-call target lightness, measure mode and the computed deflicker/effective EV. |
| tone equalizer | `toneequal` | 18 | 0 | Action | Nine bands and EV grid/point via `toneequal_mask`. Need both auto boosts, native interpolation around a picked tone, solver warnings and the smoothing conversion. |
| crop | `crop` | 6 | 0 | Mapped | Box, aspect and unconstrained frame preview via geometry actions. Numeric corners suffice for guides. |
| graduated density | `graduatednd` | 6 | 1 | Mapped | The line is rotation plus offset. Density, hardness, hue and saturation are editable. Endpoint conversion would help placement. |

### Color management, texture and effects

| Module | Operation | F | P | Finding | Scope and remaining work |
| --- | --- | ---: | ---: | --- | --- |
| unbreak input profile | `profile_gamma` | 7 | 4 | Mapped | Linear/gamma and logarithmic settings plus auto, gray, dynamic range and black sampling. |
| input color profile | `colorin` | 6 | 0 | Data | Input and working types, intent and gamut controls exist. Need both ICC filenames and compatible profile lists, including camera-specific choices. |
| color calibration | `channelmixerrgb` | 24 | 1 | Action | Mixing, adaptation, illuminant, checker box and spot correction. Need explicit spot target and measure mode, chart type, margins, optimizer, extraction, validation, ΔE and apply. |
| contrast & texture + | `contrastntexture` | 8 | 0 | View | Detail gains and suppression controls work. Need coarse, medium and fine detail preview masks. |
| diffuse or sharpen | `diffuse` | 15 | 0 | Mapped | Iterations, scales, signed speeds, directional controls, regularization and thresholds. |
| censorize | `censorize` | 4 | 0 | Mapped | Both blur radii, pixelation and noise. |
| negadoctor | `negadoctor` | 10 | 7 | Mapped | Film stock, Dmin/Dmax, offset, print, WB vectors and seven pickers. Convert displayed EV to stored linear print exposure. |
| blurs | `blurs` | 9 | 0 | Mapped | Lens, motion and Gaussian controls. Kernel illustration can be derived. |
| rgb primaries | `primaries` | 8 | 0 | Mapped | Primary hue and purity plus tint controls. |
| astrophoto denoise | `nlmeans` | 4 | 0 | Mapped | Search radius, strength, luminance and chroma. |
| color look up table | `colorchecker` | 7 | 0 | View | Patch count and source/target Lab arrays work. Need the nearest-patch picker and target LCh adjustment helpers. Distinct from profiling a chart. |
| defringe | `defringe` | 3 | 0 | Mapped | Radius, threshold and operating mode. |
| contrast equalizer | `atrous` | 4 | 0 | Mapped | Contrast equalizer curves are x/y arrays, with octaves and mix. No extra curve object is required. |
| lowpass | `lowpass` | 7 | 0 | Mapped | Filter, radius, contrast, brightness, saturation and unbounded output. |
| highpass | `highpass` | 2 | 0 | Mapped | Sharpness and contrast boost. |
| sharpen | `sharpen` | 3 | 0 | Mapped | Radius, amount and threshold. |
| color mapping | `colormapping` | 7 | 0 | Data | Cluster count, equalization and dominance exist. Need source and target acquisition from two images, fitted statistics, histogram and transfer. Setting the flag alone cannot run the GUI acquisition. |

### Grading and tone

| Module | Operation | F | P | Finding | Scope and remaining work |
| --- | --- | ---: | ---: | --- | --- |
| color harmonizer | `colorharmonizer` | 9 | 5 | Action | Rules, hue nodes and five pickers. Need native harmony detection and vectorscope harmony import/sync. Custom hue pickers require the custom rule and enough nodes. |
| color balance | `colorbalance` | 8 | 9 | Mapped | Lift/gamma/gain vectors, mode and nine picker/optimizer controls. GUI hue/saturation views use alternate representations of the vectors. |
| color equalizer | `colorequal` | 32 | 1 | Action | Eight-sector hue, saturation and brightness settings plus white picker. Need the on-image hue sampler, weighted local adjustments and diagnostic views. |
| color balance rgb | `colorbalancergb` | 33 | 6 | Action | Four tonal regions, global grading and six pickers. Need same-hue modifier in addition to opposing hue, and shadows/midtones/highlights mask displays. |
| saturation curve + | `satcurvergb` | 7 | 0 | Data | Five built-in presets and formula/filter fields. Missing both editable saturation and brilliance node lists, interpolation types, sampler and saturation mask. |
| rgb curve | `rgbcurve` | 3 | 1 | Action | R/G/B nodes and interpolation work. Picker creates a flat curve on R. Need channel choice, positive/negative modifiers and input/output color markers. |
| rgb levels | `rgblevels` | 3 | 3 | Action | Linked or separate levels arrays and black/gray/white pickers. Need full-frame and region auto levels plus explicit picker channel. Headless defaults to the first channel. |
| base curve | `basecurve` | 4 | 0 | Mapped | Main spline and type via `curve_set`, fusion, bias, stops and color preservation. |
| sigmoid | `sigmoid` | 15 | 0 | Mapped | Contrast, skew, color handling, targets, hue and primaries. Check output-dependent white against the active display/output profile. |
| AgX | `agx` | 38 | 5 | Action | Exposure range, look, pivot, primaries, auto gamma and five pickers. Need read-exposure action, primaries transfer helpers and curve fallback warnings. |
| filmic rgb | `filmicrgb` | 29 | 4 | View | Manual controls and four auto pickers. Gray picker requires custom gray. Missing reconstruction mask display and curve diagnostics. |
| spektrafilm + | `spektrafilm` | 74 | 2 | Pack | 74 fields include opaque pack, film, paper and LUT hashes. Need local pack discovery/verification, named selections and section defaults. Both simulation pickers failed without data. |
| LUT 3D | `lut3d` | 3 | 0 | Data | Color space and interpolation are settable. No .cube, .3dl or Hald PNG selection, lookup or file identity. Compressed LUT support also requires G’MIC. |
| tone curve | `tonecurve` | 4 | 0 | View | L/a/b nodes, modes and interpolation work. Missing sampled input and output markers. The GUI picker here is informational. |
| shadows and highlights | `shadhi` | 12 | 0 | Mapped | Shadows, highlights, white point, compression, radius, color and algorithm. |
| local contrast | `bilat` | 5 | 0 | Mapped | Bilateral and local Laplacian modes, scales, detail and midtone. |
| color correction | `colorcorrection` | 5 | 0 | Mapped | Both endpoints and saturation represent the two-dimensional color grid. |
| color contrast | `colorcontrast` | 5 | 0 | Mapped | Lab a/b steepness and offsets, plus unbounded mode. |
| velvia | `velvia` | 2 | 0 | Mapped | Strength and bias. |
| color zones | `colorzones` | 4 | 1 | Action | All three curves and interpolation work. Need explicit picker tab and modifier, show-color, selected-area feedback and weighted curve editing. Direct point editing remains available. |

### Finish and output

| Module | Operation | F | P | Finding | Scope and remaining work |
| --- | --- | ---: | ---: | --- | --- |
| bloom | `bloom` | 3 | 0 | Mapped | Size, threshold and strength. |
| colorize | `colorize` | 5 | 1 | Mapped | Hue, saturation, source mix, lightness and color picker. |
| lowlight vision | `lowlight` | 3 | 0 | Mapped | Blue shift and transition curve arrays. |
| monochrome | `monochrome` | 4 | 1 | Mapped | Filter center, size, highlights and sampled filter. |
| grain | `grain` | 4 | 0 | Mapped | Channel, scale, strength and midtone bias. |
| soften | `soften` | 4 | 0 | Mapped | Size, saturation, brightness and amount. |
| split-toning | `splittoning` | 6 | 2 | Mapped | Both hues and saturations, balance, compression and both pickers. |
| vignetting | `vignette` | 11 | 0 | Mapped | Center is `center.x` and `center.y`. Size, falloff, ratio, shape and output controls exist. |
| color reconstruction | `colorreconstruct` | 5 | 0 | Mapped | Threshold, spatial/range controls, hue and precedence. Source filename is `colorreconstruction.c`. |
| output color profile | `colorout` | 2 | 0 | Data | Built-in type and rendering intent. Need external ICC path, valid output profiles and effective export override. |
| dither or posterize | `dither` | 4 | 0 | Mapped | Dither/posterize method and damping. The omitted `random.range` is reserved and its GUI is disabled. |
| framing | `borders` | 11 | 2 | Data | Geometry, both colors and both pickers work. The setter rejects native aspect -1 (constant border) and 0 (match image). Need sentinel-aware aspect and ratio/position text synchronization. |
| watermark | `watermark` | 10 | 1 | Data | Placement, size, opacity, color and color picker. Need asset enumeration, template/image selection, font, text, variable resolution and refresh. |

### Deprecated operations

| Module | Operation | F | P | Finding | Scope and remaining work |
| --- | --- | ---: | ---: | --- | --- |
| invert | `invert` | 1 | 1 | Mapped | Film color vector and Bayer/X-Trans pick. Expected rejection on a JPEG. |
| crop and rotate | `clipping` | 21 | 0 | Mapped | Legacy crop box, angle, aspect, keystone points and application flags. Geometry actions target the modern equivalents. |
| spot removal | `spots` | 0 | 0 | Data | No named fields. No spot-to-clone indexing, algorithm or legacy creation path. Existing shapes may still be reachable through mask actions. Retouch is separate. |
| tone mapping | `tonemap` | 2 | 0 | Mapped | Legacy tone mapping contrast and size. |
| legacy equalizer | `equalizer` | 2 | 0 | Mapped | Legacy equalizer x/y arrays. |
| color transfer | `colortransfer` | 3 | 0 | Mapped | The desktop offers only a deprecation notice and disable. Old fitted mean and variance arrays have no named setter. |
| channel mixer | `channelmixer` | 4 | 0 | Mapped | Legacy per-output channel coefficients and algorithm. |
| basic adjustments | `basicadj` | 11 | 1 | Action | Manual basic controls and gray picker. Missing auto exposure for the full image or a selected region. |
| filmic | `filmic` | 15 | 4 | Action | Manual fields and four pickers. Need the legacy dependent-slider calculations, including latitude limiting on direct changes. |
| contrast brightness saturation | `colisa` | 3 | 0 | Mapped | Contrast, brightness and saturation. |
| levels | `levels` | 5 | 3 | Action | Manual levels, automatic mode, percentile controls and three pickers. Missing one-shot auto adjustment in manual mode. |
| zone system | `zonesystem` | 2 | 0 | View | Zone count and mapping array. Missing hovered-zone visualization. |
| global tonemap | `globaltonemap` | 4 | 0 | Mapped | Operator, Drago parameters and detail. |
| fill light | `relight` | 3 | 0 | View | Exposure, center and width. Missing the picker’s lightness-range display. |
| vibrance | `vibrance` | 1 | 0 | Mapped | Amount. |
| old local contrast | `clahe` | 0 | 0 | Data | No introspection. The desktop still has radius and slope. |

### Internal stages

| Module | Operation | F | P | Finding | Scope and remaining work |
| --- | --- | ---: | ---: | --- | --- |
| crop and scale input + | `demosaicscale` | 1 | 0 | Internal | Automatic crop/scale after demosaic. Dummy setting. |
| rotate pixels | `rotatepixels` | 3 | 0 | Internal | Sensor rotation for compatible images. The module has the hidden flag. |
| mask manager | `mask_manager` | 1 | 0 | Internal | History bookkeeping. Actual mask management is a shared panel. |
| scale into final size | `finalscale` | 1 | 0 | Internal | Final resampling. Edit output dimensions through export. |
| overexposed | `overexposed` | 0 | 0 | View | No introspection. Need display and output clipping overlays with thresholds, mode and colors. |
| raw overexposed | `rawoverexposed` | 0 | 0 | View | No introspection. Need sensor clipping overlay, channel mode, threshold and colors. |
| display encoding | `gamma` | 2 | 0 | Internal | Display encoding and mask/channel visualization. Display diagnostics belong to preview. |

## Reproduce or extend the audit

Run from a built source checkout with Python 3.9+ and a spare Bayer RAW. No Python packages are required. The [probe](../scripts/audit-darkroom) copies the input into a private temporary directory, uses its own `DT_HOME`, creates virgin duplicates, stops the worker and checks for source changes and adjacent sidecars. Neither the probe nor the [example edits](../tests/darkroom-edits.json) are installed.

```sh
make engine build
scripts/audit-darkroom /path/to/photo.CR3 --exercise --examples > .build/darkroom.json
```

- Omit both switches for discovery. `--exercise` adds same-value writes and restart checks, picker calls, nested masks, Retouch, coordinates, lens and blending probes. `--examples` adds the 69 representative changes. Their values were selected for the test image. Another camera may reject them or yield identical previews.
- `--bin /absolute/path/to/dt` tests an installed agent. Match its engine to the source and generated introspection under `.build`. The optional `--plugins` argument takes the desktop's processing plugin directory and `--reference` takes a Git checkout of the reference release with `src/iop` present. Neither starts the desktop.
- The JSON lists field and picker names, preset counts, failed writes, changes after reload, source files, omitted fields, callbacks, blend availability and test results. It contains no photo pixels or EXIF. `native_only` lists native storage omitted by generic introspection access. Some entries have dedicated methods, some are reserved and others carry essential state.
- Review [the public action registry](../methods.go), [CLI and MCP dispatch](../actions.go), [mask editing](../mask.go) and the actual engine revision before classifying new results. For processing operations the source is `src/iop/<operation>.c`, with `.cc` for C++ and the color reconstruction filename noted above. The runtime source paths are included in the JSON.
- To verify exact parity, use version-matched reference edits on Bayer, X-Trans, monochrome and rendered inputs, including cropped and rotated photos, profile-dependent workflows, multiple instances and shared masks. Compare operation state, mask alpha, native working-space pixels, exported pixels and history after reload. Preserve known exceptions explicitly. A check against the agent's own prior output alone cannot establish GUI equivalence.
