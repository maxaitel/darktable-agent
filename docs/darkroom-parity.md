# Darkroom editing coverage

The [original audit](darkroom-baseline.md) identified missing controls on 31 desktop modules, three additional modules, legacy edits and shared darkroom panels. The commands below cover the audited editing outcomes. A complete edit can stay in the CLI or MCP, including inspection, corrections, history, soft proofing and export.

The reference desktop is [darktable 5.6.2](https://github.com/darktable-org/darktable/tree/20891f6c6fa7be995e5bf9dff9d1ee5062051773/src/iop). The worker uses a [pinned 5.7 development revision](https://github.com/mmcc-xx/darktable/tree/92a234c5a612ceb69fc404d6d30629ddfd9fcadd/src/iop) with [tracing](../engine/mask-trace.patch) and [editing](../engine/editing.patch) patches and [native adapters](../engine/agent). It contains all 93 desktop processing plugins. The four additions are contrast and texture, saturation curve, Spektrafilm and an internal post-demosaic stage.

**Version matters.** For the reference renders we also built the pinned engine from a clean checkout with the agent API disabled and no local patches. The [5.6.2 comparison](#older-desktop-comparison) uses the older application's command-line renderer. A single tested edit per operation cannot certify every combination of input, parameters, assets and hardware.

## Results

| Check | Observed on a copy of a Canon EOS R7 CR3 |
| --- | --- |
| Inventory | 74 current modules, 16 deprecated modules and 7 internal stages. All 70 modules that declare blending accepted an opacity change and produced measured coverage. The test draws on 68 and uses an earlier raster on Retouch and Spot Removal. |
| Direct settings | Of 789 names, 766 were writable on this RAW. Each accepted its current value. In a second test we changed each of the 766 settings on its own copy and read back the changed value after restart. Arrays count once. This verifies storage, including some dormant parameters, without assuming every field changes pixels on its own. |
| Other 23 names | Eight internal fields, 12 derived fields, one alias and two sensor-specific gain map settings. Both sensor settings were exercised on DNGs with the necessary data. |
| Structured settings | All 31 other introspected records have an explicit handling path or a documented reason to stay internal. The strict audit rejects unknown records. |
| Native pickers | 76 controls exercised on 30 modules. The audit sets documented prerequisites, including the custom harmony rule and the spectral data pack. |
| Diagnostic views | 43 views across 17 operations. Ordinary previews and history were unchanged after using each operation's diagnostic views, including the wavelet, channel and clipping overlays. |
| Color calibration | Generated a 24-patch sRGB chart from the supplied Lab references. Ran the native optimizers, applied a profile and measured a mean ΔE of 0.365 after restart. This is a software check with a synthetic target. |
| Independent renders | With one OpenMP thread, all 90 examples matched the clean reference pixel for pixel at a maximum edge of 640 pixels. In the final parallel run 89 matched exactly. Color Reconstruction differed by one 8-bit level in a single channel of one pixel. In earlier runs there were two such values or none. The comparison uses separate caches and explicit sidecars. Composite uses a private database copy so both images are available. |
| Color Reconstruction repeatability | Ten runs of the unmodified renderer using its normal thread count produced two slightly different outputs. Across those and ten worker runs the largest difference was one level in three channel values. With one OpenMP thread all six outputs from three pairs of renders matched pixel for pixel. |
| Slow export | With one OpenMP thread, the high-quality Blurs example at radius 60 took 314 seconds in the worker and 302 seconds in the clean renderer. The pixels matched. This case exceeded the old four-minute limit even at a 640 px output size. |
| Combined edit | All 4015 × 6193 pixels matched at 16 bits per channel after lens correction, straightening, crop, cloning, a one-pixel path edit, subtraction, blur, inverted raster reuse, color grading and framing. The reference loaded the exported XMP against the same RAW in another process. |
| Preview controls | 73 current examples and 15 legacy examples changed the preview. Output color profile changed the embedded export ICC. Turning off legacy Color Transfer restored the control image. |
| Mask precision | The original 13.55 px displacement became 0 px at the tested 480 and 1200 px previews. Writing the same location after restart moved it 0 px. Moving one pixel up measured −1 px. |
| Transformed masks | RAW tests check full-resolution alpha centroids within 0.1 px before and after one-pixel moves through rotation, mirroring, crop, straightening, perspective, lens and framing edits. |
| Exported mask layer | After a one-pixel move and restart, we decoded the exposure layer of a 16-bit TIFF and compared it to `mask_render`. At 5544 × 3381, 12 pixels differed by one 16-bit level. At 1200 × 731, one pixel differed by one level. |
| Repeated moves | With rotation, flip, crop, perspective and lens correction together, 361 points round-tripped through sensor coordinates with a maximum error below 0.002 px. After 20 pairs of opposite one-pixel moves an ellipse was within 0.002 px of the initial center. These are coordinate readbacks. The centroid tests above check rasterized coverage. |
| Concurrent edits | Six clients issued 24 one-pixel path edits, two previews and a worker stop on two versions in one workspace. The two nodes moved by exactly (+12, −12) and (−12, −12) pixels. All other corners stayed fixed. Undo, stop and redo restored the results. |
| Mask history | Restarted while a mask was undone and recovered its exact preview and coverage on the original, a virtual copy and an imported XMP. Also tested mixed masks and clone sources, adding shapes to nested groups after restart, deleting the last unused form and compressing history with live, empty or undone selections. |
| Selection round trip | Reimporting a mask from a 480 px preview placed its center within 0.11 full-resolution pixels on each axis. After mirroring, rotation, straightening, lens correction and crop, the test measured at most 0.05 px per axis across 480, 1200, 1951 and native sizes. |
| Zoomed selection | A zoomed ellipse on a cropped and rotated copy matched within 0.002 full-resolution pixels after reimport. When a different ellipse extended outside the view, its 50% bounds matched at five zoom levels. The mean coverage differed by up to 0.18 percentage points after resampling. |
| Sensor choices | Generated Bayer, X-Trans, monochrome and linear RGB DNGs exercised 36 available demosaic, highlight and exposure choices, plus rejection of unavailable choices. Bayer and linear RGB gain maps changed pixels through the applicable `rawprepare.flat_field` and `demosaic.dng_gainmap` controls. |
| Local output | All 28 advertised format and bit-depth combinations across 13 plugins produced files with the requested depth. We also checked JPEG metadata removal, ICC and chroma subsampling, and the TIFF mask page. |
| Workflows and installation | All 56 workflow tests and seven Go tests passed, including MCP. We switched a separate installation from the full build to the core build while a drawn mask was undone. Redo restored the preview and mask byte for byte. Uninstall preserved the catalog. |

## How to reach the controls

Use `dt module_list all=true` for the image's modules in processing order, including disabled ones. `dt get MODULE[:INSTANCE]` returns values, defaults, units, allowable choices, applicability, warnings, available actions and diagnostic views. `dt get exposure fields=exposure,black` narrows a large response. `dt set` takes absolute values. JSON numbers use native units. A string such as `"10%"`, `"-0.25EV"` or `"12deg"` uses the display conversion shown on that field. A response with `active_when` explains why an edit is dormant.

| Task | Agent controls |
| --- | --- |
| Operate a module | `module_set`, `module_enable`, `module_reset`, `module_add`, `module_remove`, `module_rename`, `module_move`. `order_get moves=...` checks legal destinations. `order_set` applies a built-in order or a user order preset. |
| Compute a setting | `module_action` takes an action name and an options object from `module_get`. `picker_list` provides exact controls, modifiers and targets for `picker_apply`. Use `measure=true` to sample without applying. Exposure and illuminant corrections return the resulting meter values. |
| Draw a selection | `mask_add`, `mask_list`, `mask_set`, `mask_node`, `mask_transform`. Position shapes, source points and handles in full rendered pixels. Map preview pixels directly with `coords from=preview to=pixels` and the view settings. Split and delete segments, edit width, hardness and density, scale, rotate and move groups. |
| Manage a tree | `mask_attach`, `mask_manage`, `mask_remove`, `mask_layout`, `mask_library`, `mask_forget`. Address one membership with `parent`. Unlink it before editing independently. Group operators, activity, opacity, inversion, bypass and per-member refinement use `mask_set`. |
| Blend | `blend_get options=true` lists available modes, colorspaces, limits, guides and accepted `shape_types`. `pixel_masks` identifies modules that accept a direct soft selection. `blend_set` controls blending, locking, opacity, refinement and simple parametric or raster masks. `masks=off` bypasses the saved mask, `on` restores it, and `uniform` detaches it. Use `mask_pick` for channel ranges or `mask_add` to mix multiple channel, drawn, object and raster elements. |
| Use an external selection | `mask_import` accepts soft PNG or grayscale PFM input. `raster_list` and `raster_export` address stored data. `mask_trace` converts a PNG, PFM or stored entry into editable contours. Use `space=preview` for a selection made on a fitted or zoomed preview. Optional `mask_ai` records inclusion and exclusion prompts or produces editable paths. |
| Inspect the result | `preview show_mask=...` displays coverage or one input/output channel. `sample blend_of=...` returns signal and alpha. Specify `space=preview` to address the exact pixel or rectangle in a rendered view. Match the view settings, including `uncropped=true` if used. `mask_render` returns alpha statistics, bounds and centroid, optionally writes 16-bit grayscale, and can isolate one element. |
| Measure and proof | `scope` and `pixels` give float samples, boxes, histograms and PFM for external plots. `preview` and `sample` accept `proof` for ICC, rendering intent, black point compensation and gamut warning. Use `diagnostic` for clipping and the module-specific views below. |
| Compare, branch and restore | `history_list details=true`, `history_end`, `undo`, `redo`, `render_variants`, `image_duplicate`, `version_name`, `history_paste mode=restore`. `history_compress` and `reset` require an explicit image ID. `image_remove` removes a catalog version and its private mask data. |
| Reuse edits | `preset_list`, `preset_apply`, `preset_manage` include matching and automatic application. `style_list`, `style_create`, `style_update`, `style_delete`, `style_export`, `style_import`, `style_apply`. Select history by module or instance. Append can keep, copy or omit masks and match or create instances. |
| Deliver files | `export_formats` lists the installed codecs, bit depths, mask layer and metadata support. `export` accepts format options, profile, rendering intent and metadata policy. `xmp_export` and `xmp_import` exchange editable history. `asset_list` checks linked files. |

## Module-by-module inventory

Use the operation ID in commands. The Fields column counts the names returned by `module_get`. Arrays count once and some fields are read-only or unavailable on a given input. The Pickers column counts named controls in `picker_list`. A zero can mean a module uses a structured command such as `liquify_set`. A plus marks an operation added since 5.6.2.

### Sensor, detail and optics

| Module | Operation | Fields | Pickers | Edit or inspect |
| --- | --- | ---: | ---: | --- |
| raw black/white point | `rawprepare` | 7 | 0 | Sensor crop, four black levels, white point and eligible flat-field gain maps. |
| white balance | `temperature` | 6 | 1 | Set coefficients, choose a camera preset and tuning, or convert Kelvin and tint both ways. Use the neutral-area picker or late correction. |
| external raster masks | `rasterfile` | 10 | 0 | Import or reuse a continuous mask. Inspect the entry's grid, depth and origin. Display the mask and use it in another operation. |
| highlight reconstruction | `highlights` | 10 | 0 | Select reconstruction by sensor. Inspect candidates, combined regions, strength and clipping. Test for no clipping with `auto_disable`. RAW blending is available. |
| raw chromatic aberrations | `cacorrect` | 2 | 0 | Iterations and color-shift protection for compatible mosaics. |
| hot pixels | `hotpixels` | 4 | 0 | Threshold, strength, permissive mode, RAW blending and diagnostic count or marked pixels. |
| raw denoise | `rawdenoise` | 3 | 0 | Threshold, per-channel wavelet arrays and RAW blending. |
| demosaic | `demosaic` | 15 | 0 | Filter choices by sensor, configure refinement, moiré, applicable gain maps and capture sharpening. Inspect dual, capture and sigma views. Use `capture_autotune`. |
| denoise (profiled) | `denoiseprofile` | 18 | 0 | List camera and ISO coefficients with `asset_list`, choose an interpolated, named or generic profile, and measure stabilized variance. |
| surface blur | `bilateral` | 5 | 0 | Surface blur radius and per-channel controls, including repeated exports. |
| scale pixels | `scalepixels` | 1 | 0 | Pixel aspect ratio. |
| lens correction | `lens` | 26 | 0 | Search, override matches, autoscale, upgrade embedded correction and inspect vignette. Manual settings activate automatically. Check `matched_lens` in `asset_list operation=lens` for the resolved model. The saved Lensfun query can be shorter. |
| chromatic aberrations | `cacorrectrgb` | 5 | 0 | Guidance channel, radius, strength, correction mode and refinement. |
| haze removal | `hazeremoval` | 4 | 0 | Strength, distance and adaptive behavior. |

### Geometry, layers and local edits

| Module | Operation | Fields | Pickers | Edit or inspect |
| --- | --- | ---: | ---: | --- |
| rotate and perspective | `ashift` | 17 | 0 | Enter corrections or detect structures, select lines, fit rotations, lens shifts and shear, and inspect inliers and crop. |
| orientation | `flip` | 1 | 0 | Rotate in 90-degree steps and mirror with `geometry_set`. |
| enlarge canvas | `enlargecanvas` | 5 | 0 | Four margins and canvas color. |
| composite | `overlay` | 12 | 0 | Set a source path or catalog ID, move, scale, rotate, relink and stack. Cycle detection and dependent preview refresh apply across images. |
| liquify | `liquify` | 0 | 0 | Read, replace or edit individual point, line and Bézier nodes, including handles, movement modes, radius, direction and falloff. |
| retouch | `retouch` | 11 | 1 | Add clone, heal, fill or blur corrections on any instance. Set source, destination and opacity. Transfer scales, edit levels and inspect isolated or suppressed retouch. |
| exposure | `exposure` | 7 | 1 | Set manual or deflicker controls, measure or match a spot to a lightness target and read effective EV and compensation. |
| tone equalizer | `toneequal` | 18 | 0 | Edit bands, sample the luminance grid or point, auto-set exposure and contrast, adjust around an EV and inspect interpolation and solver status. |
| crop | `crop` | 6 | 0 | Set a normalized box and aspect in the uncropped frame. Request an uncropped preview or convert coordinates. |
| graduated density | `graduatednd` | 6 | 1 | Place the gradient through two visible endpoints with the `line` action, or use rotation and offset. Adjust density, hardness, saturation and hue. |

### Color management, texture and effects

| Module | Operation | Fields | Pickers | Edit or inspect |
| --- | --- | ---: | ---: | --- |
| unbreak input profile | `profile_gamma` | 7 | 4 | Input gamma and log modes with automatic and individual exposure and gray pickers. |
| input color profile | `colorin` | 8 | 0 | List camera and working profiles, load input and working ICCs, set intent and gamut controls. |
| color calibration | `channelmixerrgb` | 24 | 1 | Mix channels, set custom hue and chroma with `illuminant`, measure or match a spot. List charts, define a quadrilateral and margin, optimize, validate ΔE and apply the fit. |
| contrast & texture + | `contrastntexture` | 8 | 0 | Edit band gains and suppression. Inspect coarse, medium, fine and lowpass components. |
| diffuse or sharpen | `diffuse` | 15 | 0 | Iterations, scales, directional speeds, anisotropy, regularization and edge controls. |
| censorize | `censorize` | 4 | 0 | Blur, pixel size and noise. |
| negadoctor | `negadoctor` | 10 | 7 | Film and print controls, base and illuminant vectors, linear gain or EV and seven native samplers. |
| blurs | `blurs` | 9 | 0 | Lens, motion and Gaussian kernels with their size and shape controls. |
| rgb primaries | `primaries` | 8 | 0 | Primary hue, purity and tint. |
| astrophoto denoise | `nlmeans` | 4 | 0 | Search and patch radius, strength, luminance and chroma. |
| color look up table | `colorchecker` | 7 | 1 | Use Lab patch arrays, locate the nearest patch and read or change a target in LCh. |
| defringe | `defringe` | 3 | 0 | Radius, threshold and operating mode. |
| contrast equalizer | `atrous` | 4 | 0 | Contrast equalizer curves as channel arrays, with octaves and mix. |
| lowpass | `lowpass` | 7 | 0 | Filter, radius, contrast, brightness, saturation and unbounded output. |
| highpass | `highpass` | 2 | 0 | Sharpness and contrast boost. |
| sharpen | `sharpen` | 3 | 0 | Radius, amount and threshold. |
| color mapping | `colormapping` | 7 | 0 | Acquire source and target from photos, inspect Lab clusters, weights and histograms, or apply a transfer in one step. |

### Grading and tone

| Module | Operation | Fields | Pickers | Edit or inspect |
| --- | --- | ---: | ---: | --- |
| color harmonizer | `colorharmonizer` | 9 | 5 | Edit anchor and custom hues. Detect harmony and inspect or synchronize the vectorscope guide. |
| color balance | `colorbalance` | 8 | 9 | Lift, gamma and gain vectors or `wheel` hue, saturation and factor. Set the mode and use pickers, luma optimization and neutralization. |
| color equalizer | `colorequal` | 32 | 2 | Adjust sectors directly or around a measured hue. Inspect correction and weighting views. |
| color balance rgb | `colorbalancergb` | 33 | 6 | Grade global and tonal regions. Pick same or opposing hue and inspect shadows, midtones and highlights. |
| saturation curve + | `satcurvergb` | 7 | 1 | Edit saturation and brilliance nodes and interpolation. Use `protection` for the near-neutral sliders. Read the sampler, histogram and saturation mask. |
| rgb curve | `rgbcurve` | 3 | 2 | Channel nodes and interpolation, input/output markers and picker-based curve edits with modifiers. |
| rgb levels | `rgblevels` | 3 | 3 | Set linked or separate levels, choose picker channels, or apply automatic levels to the full image or a selected area. |
| base curve | `basecurve` | 4 | 0 | Edit spline nodes and interpolation, fusion, bias, stops and color preservation. |
| sigmoid | `sigmoid` | 15 | 0 | Contrast, skew, color processing, output targets, hue and primaries. |
| AgX | `agx` | 38 | 5 | Read exposure, transfer primaries, tune range and look, inspect curve samples, pivot and fallback warnings. |
| filmic rgb | `filmicrgb` | 29 | 4 | Manual and automatic adjustments, reconstruction mask and spline diagnostics. Custom gray enables the gray picker. |
| spektrafilm + | `spektrafilm` | 74 | 2 | Download and verify optional data, select stock, paper, format and table by name, reset sections and run simulation pickers. |
| LUT 3D | `lut3d` | 5 | 0 | Load .cube, .3dl or Hald PNG with interpolation and colorspace. Select a named compressed .gmz LUT with G'MIC. |
| tone curve | `tonecurve` | 4 | 1 | Edit L, a and b curves and interpolation. Inspect sampled input and output markers. |
| shadows and highlights | `shadhi` | 12 | 0 | Shadow, highlight, white point, compression, radius, color and algorithm controls. |
| local contrast | `bilat` | 5 | 0 | Bilateral and local Laplacian modes, detail, scales and midtone. |
| color correction | `colorcorrection` | 5 | 0 | Set both endpoints and saturation of the color grid. |
| color contrast | `colorcontrast` | 5 | 0 | Lab steepness and offsets plus unbounded mode. |
| velvia | `velvia` | 2 | 0 | Strength and bias. |
| color zones | `colorzones` | 4 | 2 | Edit all three curves, choose a picker tab and modifier, adjust a weighted neighborhood and inspect selected-area diagnostics. |

### Finish and output

| Module | Operation | Fields | Pickers | Edit or inspect |
| --- | --- | ---: | ---: | --- |
| bloom | `bloom` | 3 | 0 | Size, threshold and strength. |
| colorize | `colorize` | 5 | 1 | Hue, saturation, source mix, lightness and color sampling. |
| lowlight vision | `lowlight` | 3 | 0 | Blue shift and transition curve arrays. |
| monochrome | `monochrome` | 4 | 1 | Filter center, size, highlights and sampled color. |
| grain | `grain` | 4 | 0 | Channel, scale, strength and midtone bias. |
| soften | `soften` | 4 | 0 | Size, saturation, brightness and amount. |
| split-toning | `splittoning` | 6 | 2 | Hue and saturation for both regions, balance, compression and both pickers. |
| vignetting | `vignette` | 11 | 0 | Place the center on the displayed image with `center`, adjust falloff, shape, size, ratio and color. |
| color reconstruction | `colorreconstruct` | 5 | 0 | Threshold, spatial and range scales, hue preference and sampling. |
| output color profile | `colorout` | 3 | 0 | Enumerate built-in and external profiles, choose ICC and intent, verify the effective export profile. |
| dither or posterize | `dither` | 4 | 0 | Select dithering or posterization and damping. The native random range array is reserved. |
| framing | `borders` | 11 | 2 | Set ratios, positions, frame and border colors, including `constant` and `image` aspect modes. Legacy text copies are unused. |
| watermark | `watermark` | 13 | 1 | Choose or stage SVG and PNG files. Set text, font, color and placement. Resolve variables, refresh and verify the asset. |

### Deprecated operations

| Module | Operation | Fields | Pickers | Edit or inspect |
| --- | --- | ---: | ---: | --- |
| invert | `invert` | 1 | 1 | Film color vector and film-base picker on compatible sensors. |
| crop and rotate | `clipping` | 21 | 0 | Original crop box, angle, aspect and keystone coordinates and switches. |
| spot removal | `spots` | 0 | 0 | Address legacy corrections with `retouch_* operation=spots`, including clone source and legacy circle algorithm. |
| tone mapping | `tonemap` | 2 | 0 | Contrast and size. |
| legacy equalizer | `equalizer` | 2 | 0 | Channel curve arrays. |
| color transfer | `colortransfer` | 3 | 0 | Read old records and disable the module as in the desktop. Use `colormapping` for new transfers. |
| channel mixer | `channelmixer` | 4 | 0 | Per-output channel coefficients and algorithm version. |
| basic adjustments | `basicadj` | 11 | 1 | Manual controls, gray picker and auto exposure on the whole image or a selected region. |
| filmic | `filmic` | 15 | 4 | Dependent adjustments including latitude limits and four auto pickers. |
| contrast brightness saturation | `colisa` | 3 | 0 | Contrast, brightness and saturation. |
| levels | `levels` | 5 | 3 | Manual and percentile controls, black/gray/white pickers and one-shot automatic levels. |
| zone system | `zonesystem` | 2 | 0 | Zone count and mapping with input/output views and highlighted zone. |
| global tonemap | `globaltonemap` | 4 | 0 | Operator, Drago parameters and detail. |
| fill light | `relight` | 3 | 1 | EV, center, width and the lightness picker’s range. |
| vibrance | `vibrance` | 1 | 0 | Amount. |
| old local contrast | `clahe` | 2 | 0 | Radius and slope via explicit fields. |

### Internal stages

| Module | Operation | Fields | Pickers | Edit or inspect |
| --- | --- | ---: | ---: | --- |
| crop and scale input + | `demosaicscale` | 1 | 0 | Automatic crop and scaling after demosaic. |
| rotate pixels | `rotatepixels` | 3 | 0 | Sensor-specific rotation for applicable inputs. |
| mask manager | `mask_manager` | 1 | 0 | History bookkeeping. Manage forms through the mask actions. |
| scale into final size | `finalscale` | 1 | 0 | Resampling using the requested output dimensions. |
| overexposed | `overexposed` | 0 | 0 | Display or output clipping via `diagnostic`, with thresholds, mode and colors. |
| raw overexposed | `rawoverexposed` | 0 | 0 | Sensor clipping via `diagnostic`, with threshold, channel mode and colors. |
| display encoding | `gamma` | 2 | 0 | Display encoding, mask and channel visualization through preview. |

## Older desktop comparison

For ongoing editing, use native history and the matching worker. Export a finished image when appearance needs to stay fixed across versions. We tested `xmp_export target=5.6` separately on the same 90 examples with the installed 5.6.2 command-line renderer.

| Outcome | Examples |
| --- | --- |
| 71 rendered within one 8-bit level per channel | All examples other than the ones listed below. |
| 13 rendered with larger differences | Liquify, Spot Removal, Retouch, Censorize, non-local means, Contrast Equalizer, Color Harmonizer, Vignetting, Color Reconstruction, local contrast (legacy CLAHE), Dither, Framing and Watermark. |
| 6 refused at export | Late white balance with a custom preset, a raster stored in `.dtdata`, high-quality composite, Contrast and Texture, Saturation Curve and Spektrafilm. The first three restrictions depend on settings. The final three modules are absent in 5.6.2. |

These numbers describe the example settings and the tested photo. For example, the 5.6 renderer can place a border a pixel away from the newer engine's placement, causing a large channel difference at a high-contrast edge.

## Boundaries and interchange

- Work on the matching engine for continued editing. The native XMP preserves current history. Copy the companion `.dtdata` file when present. Keep referenced images, LUTs, profiles, models, fonts and templates available. A style alone cannot transport external data.
- Use `history_paste masks=copy` to preserve soft selections when copying between photos. Saving a style or preset with pixel masks requires `omit_pixels=true` because those objects would be dropped. Affected operations are listed in `omitted_pixel_masks`. Check `messages` for empty masks in existing styles or presets. A partially dropped group can still have other members, so verify the final coverage with `mask_render`.
- `xmp_export target=5.6` converts compatible SDR recipes in a temporary buffer. It refuses unsupported operations and mask combinations. The older pipeline has different defaults and math. Mask locks and chart handles do not transfer. Never open the private library with an older desktop.
- The default build leaves optional model support and G'MIC off. Use `make install DT_FULL=1` for the optional native backends and additional formats. The model files and the Spektrafilm pack are separate downloads. Use `models`, `asset_list` and `export_formats` to check actual availability.
- A native circle is stored on the sensor. Nonlinear distortion can bend its displayed outline. Pixel sizes use local scale at the center or node. Check the rendered plane with `mask_render` when the actual outline matters. A traced mask has editable edges. Soft imports keep continuous coverage. Preview and image imports resample it onto the sensor grid. To avoid another conversion, reuse the stored `entry` or attach the original shape. Native downsampling can slightly overshoot the opacity of a RAW mask near its edge.
- For a mask that must line up with a resized deliverable, use `export masks=true` in a format with layers. The native exporter and preview can round an edge differently. At an 870 px limit we saw an 869 × 530 TIFF and an 870 × 530 preview mask. All shared pixels matched. Check the returned dimensions and map from a preview with `coords` instead of multiplying by a width ratio.
- The scope is darkroom editing and local file output. Interface layout, keyboard shortcuts, tethering, maps, print management, HDR bracket alignment and delivery services are outside this audit. Other tools can generate selections or plot scope data. GUI gestures are tested through the resulting operation or pixel data. No desktop UI automation is part of the test.

## Reproduce or extend the audit

Use a spare Bayer RAW with the matching source checkout. Tests copy the input to disposable catalogs. The example values and lens choices target the test camera and can be unsuitable for other inputs or calibration databases. The DNG generator and [mask layer comparison](../tests/mask_layer.c) use the existing compiler, libtiff and libpng. The 640-pixel PNG comparisons use Pillow in the test environment. The full-size 16-bit image comparison uses Go's PNG decoder. Set the two optional data paths below only if the film pack and the mask, RAW denoise, denoise and upscale models are installed. The tests copy those assets to their own catalogs without downloading files.

`make reference` builds a separate darktable-cli from the upstream Git records for the pinned revision and its dependencies. It skips agent patches and disables the API. It is only used for tests. Use matching build options and lens data for both builds.

```sh
make engine build reference DT_FULL=1
export DT_TEST_RAW=/absolute/path/to/example.CR3
export DT_TEST_BIN="$PWD/dt"
export DT_TEST_MODELS="${DT_HOME:-$HOME/.local/share/dt-agent}/data/darktable/models"
export DT_TEST_FILM_PACK="${DT_HOME:-$HOME/.local/share/dt-agent}/data/darktable/spektrafilm"
DT_TEST_RENDERER="$PWD/.build/reference/bin/darktable-cli" go test -v -count=1 ./...
python3 tests/parity.py -v
scripts/audit-darkroom "$DT_TEST_RAW" > .build/inventory.json
scripts/audit-darkroom "$DT_TEST_RAW" --verify --changes \
  --renderer .build/reference/bin/darktable-cli \
  --film-pack "$DT_TEST_FILM_PACK" \
  > .build/verification.json
```

Use `dt module_action operation=spektrafilm action=download` on an open image to get the pack if needed. The optional [changed-value test](../tests/field_values.py) uses `--changes`, a film pack and G'MIC. It generates a two-entry compressed LUT, an ICC profile and a second image in the disposable catalog. For a run without packs use `--exercise --examples` and inspect skipped entries. The strict check reports unavailable prerequisites as gaps. Use `--plugins` for the reference desktop plugin directory, `--reference` for a Git checkout, `--bin` for an installed command, or `--target 5.6` to evaluate an old-release renderer. The latter is a compatibility test with expected differences.

For a repeatability check, prefix the audit command with `OMP_THREAD_LIMIT=1`. This limits both renderers. It slows down rendering and avoids order-dependent rounding in the [parallel accumulation](https://github.com/mmcc-xx/darktable/blob/92a234c5a612ceb69fc404d6d30629ddfd9fcadd/src/iop/colorreconstruction.c#L424-L434). In an interactive workspace, stop the worker first and set the environment variable before starting a new one. Restart without it to return to normal speed.

The [audit script](../scripts/audit-darkroom) compares all loaded modules and native records, drives the [example edits](../tests/darkroom-edits.json) and checks render outcomes. Its independent comparison permits a maximum difference of one 8-bit channel step. Results above report the observed differences. The [workflow tests](../tests/parity.py) cover combinations and undo. The [Go tests](../main_test.go) include the CLI and a real MCP client. See the [public action directory](../methods.go) and [module actions](../operations.go) for input names and options.
