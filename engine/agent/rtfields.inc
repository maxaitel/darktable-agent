static void *_rt_form_field(dt_iop_module_t *m, const int k, const char *name,
                            dt_introspection_field_t **f)
{
  if(!strcmp(m->op,"spots"))
  {
    const char *key=!strcmp(name,"formid") ? "clone_id" : !strcmp(name,"algorithm") ? "clone_algo" : NULL;
    if(!key || k<0 || k>=64) return NULL;
    *f=m->so->get_f(key)->Array.field;
    return (int *)m->get_p(m->params,key)+k;
  }
  dt_introspection_field_t *forms = NULL;
  for(dt_introspection_field_t *i = m->so->get_introspection_linear();
      i && i->header.type != DT_INTROSPECTION_TYPE_NONE; i++)
    if(!g_strcmp0(i->header.name, "rt_forms")) { forms = i; break; }
  if(!forms) return NULL;
  dt_introspection_field_t *elem = NULL;
  void *p = dt_introspection_access_array(forms, (uint8_t *)m->params + forms->header.offset, k, &elem);
  return dt_introspection_get_child(elem, p, name, f);
}

static int _rt_forms_count(dt_iop_module_t *m)
{
  if(!strcmp(m->op,"spots")) return 64;
  for(dt_introspection_field_t *i = m->so->get_introspection_linear();
      i && i->header.type != DT_INTROSPECTION_TYPE_NONE; i++)
    if(!g_strcmp0(i->header.name, "rt_forms")) return i->Array.count;
  return 0;
}
