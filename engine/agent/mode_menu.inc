// One menu definition for the desktop and the API. Each range uses the
// ordering in dt_develop_blend_mode_names, not the serialized enum values.
typedef struct dt_blend_menu_range_t
{
  unsigned spaces;
  const char *section;
  dt_develop_blend_mode_t first, last;
} dt_blend_menu_range_t;

#define LAB_ (1u<<DEVELOP_BLEND_CS_LAB)
#define DISPLAY_ (1u<<DEVELOP_BLEND_CS_RGB_DISPLAY)
#define SCENE_ (1u<<DEVELOP_BLEND_CS_RGB_SCENE)
#define BOUNDED_ (LAB_|DISPLAY_|(1u<<DEVELOP_BLEND_CS_RAW))
#define MODES(s,label,a,b) {s,label,DEVELOP_BLEND_##a,DEVELOP_BLEND_##b}

static const dt_blend_menu_range_t _blend_menu[] = {
  MODES(BOUNDED_, N_("normal & difference"), NORMAL2, DIFFERENCE2),
  MODES(BOUNDED_, NULL, BOUNDED, BOUNDED),
  MODES(BOUNDED_, N_("lighten"), LIGHTEN, LIGHTEN),
  MODES(BOUNDED_, NULL, ADD, ADD),
  MODES(BOUNDED_, NULL, SCREEN, SCREEN),
  MODES(BOUNDED_, N_("darken"), DARKEN, DARKEN),
  MODES(BOUNDED_, NULL, SUBTRACT, SUBTRACT),
  MODES(BOUNDED_, NULL, MULTIPLY, MULTIPLY),
  MODES(BOUNDED_, N_("contrast enhancing"), OVERLAY, PINLIGHT),
  MODES(LAB_, N_("color channel"), LAB_LIGHTNESS, LAB_COLOR),
  MODES(DISPLAY_, N_("color channel"), RGB_R, HSV_COLOR),
  MODES(LAB_|DISPLAY_, NULL, HUE, COLORADJUST),
  MODES(SCENE_, N_("normal & arithmetic"), NORMAL2, DIFFERENCE2),
  MODES(SCENE_, NULL, MULTIPLY, HARMONIC_MEAN),
  MODES(SCENE_, N_("color channel"), RGB_R, RGB_B),
  MODES(LAB_|DISPLAY_|SCENE_, N_("chromaticity & lightness"), LIGHTNESS, CHROMATICITY),
  { 0 }
};

#undef MODES
#undef BOUNDED_
#undef SCENE_
#undef DISPLAY_
#undef LAB_

static gboolean _blendif_blend_parameter_enabled(dt_develop_blend_colorspace_t csp,
                                                 const dt_develop_blend_mode_t mode)
{
  if(csp == DEVELOP_BLEND_CS_RGB_SCENE)
  {
    switch(mode & ~DEVELOP_BLEND_REVERSE)
    {
      case DEVELOP_BLEND_ADD:
      case DEVELOP_BLEND_MULTIPLY:
      case DEVELOP_BLEND_SUBTRACT:
      case DEVELOP_BLEND_SUBTRACT_INVERSE:
      case DEVELOP_BLEND_DIVIDE:
      case DEVELOP_BLEND_DIVIDE_INVERSE:
      case DEVELOP_BLEND_RGB_R:
      case DEVELOP_BLEND_RGB_G:
      case DEVELOP_BLEND_RGB_B:
        return TRUE;
      default:
        return FALSE;
    }
  }
  return FALSE;
}
