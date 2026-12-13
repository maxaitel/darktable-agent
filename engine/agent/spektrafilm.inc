#include "plugin.inc"

static gboolean _agent_fetch(const dt_iop_spektrafilm_params_t *p,JsonObject *args,JsonBuilder *b,gchar **err)
{
  const char *data=g_getenv("DT_AGENT_DATA_DIR");
  if(!data || g_strcmp0(data,g_get_user_data_dir()))
  {
    *err=g_strdup("no private Spektrafilm data directory"); return FALSE;
  }
  const gboolean latest=json_object_get_boolean_member_with_default(args,"latest",FALSE);
  const uint32_t table=p->upsampling_hash ? p->upsampling_hash:p->lut_hash;
  if(!sf_fetch_start(latest?0:table,latest?0:p->pack_hash))
  {
    *err=g_strdup("could not start Spektrafilm download"); return FALSE;
  }
  char msg[512]={0};
  const gint64 end=g_get_monotonic_time()+180*G_TIME_SPAN_SECOND;
  while(sf_fetch_status(msg,sizeof(msg),NULL)==SF_FETCH_RUNNING)
  {
    if(g_get_monotonic_time()>end)
    {
      sf_fetch_cancel();
      *err=g_strdup("Spektrafilm download timed out"); return FALSE;
    }
    g_usleep(50000);
  }
  if(sf_fetch_status(msg,sizeof(msg),NULL)!=SF_FETCH_DONE)
  {
    *err=g_strdup_printf("Spektrafilm download failed: %s",msg); return FALSE;
  }
  _key_str(b,"download",msg);
  return TRUE;
}

static void _agent_stocks(JsonBuilder *b,GList *entries,gboolean paper)
{
  json_builder_set_member_name(b,paper?"papers":"films");
  json_builder_begin_array(b);
  for(GList *l=entries;l;l=l->next)
  {
    const sf_prof_entry_t *e=l->data;
    if(!!e->printing!=!!paper) continue;
    json_builder_begin_object(b);
    _key_str(b,"stock",e->stock);
    _key_str(b,"name",e->name);
    _key_int(b,"hash",e->hash);
    _key_bool(b,"bw",e->bw);
    _key_bool(b,"positive",e->positive);
    if(e->target_print[0]) _key_str(b,"target",e->target_print);
    if(e->n_dev)
    {
      json_builder_set_member_name(b,"minutes");
      json_builder_begin_array(b);
      for(int i=0;i<e->n_dev;i++) json_builder_add_double_value(b,e->dev_times[i]);
      json_builder_end_array(b);
    }
    json_builder_end_object(b);
  }
  json_builder_end_array(b);
}

// Sections follow native double-click resets, including exempt switches.
static const struct { const char *name, *keys; } _agent_sections[] = {
  { "film_exposure", "exposure_ev push_pull_stops" },
  { "film_chemistry", "development_min film_gamma_factor film_gamma_factor_fast film_gamma_factor_slow film_developer_exhaustion" },
  { "couplers", "couplers_amount couplers_inhibition_same couplers_inhibition_inter couplers_diffusion_um couplers_tail_um couplers_tail_weight" },
  { "film_diffusion", "diffusion_filter_family diffusion_strength diffusion_scale diffusion_warmth" },
  { "advanced", "adaptation_bandwidth adaptation_surface gamut_compress" },
  { "print_exposure", "print_exposure_ev print_auto_exposure print_contrast" },
  { "print_chemistry", "print_development_min print_gamma_r print_gamma_g print_gamma_b" },
  { "filtration", "filter_m filter_y" },
  { "preflash", "preflash_exposure preflash_m_shift preflash_y_shift" },
  { "print_diffusion", "print_diffusion_filter_family print_diffusion_strength print_diffusion_scale print_diffusion_warmth" },
  { "emulsion", "grain_granularity grain_amount grain_uniformity grain_sublayer_scale grain_density_min" },
  { "texture", "grain_blur grain_dye_cloud grain_usm_sigma grain_usm_amount" },
  { "scatter", "scatter_amount scatter_scale" },
  { "halation", "halation_amount halation_scale" },
  { "highlight_boost", "boost_ev boost_range protect_ev" },
  { "output", "output_luminance_boost output_scale" },
  { "sharpness", "scan_blur scan_usm_sigma scan_usm_amount" },
  { "glare", "glare_percent" },
  { "black_white", "scan_black_correction scan_black_level scan_white_correction scan_white_level" },
};

static void _agent_stamp(dt_iop_module_t *self,dt_iop_spektrafilm_params_t *p)
{
  dt_iop_module_t m=*self;
  m.params=(void *)p;
  m.gui_data=NULL;
  _stamp_lut_hash(&m);
}

static gboolean _agent_reset(dt_iop_module_t *self,dt_iop_spektrafilm_params_t *p,
                             dt_iop_spektrafilm_gui_data_t *g,const sf_pack_t *pack,
                             const char *section,gchar **err)
{
  const char *names=NULL;
  for(size_t i=0;i<G_N_ELEMENTS(_agent_sections);i++)
    if(!g_strcmp0(section,_agent_sections[i].name)) names=_agent_sections[i].keys;
  if(!names) { *err=g_strdup("unknown section. See asset_list sections"); return FALSE; }
  g_auto(GStrv) keys=g_strsplit(names," ",-1);
  for(int i=0;keys[i];i++)
  {
    const dt_introspection_field_t *f=self->so->get_f(keys[i]);
    if(!f || f->header.offset+f->header.size>self->params_size)
    { *err=g_strdup_printf("unavailable field %s",keys[i]); return FALSE; }
    memcpy((char *)p+f->header.offset,(const char *)self->default_params+f->header.offset,f->header.size);
  }
  const sf_prof_entry_t *film=_current_film_entry(g,p),*paper=_effective_paper_entry(g,p);
  if(!strcmp(section,"film_chemistry") && film) p->development_min=_development_default(film);
  if(!strcmp(section,"print_chemistry") && paper) p->print_development_min=_development_default(paper);
  if(!strcmp(section,"couplers") && film)
  {
    double d=SF_COUPLER_BLUR_UM,t=0,w=0;
    sf_pack_film_coupler_diffusion(pack,film->stock,&d,&t,&w);
    if(t<=0 || w<=0) t=w=0;
    p->couplers_diffusion_um=d;
    p->couplers_tail_um=t;
    p->couplers_tail_weight=w;
  }
  return TRUE;
}

static const sf_prof_entry_t *_agent_stock(GList *entries,const char *stock,gboolean paper)
{
  for(GList *l=entries;l;l=l->next)
  {
    const sf_prof_entry_t *e=l->data;
    if(!!e->printing==!!paper && (!g_strcmp0(e->stock,stock) || !g_strcmp0(e->name,stock))) return e;
  }
  return NULL;
}

static gboolean _agent_select(dt_iop_spektrafilm_params_t *p,dt_iop_spektrafilm_gui_data_t *g,
                              JsonObject *args,gchar **err)
{
  if(!json_object_get_size(args))
  { *err=g_strdup("select needs film, paper, table or format"); return FALSE; }
  if(json_object_has_member(args,"format"))
  {
    const char *format=json_object_get_string_member_with_default(args,"format",NULL);
    int idx=0;
    while(idx<FORMAT_PRESETS_N && g_strcmp0(format,_format_presets[idx].label)) idx++;
    if(idx==FORMAT_PRESETS_N) { *err=g_strdup("unknown format. See asset_list formats"); return FALSE; }
    p->film_format_mm=_format_presets[idx].mm;
  }
  if(json_object_has_member(args,"film"))
  {
    const char *film=json_object_get_string_member_with_default(args,"film",NULL);
    const sf_prof_entry_t *prev=_current_film_entry(g,p),*e=_agent_stock(g->entries,film,FALSE);
    if(!e) { *err=g_strdup("unknown film. See asset_list films"); return FALSE; }
    p->film_hash=e->hash;
    p->development_min=_development_default(e);
    if((e->positive || !prev || prev->positive) && p->scan_film!=e->positive)
      p->scan_black_correction=p->scan_white_correction=p->scan_film=e->positive;
  }
  if(json_object_has_member(args,"paper"))
  {
    const char *paper=json_object_get_string_member_with_default(args,"paper",NULL);
    const sf_prof_entry_t *film=_current_film_entry(g,p);
    p->scan_film=!g_strcmp0(paper,"scan");
    if(film && film->positive && !p->scan_film)
    { *err=g_strdup("positive film only supports paper=scan"); return FALSE; }
    p->paper_hash=0;
    if(!p->scan_film && g_strcmp0(paper,"auto"))
    {
      const sf_prof_entry_t *e=_agent_stock(g->entries,paper,TRUE);
      if(!e) { *err=g_strdup("unknown paper. See asset_list papers"); return FALSE; }
      p->paper_hash=e->hash;
    }
  }
  if(json_object_has_member(args,"paper") || (json_object_has_member(args,"film") && !p->paper_hash))
  {
    const sf_prof_entry_t *paper=_effective_paper_entry(g,p);
    p->print_development_min=paper?_development_default(paper):0;
  }
  return TRUE;
}

DT_AGENT_HOOK
{
  dt_iop_spektrafilm_params_t *p=params;
  const gboolean fetch=!strcmp(action,"download"),list=!strcmp(action,"assets");
  const gboolean reset=!strcmp(action,"reset"),select=!strcmp(action,"select");
  if(!strcmp(action,"validate"))
  {
    _agent_stamp(self,p);
    if(!p->lut_hash) _key_str(b,"warning","no exact pack. See asset_list operation=spektrafilm");
    return TRUE;
  }
  if(!fetch && !list && !reset && !select) return FALSE;
  if(select && json_object_has_member(args,"table"))
  {
    const char *table=json_object_get_string_member_with_default(args,"table",NULL);
    GList *tables=_scan_tables();
    gboolean found=!g_strcmp0(table,"auto");
    p->upsampling_hash=p->pack_hash=p->lut_hash=0;
    for(GList *l=tables;l && !found;l=l->next)
    {
      const sf_table_entry_t *e=l->data;
      if(!g_strcmp0(table,e->label)) { p->upsampling_hash=e->hash; found=TRUE; }
    }
    g_list_free_full(tables,g_free);
    if(!found) { *err=g_strdup("unknown table. See asset_list tables"); return FALSE; }
  }
  if(fetch && !_agent_fetch(p,args,b,err)) return FALSE;
  if(fetch && _presets_gen!=sf_fetch_generation())
  {
    dt_presets_delete_builtin(self->op);
    if(self->so->init_presets) self->so->init_presets(self->so);
  }
  char dir[SF_PATH_LEN];
  const sf_edit_pack_t match=_edit_pack_dir(p,dir,sizeof(dir),NULL);
  _key_str(b,"directory",dir);
  _key_str(b,"match",match==SF_EDIT_PACK_OK?"exact":match==SF_EDIT_PACK_NONE?"missing":
                   match==SF_EDIT_PACK_LEGACY_GONE?"legacy_missing":"substitute");
  if(list || fetch)
  {
    json_builder_set_member_name(b,"sections");
    json_builder_begin_object(b);
    for(size_t i=0;i<G_N_ELEMENTS(_agent_sections);i++)
      _key_str(b,_agent_sections[i].name,_agent_sections[i].keys);
    json_builder_end_object(b);
    json_builder_set_member_name(b,"formats");
    json_builder_begin_object(b);
    for(int i=0;i<FORMAT_PRESETS_N;i++) _key_float(b,_format_presets[i].label,_format_presets[i].mm);
    json_builder_end_object(b);
    g_autoptr(GPtrArray) packs=sf_fetch_list_packs();
    json_builder_set_member_name(b,"packs");
    json_builder_begin_array(b);
    for(guint i=0;i<packs->len;i++)
    {
      const sf_fetch_pack_t *e=g_ptr_array_index(packs,i);
      json_builder_begin_object(b);
      _key_str(b,"directory",e->dir);
      _key_str(b,"lut",e->lut_id);
      _key_int(b,"lut_hash",e->lut_hash);
      _key_int(b,"pack_hash",sf_fetch_peek_pack_hash(e->dir));
      _key_bool(b,"published",sf_fetch_pack_is_published(e->dir));
      _key_bool(b,"manual",e->hand_installed);
      json_builder_end_object(b);
    }
    json_builder_end_array(b);
  }
  if(match==SF_EDIT_PACK_NONE)
  {
    if(reset || select) { *err=g_strdup("no local pack. Use module_action action=download"); return FALSE; }
    _key_str(b,"warning","no local spectral data. Use module_action action=download or install a pack in directory");
    _key_bool(b,"loaded",FALSE);
    return TRUE;
  }
  char *why=NULL;
  sf_pack_t *pack=sf_pack_load(dir,&why,NULL);
  _key_bool(b,"loaded",pack!=NULL);
  if(!pack)
  {
    if(reset || select) *err=g_strdup(why?why:"pack unreadable");
    else _key_str(b,"warning",why?why:"pack unreadable");
    free(why);
    return !*err;
  }
  _key_str(b,"version",sf_pack_version(pack));
  _key_int(b,"pack_hash",sf_pack_hash(pack));
  _key_int(b,"lut_hash",sf_pack_lut_hash(pack));
  free(why);
  dt_iop_spektrafilm_gui_data_t g={.entries=_scan_profiles(dir)};
  gboolean ok=TRUE;
  if(reset) ok=_agent_reset(self,p,&g,pack,json_object_get_string_member_with_default(args,"section",NULL),err);
  if(select) ok=_agent_select(p,&g,args,err);
  sf_pack_free(pack);
  if(!ok) { g_list_free_full(g.entries,g_free); return FALSE; }
  if(select || reset) _agent_stamp(self,p);
  if(fetch || list) g.tables=_scan_tables();
  const sf_prof_entry_t *film=_current_film_entry(&g,p),*paper=_effective_paper_entry(&g,p);
  _key_str(b,"film",film?film->stock:NULL);
  _key_str(b,"paper",p->scan_film?"scan":paper?paper->stock:NULL);
  _key_bool(b,"auto_paper",!p->paper_hash && !p->scan_film);
  if(list || fetch)
  {
    _agent_stocks(b,g.entries,FALSE);
    _agent_stocks(b,g.entries,TRUE);
    json_builder_set_member_name(b,"tables");
    json_builder_begin_array(b);
    for(GList *l=g.tables;l;l=l->next)
    {
      const sf_table_entry_t *table=l->data;
      json_builder_begin_object(b);
      _key_str(b,"name",table->label);
      _key_str(b,"directory",table->dir);
      _key_int(b,"hash",table->hash);
      _key_bool(b,"reflectance",table->reflectance);
      json_builder_end_object(b);
    }
    json_builder_end_array(b);
  }
  g_list_free_full(g.entries,g_free);
  g_list_free_full(g.tables,g_free);
  return TRUE;
}
