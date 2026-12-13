// Settings consumed by get_params() of the pinned native format modules.
// This table is also the discoverable schema. Only named options can
// override the corresponding key for the duration of a single export.
typedef struct
{
  const char *name, *depths;
  gboolean quality, layers, metadata;
} _format_spec_t;
static const _format_spec_t _formats[] = {
  {"jpeg", "8", TRUE,FALSE,TRUE}, {"tiff","8 16 32",FALSE,TRUE,TRUE},
  {"png","8 16",FALSE,FALSE,TRUE}, {"j2k","12",TRUE,FALSE,TRUE},
  {"webp","8",TRUE,FALSE,TRUE}, {"avif","8 10 12",TRUE,FALSE,FALSE},
  {"heif","8 10 12",TRUE,FALSE,FALSE}, {"jpegxl","8 10 12 16 32",TRUE,FALSE,FALSE},
  {"exr","16 32",FALSE,TRUE,FALSE}, {"xcf","8 16 32",FALSE,TRUE,FALSE},
  {"pdf","8 16",FALSE,FALSE,FALSE}, {"pfm","32",FALSE,FALSE,FALSE},
  {"ppm","16",FALSE,FALSE,FALSE}
};

typedef struct
{
  const char *formats,*key,*kind;
  int lo,hi;
} _codec_field_t;
static const _codec_field_t _codec_fields[] = {
  {"jpeg","subsample","auto 444 440 422 420"},
  {"j2k","preset","off cinema2k24 cinema2k48 cinema4k24"},
  {"png","compression","int",0,9},
  {"tiff","pixelformat","bool"}, {"tiff","compress","off deflate predictor"},
  {"tiff","compresslevel","int",1,9}, {"tiff","shortfile","bool"},
  {"webp","comp_type","lossy lossless"}, {"webp","hint","default picture photo graphic"},
  {"avif","color_mode","bool"}, {"avif heif","compression_type","lossless lossy"},
  {"avif heif","subsample","auto 444 422 420"}, {"avif","tiling","bool"},
  {"jpegxl","pixel_type","bool"}, {"jpegxl","effort","int",1,9}, {"jpegxl","tier","int",0,4},
  {"exr","compression","none - zips zip piz pxr24 b44 b44a dwaa dwab"},
  {"pdf","compression","off deflate"}, {"pdf","rotate","bool"}, {"pdf","icc","bool"},
  {"pdf","orientation","portrait landscape"}, {"pdf","size","string"}, {"pdf","border","string"},
  {"pdf","title","string"}, {"pdf","pages","all single contact"}, {"pdf","mode","normal draft debug"},
  {"pdf","dpi","int",1,9600}
};

static int _word_index(const char *choices, const char *name)
{
  if(!name || !*name || !strcmp(name,"-")) return -1;
  for(int i=0;*choices;i++)
  {
    const size_t n=strcspn(choices," ");
    if(n==strlen(name) && !strncmp(choices,name,n)) return i;
    choices+=n;
    if(*choices) choices++;
  }
  return -1;
}

static gboolean _has_export_metadata(const char *format)
{
  return _word_index("pdf pfm ppm",format)<0;
}

static gboolean _export_formats(JsonBuilder *b)
{
  json_builder_set_member_name(b,"formats");
  json_builder_begin_array(b);
  for(size_t k=0;k<G_N_ELEMENTS(_formats);k++)
  {
    const _format_spec_t *spec=_formats+k;
    dt_imageio_module_format_t *format=dt_imageio_get_format_by_name(spec->name);
    if(!format) continue;
    json_builder_begin_object(b);
    _key_str(b,"name",spec->name);
    _key_str(b,"extension",format->extension(NULL));
    _key_str(b,"bpp",spec->depths);
    _key_bool(b,"quality",spec->quality);
    _key_bool(b,"masks",spec->layers);
    _key_str(b,"metadata",spec->metadata ? "selective" : _has_export_metadata(spec->name) ? "all-or-none" : "none");
    json_builder_set_member_name(b,"codec");
    json_builder_begin_object(b);
    for(size_t j=0;j<G_N_ELEMENTS(_codec_fields);j++)
    {
      const _codec_field_t *f=_codec_fields+j;
      if(_word_index(f->formats,spec->name)<0) continue;
      if(!strcmp(f->kind,"int"))
      {
        char range[32];
        g_snprintf(range,sizeof(range),"integer %d..%d",f->lo,f->hi);
        _key_str(b,f->key,range);
      }
      else _key_str(b,f->key,f->kind);
    }
    json_builder_end_object(b);
    json_builder_end_object(b);
  }
  json_builder_end_array(b);
  return TRUE;
}

static gboolean _export_option(GList **changes,const char *format,const char *key,JsonNode *value,gchar **err)
{
  const char *result=NULL;
  char number[64]={0};
  for(size_t i=0;i<G_N_ELEMENTS(_codec_fields);i++)
  {
    const _codec_field_t *f=_codec_fields+i;
    if(strcmp(key,f->key) || _word_index(f->formats,format)<0) continue;
    GType type=json_node_get_value_type(value);
    if(!strcmp(f->kind,"bool"))
    {
      if(type==G_TYPE_BOOLEAN) result=json_node_get_boolean(value) ? "true" : "false";
    }
    else if(!strcmp(f->kind,"string"))
    {
      if(type==G_TYPE_STRING && strlen(json_node_get_string(value))<256) result=json_node_get_string(value);
    }
    else
    {
      int n=-1;
      if(!strcmp(f->kind,"int"))
      {
        if(_in_range(value,f->lo,f->hi) && json_node_get_double(value)==json_node_get_int(value))
          n=json_node_get_int(value);
      }
      else
      {
        if(_number(value) && json_node_get_double(value)==json_node_get_int(value))
          g_snprintf(number,sizeof(number),"%"G_GINT64_FORMAT,json_node_get_int(value));
        n=_word_index(f->kind,_number(value) ? number : type==G_TYPE_STRING ? json_node_get_string(value) : "");
      }
      if(n>=0)
      {
        g_snprintf(number,sizeof(number),"%d",n);
        result=number;
      }
    }
    break;
  }
  if(!result)
  {
    *err=_ERRF(API_E_PARAMS,"codec","invalid %s codec setting '%s'. See export_formats",format,key);
    return FALSE;
  }
  char path[128];
  g_snprintf(path,sizeof(path),"plugins/imageio/format/%s/%s",!strcmp(format,"jpegxl") ? "jxl" : format,key);
  _conf_override(changes,path,result);
  return TRUE;
}

static gboolean _export_codec(GList **changes,JsonObject *p,const char *format,gchar **err)
{
  const _format_spec_t *spec=NULL;
  for(size_t i=0;i<G_N_ELEMENTS(_formats);i++) if(!strcmp(_formats[i].name,format)) spec=_formats+i;
  static const struct { const char *key; int lo,hi; } ints[]={
    {"quality",1,100},{"bpp",1,32},{"dpi",1,9600},{"max_height",0,INT_MAX},{"max_width",0,INT_MAX}
  };
  for(size_t i=0;i<G_N_ELEMENTS(ints);i++)
  {
    JsonNode *n=json_object_get_member(p,ints[i].key);
    if(n && (!_in_range(n,ints[i].lo,ints[i].hi) || json_node_get_double(n)!=json_node_get_int(n)))
    {
      *err=_ERRF(API_E_PARAMS,ints[i].key,"%s must be an integer in %d..%d",ints[i].key,ints[i].lo,ints[i].hi);
      return FALSE;
    }
  }
  static const char *const bools[]={"masks","high_quality","upscale","style_append"};
  for(size_t i=0;i<G_N_ELEMENTS(bools);i++)
  {
    JsonNode *n=json_object_get_member(p,bools[i]);
    if(n && json_node_get_value_type(n)!=G_TYPE_BOOLEAN)
    {
      *err=_ERRF(API_E_PARAMS,bools[i],"%s must be boolean",bools[i]);
      return FALSE;
    }
  }
  const int quality=json_object_get_int_member_with_default(p,"quality",0);
  const int bpp=json_object_get_int_member_with_default(p,"bpp",0);
  char depth[16],path[128],q[16];
  g_snprintf(depth,sizeof(depth),"%d",bpp);
  JsonObject *settings=_obj(p,"codec");
  if(!spec || (bpp && _word_index(spec->depths,depth)<0) || quality<0 || quality>100
     || (quality && !spec->quality) || (json_object_has_member(p,"codec") && !settings)
     || (json_object_get_boolean_member_with_default(p,"masks",FALSE) && !spec->layers))
  {
    *err=_ERRF(API_E_PARAMS,"codec","unsupported format, quality, bpp or mask setting for '%s'. See export_formats",format);
    return FALSE;
  }
  const char *prefix=!strcmp(format,"jpegxl") ? "jxl" : format;
  if(quality && _word_index("avif heif",format)>=0 && (!settings || !json_object_has_member(settings,"compression_type")))
  {
    g_snprintf(path,sizeof(path),"plugins/imageio/format/%s/compression_type",prefix);
    _conf_override(changes,path,"1");
  }
  if(quality)
  {
    g_snprintf(q,sizeof(q),"%d",quality);
    g_snprintf(path,sizeof(path),"plugins/imageio/format/%s/quality",prefix);
    _conf_override(changes,path,q);
  }
  if(bpp && strchr(spec->depths,' '))
  {
    g_snprintf(path,sizeof(path),"plugins/imageio/format/%s/%s",prefix,!strcmp(format,"heif") ? "bitdepth" : "bpp");
    _conf_override(changes,path,depth);
    if(!strcmp(format,"tiff"))
      _conf_override(changes,"plugins/imageio/format/tiff/pixelformat",bpp==32 ? "true" : "false");
  }
  if(settings)
  {
    JsonObjectIter it;
    const char *name;
    JsonNode *value;
    json_object_iter_init(&it,settings);
    while(json_object_iter_next(&it,&name,&value))
      if(!_export_option(changes,format,name,value,err)) return FALSE;
  }
  return TRUE;
}

static gboolean _export_metadata(JsonObject *p, const char *format, dt_export_metadata_t *m, gboolean *strip, gchar **err)
{
  JsonNode *v=json_object_get_member(p,"metadata");
  const char *mode=!v ? "default" : json_node_get_value_type(v)==G_TYPE_STRING ? json_node_get_string(v) : "";
  if(!strcmp(mode,"default") && !_has_export_metadata(format)) { *strip=TRUE; return TRUE; }
  if(!strcmp(mode,"default"))
  {
    gchar *s=dt_lib_export_metadata_get_conf();
    if(!g_strstr_len(s,-1,"Iptc.Envelope.CharacterSet"))
      dt_util_str_cat(&s,"\1%s\1%s","Iptc.Envelope.CharacterSet","\x1b%G");
    m->list=dt_util_str_to_glist("\1",s);
    g_free(s);
    if(m->list)
    {
      m->flags=strtol(m->list->data,NULL,16);
      g_free(m->list->data);
      m->list=g_list_delete_link(m->list,m->list);
    }
    return TRUE;
  }
  if(!strcmp(mode,"none")) { *strip=TRUE; return TRUE; }
  static const struct { const char *key; int flag; } flags[]={
    {"exif",DT_META_EXIF},{"metadata",DT_META_METADATA},{"geotag",DT_META_GEOTAG},
    {"tags",DT_META_TAG},{"hierarchical_tags",DT_META_HIERARCHICAL_TAG},
    {"history",DT_META_DT_HISTORY},{"private_tags",DT_META_PRIVATE_TAG},
    {"synonyms",DT_META_SYNONYMS_TAG},{"omit_hierarchy",DT_META_OMIT_HIERARCHY}
  };
  if(!_has_export_metadata(format))
  {
    *err=_ERRF(API_E_PARAMS,"metadata","%s does not embed image metadata",format);
    return FALSE;
  }
  if(!strcmp(mode,"all"))
  {
    for(size_t i=0;i<G_N_ELEMENTS(flags);i++) m->flags|=flags[i].flag;
    return TRUE;
  }
  JsonObject *o=_obj(p,"metadata");
  if(!o)
  {
    *err=_ERR(API_E_PARAMS,"metadata","use default, none, all, or a metadata object");
    return FALSE;
  }
  for(size_t i=0;i<G_N_ELEMENTS(_formats);i++)
    if(!strcmp(format,_formats[i].name) && !_formats[i].metadata)
    {
      *err=_ERRF(API_E_PARAMS,"metadata","%s cannot select individual metadata. See export_formats",format);
      return FALSE;
    }
  JsonObjectIter it;
  const char *key;
  JsonNode *item;
  json_object_iter_init(&it,o);
  while(json_object_iter_next(&it,&key,&item))
  {
    if(!strcmp(key,"fields") && JSON_NODE_HOLDS_OBJECT(item)) continue;
    size_t i=0;
    while(i<G_N_ELEMENTS(flags) && strcmp(flags[i].key,key)) i++;
    if(i==G_N_ELEMENTS(flags) || json_node_get_value_type(item)!=G_TYPE_BOOLEAN)
    {
      *err=_ERRF(API_E_PARAMS,"metadata","invalid metadata flag '%s'",key);
      return FALSE;
    }
    if(json_node_get_boolean(item)) m->flags|=flags[i].flag;
  }
  JsonObject *fields=_obj(o,"fields");
  if(fields)
  {
    json_object_iter_init(&it,fields);
    while(json_object_iter_next(&it,&key,&item))
    {
      if(json_node_get_value_type(item)!=G_TYPE_STRING ||
         !(g_str_has_prefix(key,"Xmp.") || g_str_has_prefix(key,"Exif.") || g_str_has_prefix(key,"Iptc.")))
      {
        *err=_ERR(API_E_PARAMS,"metadata","fields maps Exif.*, Iptc.* or Xmp.* keys to string expressions");
        return FALSE;
      }
      m->list=g_list_prepend(m->list,g_strdup(key));
      m->list=g_list_prepend(m->list,g_strdup(json_node_get_string(item)));
    }
    m->list=g_list_reverse(m->list);
  }
  *strip=!m->flags && !m->list;
  return TRUE;
}

#ifdef HAVE_LIBHEIF
#include <libheif/heif.h>
// HEVC may pad an odd side. The encoded raster, which darktable reads
// with ignore_transformations, can differ from the clean aperture.
static void _heif_dimensions(const char *file,JsonBuilder *b)
{
  struct heif_context *ctx=heif_context_alloc();
  if(!ctx) return;
  struct heif_image_handle *handle=NULL;
  if(heif_context_read_from_file(ctx,file,NULL).code==heif_error_Ok
     && heif_context_get_primary_image_handle(ctx,&handle).code==heif_error_Ok)
  {
    _key_int(b,"encoded_width",heif_image_handle_get_ispe_width(handle));
    _key_int(b,"encoded_height",heif_image_handle_get_ispe_height(handle));
    _key_int(b,"display_width",heif_image_handle_get_width(handle));
    _key_int(b,"display_height",heif_image_handle_get_height(handle));
    _key_int(b,"encoded_bpp",heif_image_handle_get_luma_bits_per_pixel(handle));
    heif_image_handle_release(handle);
  }
  heif_context_free(ctx);
}
#endif
