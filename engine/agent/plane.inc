// Read the final post-refinement mask using darktable's own downstream
// raster distortion chain. Run this before restoring a temporary crop or
// history step. Never estimate opacity from an 8-bit yellow preview.
typedef struct _plane_t
{
  dt_iop_module_t *module;
  float *pixels;
  gboolean owned;
  float uniform;
} _plane_t;

static void _read_plane(_plane_t *plane, const _view_t *v)
{
  dt_dev_pixelpipe_iop_t *source = NULL, *end = NULL;
  for(GList *l = _cur->pipe.nodes; l; l = l->next)
  {
    dt_dev_pixelpipe_iop_t *piece = l->data;
    if(!piece->enabled) continue;
    if(piece->module == plane->module) source = piece;
    end = piece;
  }
  if(!source || !end || end->processed_roi_out.width != v->w || end->processed_roi_out.height != v->h)
    return;
  const dt_develop_blend_params_t *bp = source->blendop_data;
  if(!(source->module->flags() & IOP_FLAGS_WRITE_RASTER)
     && (!bp || bp->mask_mode <= DEVELOP_MASK_ENABLED))
  {
    plane->uniform = bp && bp->mask_mode ? bp->opacity * 0.01f : 1.0f;
    return;
  }
  plane->pixels = dt_dev_get_raster_mask(end, plane->module, BLEND_RASTER_ID, end->module, &plane->owned);
}

static float _alpha_at(const _plane_t *p, size_t k)
{
  return p->pixels ? p->pixels[k] : p->uniform;
}

static void _add_alpha(JsonNode *blend, const _plane_t *p, int w, int x0, int y0, int x1, int y1)
{
  if(!blend || !JSON_NODE_HOLDS_OBJECT(blend) || x0 >= x1 || y0 >= y1) return;
  JsonObject *obj = json_node_get_object(blend);
  if(!p->pixels && p->uniform < 0)
  {
    json_object_set_null_member(obj, "alpha");
    return;
  }
  double sum = 0, lo = 1, hi = 0;
  for(int y = y0; y < y1; y++)
    for(int x = x0; x < x1; x++)
    {
      const float a = _alpha_at(p, (size_t)y*w+x);
      sum += a;
      lo = MIN(lo, a);
      hi = MAX(hi, a);
    }
  json_object_set_double_member(obj, "alpha", sum / ((double)(x1-x0)*(y1-y0)));
  json_object_set_double_member(obj, "alpha_min", lo);
  json_object_set_double_member(obj, "alpha_max", hi);
}

static int _channel_display(dt_iop_module_t *m, const char *name)
{
  const dt_iop_gui_blendif_channel_t *channels = dt_develop_blendif_channels_for_csp(m->blend_params->blend_cst);
  const _channel_t *api = _channels_of(m->blend_params);
  for(int k = 0; channels && channels[k].label; k++)
    for(const _channel_t *c = api; c && c->name; c++)
    {
      if(channels[k].param_channels[0] != c->index) continue;
      const size_t n = strlen(c->name);
      if(strncmp(name, c->name, n)) continue;
      const gboolean out = !strcmp(name+n,"_out");
      if(out || !strcmp(name+n, "_in"))
        return DT_DEV_PIXELPIPE_DISPLAY_CHANNEL | channels[k].display_channel
             | (out ? DT_DEV_PIXELPIPE_DISPLAY_OUTPUT : 0);
    }
  return 0;
}

// The pipe snapshots dev->forms at the start of a render. Supply a
// one-member group for that snapshot, keeping the member's own controls.
// Do not change any module, history item or other use of the source form.
typedef struct _isolate_t
{
  dt_masks_form_t *group;
  dt_develop_blend_params_t *target, saved;
} _isolate_t;

static dt_dev_pixelpipe_iop_t *_piece_in(dt_dev_pixelpipe_t *pipe, const dt_iop_module_t *m);
static gboolean _isolate_begin(JsonObject *params, _plane_t *plane, _isolate_t *state, gchar **err)
{
  dt_iop_module_t *m = plane->module;
  dt_dev_pixelpipe_iop_t *piece = _piece_in(&_cur->pipe, m);
  dt_masks_form_t *root = _blend_root(m), *owner = NULL;
  const dt_mask_id_t id = json_object_get_int_member_with_default(params, "formid", 0);
  if(!piece || !piece->enabled || !piece->blendop_data || !root || !dt_is_valid_maskid(id))
  {
    *err = _ERR(API_E_PARAMS, "formid", "choose a form from mask_list on an enabled module");
    return FALSE;
  }
  GList *hit = id == root->formid ? NULL : _resolve_member(params, root, id, &owner, err);
  if(!hit && id != root->formid) return FALSE;
  dt_masks_form_t *solo = state->group = _flexi_group_new(_cur->dev, 0);
  dt_masks_point_group_t *member = _flexi_member(id);
  if(hit && !json_object_get_boolean_member_with_default(params, "geometry", FALSE))
    *member = *(dt_masks_point_group_t *)hit->data;
  member->parentid = solo->formid;
  solo->points = g_list_append(solo->points, member);
  _cur->dev->forms = g_list_append(_cur->dev->forms, solo);
  state->target = piece->blendop_data;
  state->saved = *state->target;
  dt_develop_blend_init_blend_parameters(state->target, state->saved.blend_cst);
  // Retouch and spots keep corrections in mask_id, separate from the
  // blend group. Spots also applies these clones to incoming rasters.
  if(m->flags() & IOP_FLAGS_NO_MASKS) state->target->mask_id = state->saved.mask_id;
  state->target->mask_mode = DEVELOP_MASK_ENABLED | DT_API_MASK_DRAWN;
  dt_develop_blend_set_mask_group_id(m, state->target, solo->formid);
  return TRUE;
}

static void _isolate_end(_isolate_t *state, dt_iop_module_t *m)
{
  if(!state->group) return;
  *state->target = state->saved;
  _cur->dev->forms = g_list_remove(_cur->dev->forms, state->group);
  dt_masks_free_form(state->group);
  dt_dev_pixelpipe_cache_invalidate_later(&_cur->pipe, m->iop_order, "api isolate mask");
}
