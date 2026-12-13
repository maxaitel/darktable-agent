#include "probe.inc"
typedef struct
{
  const char *operation,*views,*options,*help;
} _display_t;

static const _display_t _displays[]={
  {"highlights","combined candidates strength clipped detect","","Use segmentation mode for the first three views. detect checks inpaint opposed for clipped pixels."},
  {"zonesystem","input output","zone","Optional zone=0..size-2 to highlight a lightness band."},
  {"denoiseprofile","variance","","Measure per-channel variance after native variance stabilization for the current view."},
  {"hotpixels","count mark","","Number fixed in the processed sensor region."},
  {"demosaic","dual capture sigma","","Use a dual algorithm for dual. Enable capture sharpening for capture or sigma."},
  {"satcurvergb","saturation","","Normalized saturation after the optional guided filter."},
  {"rasterfile","mask","","Native raster-file overlay on the sensor input."},
  {"lens","vignette","","Manual vignette correction weight."},
  {"toneequal","luminance","","Luminance mask after guided filtering."},
  {"contrastntexture","coarse medium fine lowpass","","Pyramid detail or lowpass."},
  {"colorbalancergb","shadows midtones highlights","","Show tonal weights on a checkerboard."},
  {"colorequal","hue saturation brightness saturation_weight brightness_weight","","Per-channel correction or weighting."},
  {"colorzones","lightness chroma hue","","Selected area of a curve."},
  {"filmicrgb","reconstruction","","Enable highlight reconstruction first."},
  {"retouch","scale mask suppress","scale levels suppress","Isolate a wavelet scale, see its masks, or suppress retouch. levels=auto or three increasing levels in -3..3. suppress=true removes edits on the isolated scale."},
  {"overexposed","gamut rgb luminance saturation","lower upper color profile",
    "lower=-32..-4 EV, upper=0..100 percent. color=blackwhite, redblue or purplegreen. profile as in scope."},
  {"rawoverexposed","cfa solid falsecolor","threshold color",
    "threshold=0..2 relative to sensor white. color=red, green, blue or black."},
};

static const _display_t *_display_spec(const char *name)
{
  for(size_t i=0;i<G_N_ELEMENTS(_displays);i++)
    if(!strcmp(name,_displays[i].operation)) return _displays+i;
  return NULL;
}
static void _display_help(dt_iop_module_t *m, JsonBuilder *b)
{
  const _display_t *spec=_display_spec(m->op);
  if(!spec) return;
  json_builder_set_member_name(b,"diagnostic");
  json_builder_begin_object(b);
  _key_str(b,"views",spec->views);
  if(*spec->options) _key_str(b,"options",spec->options);
  if(*spec->help) _key_str(b,"help",spec->help);
  json_builder_end_object(b);
}
