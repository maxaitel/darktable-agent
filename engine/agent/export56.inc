// Opt-in interchange with darktable release-5.6.2 (20891f6c). Transform
// only the temporary buffers being serialized. The catalog, undo snapshots,
// exports and native XMPs retain the current pipeline's settings.
#include <map>
#include <set>
#include <vector>

extern "C" gboolean dt_agent_flat_mask(dt_masks_form_t *, GList *, dt_develop_blend_params_t *);

// 5.6 stores one raster source or a collection of parametric ranges on
// the blend record. Project only losslessly expressible rows. The forms
// represented this way must not also be written as 5.6 drawn shapes.
struct _classic_masks
{
  std::map<int,dt_develop_blend_params_t> projected;
  std::set<dt_mask_id_t> omit;
  std::set<dt_mask_id_t> drawn;

  void read(GList *history)
  {
    GList *forms=nullptr;
    int num=0;
    for(auto l=history;l;l=l->next,++num)
    {
      auto h=static_cast<dt_dev_history_item_t *>(l->data);
      if(dt_dev_history_has_mask_snapshot(h)) forms=h->forms;
      if(!h->blend_params) continue;
      auto bp=*h->blend_params;
      const bool own=h->module && (h->module->flags() & IOP_FLAGS_NO_MASKS);
      const auto id=own ? bp.blend_mask_id : bp.mask_id;
      if(!(bp.mask_mode & DEVELOP_MASK_FLEXI)) continue;
      if(!dt_is_valid_maskid(id))
      {
        // For Retouch and Spots, mask_id addresses the corrections. A
        // uniform blend must never use those same shapes a second time.
        if(own)
        {
          bp.mask_mode &= ~DEVELOP_MASK_FLEXI;
          projected[num]=bp;
        }
        continue;
      }
      auto root=dt_masks_get_from_id_ext(forms,id);
      if(!dt_agent_flat_mask(root,forms,&bp))
      {
        drawn.insert(id);
        continue;
      }
      if(!own) bp.mask_id=0;
      bp.blend_mask_id=0;
      projected[num]=bp;
      omit.insert(id);
      for(auto m=root->points;m;m=m->next)
      {
        auto pt=static_cast<dt_masks_point_group_t *>(m->data);
        if(!dt_masks_point_is_marker(pt)) omit.insert(pt->formid);
      }
    }
  }
};

static thread_local gchar **_compat_error = nullptr;
static thread_local _classic_masks *_compact = nullptr;

extern "C" gboolean dt_agent_xmp56(dt_imgid_t imgid, GList *history, const char *path, gchar **err);
extern "C" gboolean dt_agent_xmp56(dt_imgid_t imgid, GList *history, const char *path, gchar **err)
{
  _classic_masks masks;
  masks.read(history);
  for(const auto id:masks.drawn)
    if(masks.omit.count(id))
    {
      *err=g_strdup("Mask changes between a simple range and a complex tree. Use target=native");
      return TRUE;
    }
  _compact=&masks;
  _compat_error = err;
  const gboolean failed = dt_exif_xmp_write(imgid, path, TRUE);
  _compat_error = nullptr;
  _compact = nullptr;
  return failed || *err != nullptr;
}

static void _incompatible(const char *what)
{
  if(!*_compat_error)
    *_compat_error = g_strdup_printf("5.6 XMP cannot represent %s. Export target=native to retain this edit", what);
}

// Group members were four words through v6. v7 introduced an additional
// marker at the head and moved the fold operator from each row to that marker.
static void _classic_group(int type, int &version, int &count, const void *&blob, int &length,
                           std::vector<unsigned char> &storage)
{
  if(version <= 6) return;
  if(version != 7 || type & (DT_MASKS_OBJECT | DT_MASKS_RASTER | DT_MASKS_PARAMETRIC))
    return _incompatible("object, raster or parametric forms inside a group");
  version = 6;
  if(!(type & DT_MASKS_GROUP) || count == 0) return;
  if(!blob || count < 0 || size_t(length) != count * sizeof(dt_masks_point_group_t))
    return _incompatible("invalid group data");
  const auto *points = static_cast<const dt_masks_point_group_t *>(blob);
  const bool marker = points[0].state & DT_MASKS_STATE_GROUP_MARKER;
  int op = DT_MASKS_STATE_UNION;
  if(marker)
  {
    const auto &head = *points++;
    --count;
    if(head.refinement.enabled || head.group_opacity != 1.f
       || head.state & (DT_MASKS_STATE_OP_BYPASS | DT_MASKS_STATE_OP_INVERT | DT_MASKS_STATE_DISABLE))
      return _incompatible("group opacity, bypass, output inversion or refinement");
    switch(head.state & DT_MASKS_STATE_FLEXI_OP)
    {
      case 0: break;
      case DT_MASKS_STATE_FLEXI_MINIMUM: op = DT_MASKS_STATE_INTERSECTION; break;
      case DT_MASKS_STATE_FLEXI_SUM: op = DT_MASKS_STATE_SUM; break;
      case DT_MASKS_STATE_FLEXI_DIFFERENCE: op = DT_MASKS_STATE_DIFFERENCE; break;
      case DT_MASKS_STATE_FLEXI_EXCLUSION: op = DT_MASKS_STATE_EXCLUSION; break;
      default:
        if(count > 1) return _incompatible("screen or product between mask members");
    }
  }
  constexpr auto stride = offsetof(dt_masks_point_group_t, refinement);
  static_assert(stride == 16);
  storage.resize(count * stride);
  for(int i = 0; i < count; i++)
  {
    auto row = points[i];
    if(_compact->omit.count(row.formid)) return _incompatible("a nested raster or parametric mask");
    if(row.refinement.enabled || row.state & (DT_MASKS_STATE_DISABLE | DT_MASKS_STATE_HIDDEN))
      return _incompatible("disabled or individually refined shapes");
    if(marker) row.state = (row.state & ~DT_MASKS_STATE_OP_COMBINE) | (i ? op : 0);
    memcpy(storage.data() + i*stride, &row, stride);
  }
  blob = storage.data();
  length = storage.size();
}

static void _classic_blend(int num, int &version, const void *&blob, int length, dt_develop_blend_params_t &bp)
{
  if(version <= 14 || !length) return;
  static_assert(DEVELOP_BLEND_VERSION == 15);
  if(!blob || version != 15 || length != sizeof(bp)) return _incompatible("this blending version");
  memcpy(&bp, blob, sizeof(bp));
  auto it=_compact->projected.find(num);
  if(it!=_compact->projected.end())
    bp=it->second;
  else if(bp.mask_mode & DEVELOP_MASK_FLEXI)
  {
    if(bp.blend_mask_id > 0) return _incompatible("a separate drawn blend mask on retouch or spots");
    bp.mask_mode &= ~DEVELOP_MASK_FLEXI;
    if(dt_is_valid_maskid(bp.mask_id)) bp.mask_mode |= DEVELOP_MASK_MASK;
  }
  // These were reserved fields. Locks change edit policy only.
  bp.mask_lock = bp.blend_mask_id = 0;
  blob = &bp;
  version = 14;
}

// Map compatible records back to the old shapes using the generated field
// offsets, inverse to each module's legacy_params(). No catalog writes.
static void _classic_iop(const char *op, int &version, const void *&blob, int &length,
                         std::vector<unsigned char> &storage)
{
  if(!strcmp(op, "satcurvergb") || !strcmp(op, "contrastntexture")
     || !strcmp(op, "spektrafilm") || !strcmp(op, "demosaicscale"))
    return _incompatible(op);
  static const struct { const char *name; int version; const char *tail; } older[] = {
    {"temperature", 4, "late_correction"}, {"demosaic", 6, "moire_thrs"},
    {"highlights", 4, nullptr}, {"rasterfile", 1, "entry"}, {"overlay", 1, nullptr},
    {"colorin", 7, "output_rgb"}, {"channelmixerrgb", 3, "checker_box_set"},
    {"sigmoid", 3, "white_target_from_output"}, {"agx", 7, "target_white_from_output"}
  };
  for(const auto &rule : older)
  {
    if(strcmp(op, rule.name) || version <= rule.version) continue;
    auto *so = dt_iop_get_module_so(op);
    if(!so || !so->have_introspection || version != so->version() || !blob
       || size_t(length) != so->get_introspection()->size) return _incompatible(op);
    const auto *bytes = static_cast<const unsigned char *>(blob);
    storage.assign(bytes, bytes + length);
    if(rule.tail)
    {
      auto *f = so->get_f(rule.tail);
      if(!f || f->header.offset >= size_t(length)) return _incompatible(op);
      length = f->header.offset;
    }
    if(!strcmp(op, "highlights"))
    {
      const float obsolete[2] = {1.f, 0.f};
      storage.insert(storage.begin() + sizeof(int), sizeof(obsolete), 0);
      memcpy(storage.data() + sizeof(int), obsolete, sizeof(obsolete));
      length = storage.size();
    }
    else if(!strcmp(op, "temperature"))
    {
      auto *preset = static_cast<int *>(so->get_p(storage.data(), "preset"));
      const int late = *static_cast<int *>(so->get_p(storage.data(), rule.tail));
      if(late && *preset != 0) return _incompatible("late white balance with a custom preset");
      if(late) *preset = 4;
      else if(*preset >= 4) ++*preset;
    }
    else if(!strcmp(op, "rasterfile") && bytes[length])
      return _incompatible("rasterfile using a .dtdata entry");
    else if(!strcmp(op, "overlay"))
    {
      // Only legacy compositing existed. It occupied a reserved word.
      auto *mode = static_cast<int *>(so->get_p(storage.data(), "compositing"));
      if(*mode != 1) return _incompatible("high-quality or native overlay compositing");
      *mode = 0;
    }
    else if(!strcmp(op, "demosaic") && *static_cast<float *>(so->get_p(storage.data(), rule.tail)) != 0.f)
      return _incompatible("demosaic moiré suppression");
    blob = storage.data();
    version = rule.version;
    return;
  }
}
