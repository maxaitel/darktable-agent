# Video grading

`dt open` references one local movie. Use a new filename for every export. dt never needs a Resolve installation or a network service to grade footage. The MCP client receives the frames it asks to see.

## Choosing the input

The opening result reports source codec, pixel format, range, matrix, primaries, transfer tag, audio codecs and available timecode. `video.input` is the detected starting profile. `grade.input` is the active interpretation. Use `dt video_grade input=...` to override it, or `input=auto` to restore detection.

| Input | Interpretation |
| --- | --- |
| `rec709` | Display-referred SDR Rec.709, gamma 2.4. Used for ordinary SDR and marked as an assumption when the transfer is unknown. |
| `clog3` | Canon Log 3 with BT.709 primaries. |
| `clog3_2020` | Canon Log 3 with BT.2020 primaries. |
| `clog3_cinema` | Canon Log 3 with Canon Cinema Gamut. |
| `hlg` | BT.2100 HLG with BT.2020 primaries, using 75% signal for reference white. |
| `pq` | ST 2084 PQ with BT.2020 primaries, using 203 nits for reference white. |

Some [EOS R7 recordings](https://cam.start.canon/en/C005/manual/html/UG-04_Shooting-2_0090.html) leave the transfer tag unspecified. For Canon MP4 files dt reads the [LogInfo settings](https://exiftool.org/TagNames/Canon.html#LogInfo) in the embedded camera thumbnail. A 10-bit file alone does not establish log encoding. A remux may strip these settings. Inspect the source with `original=true` if the starting preview looks wrong. Check the input range separately when using the LUT in another application.

Common inputs include MP4, MOV, MKV, WebM and MXF with a decodable video track and duration. Develop proprietary sensor RAW such as BRAW, R3D or CRM to a supported movie first. For other log curves or wide-gamut formats, convert to a supported profile before grading. The output is SDR, including when the source is HDR. Dolby Vision dynamic metadata is not used for tone mapping.

## Preview and adjustment

An untimed preview samples across the clip. For takes from 3 to 30 seconds with at most 1,200 reported frames, dt looks for detailed frames near the middle of each interval. It caches only the chosen times for this search. Longer clips use bounded, spaced seeks. Explicit times are seconds relative to the start of the video. The first frame at or after each requested position is decoded where available. The last position is bounded by the final frame.

The result lists frames in reading order. Previews respect orientation and correct for non-square pixels. Luma values are 1st, 50th and 99th percentiles on a 0–255 scale. Black and white percentages count pixels where all three channels are at most 1 or at least 254. These are thumbnail measurements. Use a large single frame to check small details.

`video_grade` applies **one global, time-invariant grade to the whole clip**. Exposure is in stops. Warmth and tint use linear channel gains. Contrast, saturation, vibrance, shadow and highlight adjustments and split toning use darktable color balance RGB. Fade lifts the output black point. The settings persist under `DT_HOME/data/video`. Moving or replacing a source creates a separate edit when reopened. You can still copy the earlier look with `from`. Spatial masks, tracking, local effects, cuts and keyframes are outside the LUT workflow.

## Render and handoff

dt generates a 65 × 65 × 65 lattice of decoded RGB colors, processes it through the pinned darktable worker in a separate cache catalog, then writes a red-fastest 3D LUT. Log and HDR inputs use a sigmoid view transform. The 32-bit float pipeline retains values above white through grading. FFmpeg uses the same 16-bit RGB path and tetrahedral LUT interpolation for preview and export.

For an editable handoff, import the original footage into the editor and apply its `.cube` to the matching decoded input. The LUT contains both normalization and the creative grade. Avoid adding a second input conversion or applying it again to a baked render. For straightforward cutting, import the graded ProRes `.mov`. Retain the source for auxiliary data such as subtitles, extra video streams, camera metadata and chapters.

Movies copy all audio streams unless `audio=aac` is requested. The first non-cover video stream is graded. The default output uses source dimensions after orientation. Set `max_width` or `max_height` to downsize. MP4 uses 8-bit H.264 4:2:0 and accepts `quality=1..100`. MOV uses 10-bit ProRes 422. Rendering takes a snapshot of the grade and verifies the output before publishing it without overwriting any existing path.

The CLI waits for the movie. For long MCP exports, `dt_call` may return `state=rendering` and a job number. Use `action=video_status` with the same `imgid` and `params={"job":1}`, substituting the returned number. Repeat until the tool reports `written=true` or an error. Use `cancel=true` in the same parameters to stop. Closing the MCP server cancels outstanding renders.

## Verification

Homebrew installation includes FFmpeg. On Linux install FFmpeg with ffprobe, `lut3d`, `libx264` and `prores_ks`. Use a current FFmpeg build supporting `-enc_time_base demux`. Existing photo-only installations do not invoke FFmpeg for photo actions.

```sh
make engine build
DT_TEST_BIN="$PWD/dt" go test -count=1 -run TestVideo -v .
```

The test generates disposable footage and exercises all four tools over stdio. It checks saved history across a worker restart, timecode, two audio tracks by hash, the exported LUT against movie pixels and source and destination protection. It also checks a non-square pixel clip with a long audio tail and compares every variable-frame-rate timestamp in MP4 and ProRes outputs.

To check discovery, start a fresh client with only the dt MCP server and a disposable local clip. Ask it to “Color grade this” with the path. Check that it previews the clip before and after an edit, exports a new file, and waits for any pending render. Repeat with a creative brief to check that it adapts the grade.

The camera and transfer functions follow the [Canon Log gamma white paper](https://downloads.canon.com/nw/pdfs/camcorders/whitepapers/canon-log-gamma-curves-white-paper.pdf) and the [BT.2100 specification](https://www.itu.int/rec/R-REC-BT.2100). See also the [Cinema Gamut primary coordinates and log reference levels](https://antlerpost.com/colour-spaces/CinemaGamut.html).
