// Shared, typed JSON helpers for the headless editing adapters.
// Included in api/server.c. All edits use its single active image session.
static inline void _key_str(JsonBuilder *b, const char *key, const char *value)
{
  json_builder_set_member_name(b, key);
  if(value) json_builder_add_string_value(b, value);
  else json_builder_add_null_value(b);
}
static inline void _key_int(JsonBuilder *b, const char *key, gint64 value)
{
  json_builder_set_member_name(b, key);
  json_builder_add_int_value(b, value);
}
static inline void _key_float(JsonBuilder *b, const char *key, double value)
{
  json_builder_set_member_name(b, key);
  if(isfinite(value)) json_builder_add_double_value(b, value);
  else json_builder_add_null_value(b);
}
static inline void _key_bool(JsonBuilder *b, const char *key, gboolean value)
{
  json_builder_set_member_name(b, key);
  json_builder_add_boolean_value(b, value);
}
static inline gboolean _number(JsonNode *v)
{
  return v && (json_node_get_value_type(v) == G_TYPE_DOUBLE || json_node_get_value_type(v) == G_TYPE_INT64);
}
static inline gboolean _in_range(JsonNode *v, double lo, double hi)
{
  return _number(v) && json_node_get_double(v) >= lo && json_node_get_double(v) <= hi;
}
static inline JsonObject *_obj(JsonObject *o, const char *key)
{
  JsonNode *n = o ? json_object_get_member(o, key) : NULL;
  return n && JSON_NODE_HOLDS_OBJECT(n) ? json_node_get_object(n) : NULL;
}
static inline JsonArray *_arr(JsonObject *o, const char *key)
{
  JsonNode *n = o ? json_object_get_member(o, key) : NULL;
  return n && JSON_NODE_HOLDS_ARRAY(n) ? json_node_get_array(n) : NULL;
}
static inline gboolean _check_keys(JsonObject *o, const char *keys, gchar **err)
{
  JsonObjectIter iter;
  const char *name;
  json_object_iter_init(&iter, o);
  while(json_object_iter_next(&iter, &name, NULL))
  {
    const char *p = keys;
    while(*p)
    {
      size_t n = strcspn(p, " ");
      if(n == strlen(name) && !strncmp(p, name, n)) break;
      p += n;
      if(*p) p++;
    }
    if(!*p)
    {
      *err = _ERRF(API_E_PARAMS, name, "unknown field '%s'. Options: %s", name, keys);
      return FALSE;
    }
  }
  return TRUE;
}

static inline int _choice(const char *s, const char *const *names)
{
  for(int k = 0; names[k]; k++) if(!g_strcmp0(s,names[k])) return k;
  return -1;
}
static inline gboolean _read_vector(JsonArray *a, float *v, guint n, double lo, double hi)
{
  if(!a || json_array_get_length(a) != n) return FALSE;
  for(guint i = 0; i < n; i++)
  {
    if(!_in_range(json_array_get_element(a,i),lo,hi)) return FALSE;
    v[i] = json_array_get_double_element(a,i);
  }
  return TRUE;
}
static inline void _key_vector(JsonBuilder *b, const char *key, const float *p, int count)
{
  json_builder_set_member_name(b,key);
  json_builder_begin_array(b);
  for(int i = 0; i < count; i++)
    if(isfinite(p[i])) json_builder_add_double_value(b,p[i]);
    else json_builder_add_null_value(b);
  json_builder_end_array(b);
}
