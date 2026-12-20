package main

import (
	"fmt"
	"sort"
	"strings"
)

// The same small directory drives CLI discovery, MCP discovery, argument checks
// and whether an operation needs a live image and a subsequent save.
type scope int

const (
	catalog scope = iota
	view
	edit
	videoOnly
)

type method struct {
	scope             scope
	keys, description string
}

const op = "operation instance"

var methods = map[string]method{
	"import":           {catalog, "paths recursive", "Index files or folders by reference, without selecting them. paths is a JSON array. Inspect imported, failed and skipped."},
	"open":             {catalog, "path", "Open a photo or video by reference. Returns imgid. Only CLI open changes the CLI selection."},
	"video_grade":      {videoOnly, "input " + videoControls + " from clear", "Set absolute clip-wide controls directly, e.g. {\"exposure\":0.2,\"warmth\":8}. Exposure in stops (-6..6). Warmth (+amber), tint (+magenta), contrast, saturation, vibrance, shadows and highlights are -100..100, neutral 0. Fade 0..100 lifts black. Split tone with shadow_hue or highlight_hue (degrees) and matching shadow_chroma or highlight_chroma (0..100). Omitted controls stay unchanged. clear=true starts over. from=video imgid copies a look without its input conversion. Override input only if needed: auto, rec709, clog3 (BT.709), clog3_cinema, clog3_2020, hlg or pq. Output is SDR Rec.709."},
	"preview":          {view, "width height quality zoom center_x center_y history_end uncropped show_mask diagnostic proof path " + videoPreviewKeys, "For video, omit time for a contact sheet, give time in seconds or times=[...], compare=true for source and grade, or original=true to bypass the grade. For photos, JPEG preview. width and height bound the output. The reply includes actual dimensions, full_width, full_height and scale. diagnostic={operation,view,...} from module_get. proof={profile,intent,bpc,gamut}, profile from asset_list operation=colorout or ICC path. intent=relative, absolute, perceptual or saturation. zoom 1 is 100%, center_x/y are fractions. show_mask={operation,instance} shows yellow mask coverage. Add channel e.g. R_in or g_out to show a channel. history_end previews an earlier step. MCP returns pixels inline."},
	"restore":          {view, "task path preview x y width height input_size strength scale bpp profile compression preserve_gamut mark", "Native neural restore using an active local model. task=rawdenoise writes DNG, denoise or upscale writes TIFF. strength=0..100, scale=2 or 4 for upscale. TIFF bpp=8/16/32, profile defaults to working, compression=off/deflate/predictor. preserve_gamut for RGB, mark for DNG. To inspect a patch use preview=before, after or both with x,y image fractions and width/height. input_size limits RGB preview input. CLI preview path is JPEG, MCP preview is inline. Open the output separately to edit it."},
	"models":           {catalog, "remote download path activate remove", "Optional local neural models for mask and restore. List installed and bundled models offline. remote=true lists additional official releases. Supply one model ID for download (verified), activate, or remove (deletes the private copy), or path to a trusted .dtmodel."},
	"export_formats":   {catalog, "", "Installed output formats, depths, mask layers and codec options. For metadata objects, omitted flags are off. Supported flags are exif, metadata, geotag, tags, hierarchical_tags, history, private_tags, synonyms and omit_hierarchy. fields maps Exif.*, Iptc.*, Xmp.* names to variable expressions."},
	"export":           {view, "path quality bpp max_width max_height high_quality upscale style style_append profile intent metadata masks codec dpi audio", "Video: .mov 10-bit ProRes 422, .mp4 H.264 (optional quality 1..100), or .cube 65³ LUT for the original. Movies preserve size and audio unless max_width/max_height or audio=aac is specified. Photo: write a new file, extension sets format. See export_formats for bpp, codec object, masks and metadata. metadata=default, none, all or selected flags. profile=module (default), RGB name from asset_list operation=colorout or ICC path. intent=perceptual, relative, saturation or absolute."},
	"module_list":      {view, "all", "In pipeline order. Use all=true to find inactive modules."},
	"module_get":       {view, op + " raw fields", "Read values, display units, types, ranges, modes and actions. active_when explains a dormant control. fields accepts a name, comma-separated names or an array to narrow output. raw=true includes the native parameter record."},
	"asset_list":       {view, op + " resolve refresh camera lens maker all limit offset path", "Omit all options to check this edit’s assets and see missing resources. By operation, list colorin camera, input and working profiles or colorout output and histogram profiles. Read temperature Kelvin, tint, presets and tunings, denoiseprofile ISO coefficients or lens corrections. Lensfun cameras and lenses can be filtered by camera, maker, lens, offset and limit. all=true ignores mount. List spektrafilm data and stocks. Find built-in or staged watermark and lut3d files and verify the current selection. resolve=true returns expanded watermark SVG. refresh=true reloads resources. Pass path to inspect a .gmz collection."},
	"module_set":       {edit, op + " values", `Apply values and enable. Use native numbers, or strings with the display suffix from module_get (e.g. "14%", "25deg", "-0.3EV"). Example: operation=exposure values='{"exposure":0.4}'. Array elements can use name[index]. colorin/colorout accept ICC filename, colorin also accepts filename_work. Watermark accepts filename, text, font. LUT accepts filepath and optionally lutname for .gmz. Choose from asset_list or give a local path (./name or absolute) to copy privately. Overlay accepts filename or imgid. Borders accepts ratios, image or constant.`},
	"module_action":    {edit, op + " action options", "Run a native action listed by module_get. options is an object. Measurements report applied=false."},
	"module_enable":    {edit, op + " enabled", "Switch an instance on or off."},
	"module_add":       {edit, op + " key copy", "New instance. Use a unique key for repeatable adds. copy=true duplicates settings and shares masks."},
	"module_remove":    {edit, op, "Remove a module instance and its history."},
	"module_rename":    {edit, op + " name", "Label an instance."},
	"module_move":      {edit, op + " after before", "Move relative to another {operation,instance} in the pipeline."},
	"preset_manage":    {view, op + " mode name rename settings description autoapply filter match omit_pixels", "Create a user preset. Pixel masks require history_paste masks=copy or omit_pixels=true to drop them. mode=update to replace, mode=delete to remove. settings=current, defaults or keep (update flags only). match={maker,model,lens,iso,exposure,aperture,focal_length,formats}. Patterns use % and _. Ranges [min,max], seconds and mm. formats combines nonraw/raw/hdr with mono/color. Use operation=ioporder for a saved order."},
	"order_get":        {view, "moves", "List actual order. With moves={operation,instance}, reports legal before and after targets for module_move."},
	"order_set":        {edit, "name", "Apply legacy, v3-raw, v3-jpeg, v5-raw, v5-jpeg or a named user order (preset_list operation=ioporder). Changes the image's order independently of history."},
	"preset_list":      {view, op, "Find presets by module."},
	"preset_apply":     {edit, op + " name automatic", "Apply by exact name, label or automatic=true for the matching workflow/camera preset. Locked masks survive."},
	"picker_list":      {view, op, "Native pickers and automatic controls. Check available and any prerequisite under unavailable."},
	"picker_apply":     {edit, op + " control box point measure target mixing modifier channel", "Sample a point [x,y] or box {left,top,right,bottom} in image fractions. measure=true leaves history untouched. Exposure and illuminant meters report the resulting settings after application. See picker_list for targets, channels and modifiers."},
	"capture_autotune": {edit, "", "Measure capture sharpening radius and noise threshold."},
	"curve_get":        {view, op, "Read rgbcurve, tonecurve, colorzones, basecurve or satcurvergb (saturation and brilliance) channels."},
	"curve_set":        {edit, op + " channel points type", "Set channel curve using increasing [x,y] pairs from 0 to 1."},
	"geometry_get":     {view, "", "Read orientation, straightening, uncropped frame and final dimensions."},
	"geometry_set":     {edit, "rotate flip angle autocrop crop aspect", "rotate in 90 degree steps, flip=horizontal or vertical. angle straightens. autocrop accepts ASHIFT_CROP_OFF (false), ASHIFT_CROP_LARGEST (true) or ASHIFT_CROP_ASPECT (original ratio). crop={left,top,right,bottom} in uncropped fractions. Can add multiple history entries. Use history_end end=H with the returned history_start to undo them together."},
	"perspective_fit":  {edit, "lines quad space fit rotation lens_shift shear", "Fit from lines [[x1,y1,x2,y2],...] or four ordered points in image space."},
	"coords":           {view, "points from to width height zoom center_x center_y uncropped", "Use from=preview to=pixels with the original width, height, zoom, center_x/y and uncropped flag for zero-based preview pixel positions. Map [[x,y],...] between image (visible), raw (mask storage), uncropped. Also pixels (rendered) and rawpixels (input) for full-resolution pixel coordinates."},
	"scope":            {view, "path profile intent width height zoom center_x center_y uncropped history_end points boxes bins range", "Float RGB output before display quantization. profile=srgb, working, module, output name or RGB ICC path. Optional .pfm for external scopes. points and boxes are normalized in this view. Histogram bins include tails outside range=[0,1], counted separately as below/above."},
	"pixels":           {view, op + " stage path width height zoom center_x center_y uncropped history_end points boxes bins range", "Float pixels at an active module. stage=input, processed (pre-blend), output (post-blend). Includes native ROI, scale and color space. Optional .pfm with 1 or 3 channels. Points and boxes are relative to this buffer. Use zoom=1 for sensor values."},
	"sample":           {view, "width height zoom center_x center_y uncropped history_end space points radius boxes bins blend_of proof diagnostic", "Measure color, clipping and histogram. points=[[x,y],...] and boxes=[{left,top,right,bottom}]. space=image uses whole-image fractions, pixels uses full resolution, preview uses zero-based pixels of this view. Match the preview size and zoom. Box right and bottom are exclusive. blend_of={operation,instance} measures in/out channels plus final alpha (mean, min, max). radius=0 for one pixel."},
	"toneequal_mask":   {view, "instance width point", "Measure tone equalizer band and EV at point=[x,y]. Omit point for an EV grid."},
	"blend_get":        {view, op + " options", "Read blend settings, parametric ranges, raster source and mask group. options=true adds blend modes, color spaces, eligible mask_add shape_types, pixel_masks support, feathering guides, combinations and ranges."},
	"blend_set":        {edit, op + " values", "Changing a blend control turns blending on. masks=off bypasses it, on restores the group, uniform detaches the group. Set colorspace (default, RGB (scene), RGB (display), Lab on Lab modules), mask_lock, opacity, blend_mode, feathering_radius, blur_radius, parametric, raster_source={operation,instance}, raster_inverted."},
	"mask_pick":        {edit, op + " channel point box boost measure formid key combine inverted opacity", "Set a parametric mask from point=[x,y] or box={left,top,right,bottom} in visible fractions. Choose channel such as g_in, R_out, hz_in from blend_get. Creates a row or updates that side of formid. measure=true only reports the four slider values and hue inversion. Optional boost in EV."},
	"mask_list":        {view, op + " space", "Shapes with formid, members, points and handles, in normalized image space by default. Use space=raw for native values. space=pixels reports full-resolution displayed coordinates and local sizes in pixels, clockwise degrees. Proportional ellipse border is a ratio."},
	"liquify_get":      {view, "instance space", "Read linked paths in order. move starts a new path. Coordinates are full image pixels excluding this warp, or space=rawpixels. Use returned ids after structural edits."},
	"liquify_set":      {edit, "instance space nodes", "Replace up to 100 nodes, [] clears. Each takes center, strength and radius as absolute [x,y] endpoints in pixels. segment=move (default), line or curve (requires ctrl1,ctrl2). mode=linear,grow,shrink. handle=cusp,smooth,symmetrical,autosmooth. falloff=[0.5,0.75]."},
	"liquify_node":     {edit, "instance space id edit values dx dy", "Patch node id using values or translate together with its handles using dx/dy. edit=insert adds values after id. append adds one at end. delete removes one. See liquify_set."},
	"mask_transform":   {edit, op + " formid dx dy scale rotate pivot", "Move all drawn shapes in a group or one form, once per shared ID. Omit formid for the blend tree. A retouch or legacy spot ID transforms its destination and leaves its source fixed. dx/dy in full rendered pixels. Scaling and clockwise degrees require pivot=[x,y] in pixels. Scales feathers and handles. Pixel, raster and parametric elements stay fixed."},
	"mask_layout":      {edit, op + " mode name formid policy", "List reusable group layouts (default). mode=apply name=... uses the whole mask or group formid. policy=merge keeps existing settings and elements, add nests a copy, replace removes current members. mode=save or update captures operators, opacity and groups only. default sets future masks, delete removes a user layout. Use mask_add to=group_id to fill it."},
	"mask_manage":      {edit, op + " mode formid parent to index count operator", "move or copy a member to a group (to=formid, optional zero-based index, default end). unlink replaces one use with an independent deep copy. group wraps count adjacent siblings starting at formid, with optional operator. ungroup lifts children and drops group settings. Specify parent if ambiguous."},
	"mask_library":     {view, "unused", "Image-wide forms, references and geometry in raw coordinates, including detached shapes. unused=true for unreferenced forms."},
	"mask_forget":      {edit, "formid", "Forget one detached shape or group in this image. Members keep their own IDs."},
	"mask_import":      {edit, op + " path entry space zoom center_x center_y uncropped mode alpha formid key combine inverted opacity", "Import a soft PNG or grayscale PFM as a native pixel element. space=preview uses a dt preview’s exact dimensions, zoom, center_x/y and uncropped flag. space=image maps a full-frame selection, space=raw stores the input grid directly. Use formid to replace an object. Alternatively operation=rasterfile sets a raster source (default raw). mode is a bitmask of red=1 green=2 blue=4, default 7 takes the maximum. PNG alpha=multiply (default), only or ignore. entry reuses a stored mask."},
	"raster_list":      {view, "", "List private .dtdata mask entries on this version."},
	"raster_export":    {view, "entry path", "Write a stored mask PNG exactly as stored, before rendering or blending. No overwrite."},
	"mask_render":      {view, op + " formid parent geometry path width height zoom center_x center_y history_end uncropped threshold", "Measure final mask after refinement and downstream distortion. formid isolates a shape or group with its own controls before parent and module adjustments, parent disambiguates, geometry=true drops membership controls. Returns mean alpha, min/max, alpha centroid in view and full pixels and bounds in visible image fractions above threshold (default 0). Optional path writes a new 16-bit grayscale PNG. Defaults to fit 1200 x 1200. Use full render dimensions for full resolution."},
	"mask_ai":          {edit, op + " points space formid append vectorize threshold passes boundary iterations sigma_color weight render_size refresh cleanup smoothing feather combine inverted key", "Local object mask using models. points=[{x,y,include}] in space=image fractions or pixels (full size). include=false excludes. Default saves pixels with editable prompts. On formid replace prompts, or append=true to continue from previous pixels. vectorize=true traces new paths. passes 1..3, threshold 0.3..0.9. boundary=true for edge refinement, iterations 1..10, sigma_color 1..50, weight 0.5..30. render_size 1024..6144. refresh=true re-encodes."},
	"mask_trace":       {edit, op + " path entry space zoom center_x center_y uncropped mode alpha threshold cleanup smoothing feather combine inverted key", "Trace a PNG or PFM as editable paths. space=preview uses a dt preview’s exact dimensions, zoom, center_x/y and uncropped flag. space=image matches the rendered aspect. Use space=raw for a sensor grid or entry from raster_list to trace stored pixels. mode and alpha as mask_import. White selects and black excludes. threshold is strictly between 0 and 1 (default 0.5). Tune cleanup (0..100), smoothing (0..1.3) and feather (0.0005..1). Use mask_list to inspect members and mask_node to refine a path."},
	"mask_add":         {edit, op + " shape space key to combine inverted opacity", "shape={type,...}. circle x,y,r,border | ellipse x,y,ra,rb,rotation,border,proportional | gradient x,y,rotation,compression,curvature,steepness,linear | path points,border,corners | brush points,width,hardness,density | group members | parametric parametric={g_in:{range:[0,10,90,100]}} | raster raster_source={operation,instance}. Points [[x,y],...]. space=image (default) maps positions to raw. Sizes use fractions of the raw short side. space=pixels takes displayed positions and local sizes in full rendered pixels, clockwise degrees. combine=union,intersection,difference,exclusion,screen,product,sum. key names the shape."},
	"mask_set":         {edit, op + " formid parent shape space name active opacity inverted operator bypass invert_output refine", "Patch geometry with shape={x,y} or {border}. For parametric shapes patch one or both sides, e.g. {parametric:{g_out:{inverted:true}},disabled_ranges:1}. disabled_ranges bits 1=input, 2=output, 0=both enabled. Put name, active, opacity, inverted and refine alongside shape. Supply parent when shared within this mask. Geometry is shared. Use operator, bypass and invert_output for groups, including root.formid. refine={blur_radius,feathering_radius,feathering_guide,details,contrast,brightness} or false to clear."},
	"mask_node":        {edit, op + " formid parent index space edit t corner ctrl1 ctrl2 dx dy smooth border hardness density", "Patch one path/brush node (zero-based), including retouch spots. edit=split adds a node on the next segment at t (default 0.5) with the same curve, edit=delete removes it. smooth=true recomputes automatic handles, false makes a corner. dx/dy in full rendered pixels, or corner=[x,y]. Handles ctrl1/ctrl2 are absolute normalized pairs. space=image (default), raw or pixels. In pixels all lengths and points are full rendered pixels. Otherwise border is a fraction of raw short side or pair. Other nodes are preserved."},
	"mask_attach":      {edit, op + " formid to combine inverted opacity", "Link an existing shape or group. to=group_id chooses the destination. Omit combine to keep its operator."},
	"mask_remove":      {edit, op + " formid parent", "Detach a member at any depth. Supply parent from mask_list to disambiguate shared shapes."},
	"retouch_list":     {view, "operation instance space", "Retouch shapes, source positions and wavelet scales. Set operation=spots for legacy spot removal. space=raw (default), image or pixels. instance defaults to 0."},
	"retouch_add":      {edit, "operation instance space spots", "Array of {algorithm,scale,x,y,r,sx,sy,source_angle,opacity} or {shape,...} in space=raw (default), image or pixels. Algorithms heal, clone, blur, fill. operation=spots uses clone or legacy (circle only)."},
	"retouch_set":      {edit, "operation instance space formid shape opacity x y r sx sy source_angle scale algorithm blur_type blur_radius fill_mode fill_color fill_brightness", "Change one spot in retouch or operation=spots with space=raw (default), image or pixels. Patch any shape fields or a single axis of a destination or clone source (sx, sy). source_angle in native degrees."},
	"retouch_scales":   {edit, "instance num_scales merge_from_scale curr_scale levels", "Set wavelet decomposition and optional display levels=[black,gray,white] in -3..3."},
	"retouch_transfer": {edit, "instance from to copy", "Move all spots between wavelet scales. copy=true duplicates the shapes instead. 0 is original, num_scales+1 is residual."},
	"retouch_remove":   {edit, "operation instance formids", "Remove an array of spot IDs from retouch or operation=spots in one history step."},
	"history_list":     {view, "details", "Read all history entries and current end. details=true compares each instance to its previous step, including before/after for named fields and flags for blend, opaque settings and masks."},
	"history_compress": {view, "truncate", "Requires --id. Permanently consolidate the saved history. truncate=true only discards undone steps."},
	"reset":            {view, "", "Requires --id. Discard the entire edit for this copy and restore workflow defaults. For one instance use module_reset."},
	"module_reset":     {edit, op + " keep_mask", "Restore image-specific defaults on this instance. keep_mask=true retains its blend mask. Locked masks always survive."},
	"version_name":     {view, "name", "Read a virtual copy's name or set it. An empty string clears it."},
	"render_variants":  {view, "variants width height quality uncropped", "Write 1 to 12 JPEGs, restoring the original edit between them. variants=[{label,path,steps:[{method,params}]}]. Steps can use module_set, module_enable, preset_apply, curve_set, geometry_set and blend_set. Check each result for error."},
	"image_remove":     {catalog, "imgids", "Remove the listed copies and their edits from the private catalog. Original files stay in place."},
	"style_delete":     {catalog, "name", "Delete a saved style by exact name."},
	"history_end":      {edit, "end", "Undo or redo to a specific history end. 0 for original."},
	"undo":             {edit, "", "Undo one native history entry. To undo a whole compound edit, use history_end end=H with that edit's history_start."},
	"redo":             {edit, "", "Redo one native history entry. To redo a whole compound edit, use history_end end=H with that edit's history_end."},
	"image_duplicate":  {view, "key virgin", "Snapshot the saved edit into a virtual copy with its undo/redo history. key names it and reuses any existing copy with that name. virgin=true starts from defaults instead. Use returned ID explicitly."},
	"history_paste":    {catalog, "from imgids mode modules module_order full masks instances", "Apply saved edits. mode=append or overwrite. modules is a list of names or {operation,instance}. mode=restore replaces the entire edit including locks, order and redo from a snapshot of the same original. Supply just from, imgids=[target] and mode. In append mode choose masks=copy, keep or omit and instances=match, new or priority. Mask locks survive."},
	"style_list":       {catalog, "filter", "Find styles."},
	"style_export":     {catalog, "name path", "Write a new darktable .dtstyle file."},
	"style_import":     {catalog, "path", "Import a local .dtstyle without replacing a saved style."},
	"style_update":     {view, "name rename description module_order items omit_pixels", "Change a style. Set omit_pixels=true only to allow dropping pixel masks. Optional items replaces its membership. Each {num} keeps one style_list item, {num,step} replaces it from a matching history_list step and {step} appends. Include defaults=true for image defaults. module_order=true uses this image's order, false removes it."},
	"xmp_import":       {view, "path data name", "Load darktable .xmp history onto a new virtual copy. Reads the matching .dtdata or the file given in data. Check missing and resources before rendering the returned imgid."},
	"xmp_export":       {view, "path target", "Write a new .xmp containing darktable history and metadata. Includes .dtdata alongside it if present. Default target=native. Use target=5.6 for compatible older SDR workflows. Unsupported mask trees or modules fail explicitly. No existing files are replaced."},
	"style_create":     {view, "name description modules module_order omit_pixels", "Create a style from saved edits. Use history_paste masks=copy to retain pixel masks. With omit_pixels=true a local edit may become global."},
	"style_apply":      {catalog, "name imgids masks instances", "Apply a style. Styles cannot carry pixel masks. Use history_paste to copy them between photos. Optional masks=copy/keep/omit and instances=match/new/priority. Locked masks survive."},
	"images_list":      {catalog, "film_id rating label tag offset limit", "Browse catalog. rating is a string e.g. all, rejected, 3. IDs appear as id."},
	"film_rolls":       {catalog, "", "List indexed folders."},
	"image_info":       {view, "", "Photo and camera info, including EXIF."},
	"image_metadata":   {view, "", "Read tags, metadata and location."},
	"tag_list":         {catalog, "filter", "Find tags."},
	"set_rating":       {view, "rating", "0 to 5, or reject."},
	"set_label":        {view, "label on", "Label 0 to 4 and boolean on."},
	"set_tags":         {catalog, "imgids attach detach private", "Attach or detach arrays of tags on image IDs."},
	"set_metadata":     {catalog, "imgids values", "Write named metadata fields on image IDs."},
	"set_location":     {catalog, "imgids latitude longitude elevation clear", "Set or clear coordinates."},
	"group":            {catalog, "imgids leader", "Group images under a representative."},
	"save":             {view, "", "Save pending edits to the isolated catalog. Successful edits already autosave."},
}

const photoScope = "Use the current selection or --id N. MCP requires imgid."
const catalogScope = "Catalog actions omit --id and the top-level MCP imgid."

func describe(name string) (string, error) {
	return describeActions(name, false)
}

func describeActions(name string, restricted bool) (string, error) {
	if restricted {
		switch name {
		case "", "photo":
			name = "photo"
		default:
			if !gradingAction(name) {
				return "", fmt.Errorf("action unavailable in grading mode")
			}
		}
	}
	if name == "video" {
		return videoHelp, nil
	}
	if name == "video_status" {
		return "MCP only. Wait for a long movie export with its imgid and job number. Repeat while state=rendering. Set cancel=true to stop it.", nil
	}
	if name != "" && name != "photo" && name != "catalog" {
		m, ok := methods[name]
		if !ok {
			return "", fmt.Errorf("unknown action %q. Run dt help", name)
		}
		target := photoScope
		if m.scope == catalog {
			target = catalogScope
		} else if m.scope == videoOnly {
			target = "Use the selected clip or --id N. MCP requires the video imgid."
		}
		return strings.TrimSpace(name+" "+m.keys) + "\n" + m.description + "\n" + target, nil
	}
	names := make([]string, 0, len(methods))
	for name := range methods {
		if restricted && !gradingAction(name) {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	photo, library := []string{photoScope}, []string{catalogScope}
	for _, name := range names {
		m := methods[name]
		line := strings.TrimSpace(name + " " + m.keys)
		if m.scope == videoOnly {
			continue
		} else if m.scope == catalog {
			library = append(library, line)
		} else {
			photo = append(photo, line)
		}
	}
	if name == "photo" {
		return strings.Join(photo, "\n"), nil
	}
	if name == "catalog" {
		return strings.Join(library, "\n"), nil
	}
	return videoHelp + "\n\n" + strings.Join(photo, "\n") + "\n\n" + strings.Join(library, "\n"), nil
}
